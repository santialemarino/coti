package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type inactiveQuoteArchiver interface {
	ArchiveExpiredSentCrossAccount(context.Context, repository.Querier, time.Time, int) (int, error)
	ArchiveInactiveCrossAccount(ctx context.Context, q repository.Querier,
		statuses []domain.QuoteStatus, before, now time.Time, limit int) ([]domain.ArchivedQuote, error)
	ArchiveClosedCrossAccount(ctx context.Context, q repository.Querier, env domain.ARCAEnvironment,
		before time.Time, limit int) ([]domain.ArchivedQuote, error)
}

type inactiveRFQArchiver interface {
	ArchiveFailedInactiveCrossAccount(context.Context, repository.Querier, time.Time, int) (int, error)
}

// QuoteAutoArchiveJob archives the quotes that went quiet past the configured inactivity, across
// every account: the stalls follow-up chases, and the closed outcomes (complete sales and rejected
// quotes) on their own window. Archiving is a flag, so nothing about the quote is lost and the
// seller can bring it back; unarchiving moves the quote, which starts its inactivity over.
type QuoteAutoArchiveJob struct {
	quotes inactiveQuoteArchiver
	rfqs   inactiveRFQArchiver
	cfg    config.QuoteArchiveConfig
	// env is the ARCA environment whose invoices close a sale, beside production's.
	env domain.ARCAEnvironment
	now func() time.Time
	log *slog.Logger
}

// NewQuoteAutoArchiveJob builds the inactivity sweep.
func NewQuoteAutoArchiveJob(
	quotes inactiveQuoteArchiver, rfqs inactiveRFQArchiver, cfg config.QuoteArchiveConfig, env domain.ARCAEnvironment,
	log *slog.Logger,
) *QuoteAutoArchiveJob {
	return &QuoteAutoArchiveJob{quotes: quotes, rfqs: rfqs, cfg: cfg, env: env, now: time.Now, log: log}
}

// Name identifies the scheduled inactivity sweep.
func (j *QuoteAutoArchiveJob) Name() string { return "quote-auto-archive" }

// Run drains idle requests, expired offers, and closed outcomes in bounded batches.
func (j *QuoteAutoArchiveJob) Run(
	ctx context.Context, q repository.Querier,
) (domain.JobReport, error) {
	now := j.now()
	stalledBefore := now.Add(-j.cfg.InactiveAfter)
	closedBefore := now.Add(-j.cfg.ClosedAfter)
	var report domain.JobReport
	err := j.drainQuotes(ctx, &report, func() ([]domain.ArchivedQuote, error) {
		return j.quotes.ArchiveInactiveCrossAccount(ctx, q, domain.AutoArchiveStatuses,
			stalledBefore, now, j.cfg.BatchSize)
	})
	if err != nil {
		return report, err
	}
	if err := j.drain(ctx, &report, func() (int, error) {
		return j.rfqs.ArchiveFailedInactiveCrossAccount(ctx, q, stalledBefore, j.cfg.BatchSize)
	}); err != nil {
		return report, err
	}
	if j.cfg.ExpiredSentAfter > 0 {
		expiredBefore := now.Add(-j.cfg.ExpiredSentAfter)
		if err := j.drain(ctx, &report, func() (int, error) {
			return j.quotes.ArchiveExpiredSentCrossAccount(ctx, q, expiredBefore, j.cfg.BatchSize)
		}); err != nil {
			return report, err
		}
	}
	err = j.drainQuotes(ctx, &report, func() ([]domain.ArchivedQuote, error) {
		return j.quotes.ArchiveClosedCrossAccount(ctx, q, j.env, closedBefore, j.cfg.BatchSize)
	})
	return report, err
}

func (j *QuoteAutoArchiveJob) drainQuotes(
	ctx context.Context, report *domain.JobReport, batch func() ([]domain.ArchivedQuote, error),
) error {
	return j.drain(ctx, report, func() (int, error) {
		archived, err := batch()
		if err != nil {
			return 0, err
		}
		for _, quote := range archived {
			j.log.Info("quote archived for inactivity",
				slog.String("account", quote.AccountID.String()),
				slog.String("branch", quote.BranchID.String()),
				slog.String("quote", quote.QuoteID.String()),
				slog.Int64("number", quote.Number),
				slog.String("status", string(quote.Status)),
				slog.Time("last_activity_at", quote.LastActivityAt))
		}
		return len(archived), nil
	})
}

func (j *QuoteAutoArchiveJob) drain(ctx context.Context, report *domain.JobReport, batch func() (int, error)) error {
	for {
		count, err := batch()
		if err != nil {
			return err
		}
		report.Scanned += count
		report.Changed += count
		if count < j.cfg.BatchSize {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}

var _ Job = (*QuoteAutoArchiveJob)(nil)
