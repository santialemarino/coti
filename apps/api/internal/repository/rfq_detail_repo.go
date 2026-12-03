package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// RFQDetailRepository pipelines the independent reads of an authorized seller detail.
type RFQDetailRepository struct{}

// NewRFQDetailRepository creates the seller detail batch reader.
func NewRFQDetailRepository() *RFQDetailRepository {
	return &RFQDetailRepository{}
}

// ReadHeader loads the order source, quote and order history after the visibility check.
func (r *RFQDetailRepository) ReadHeader(ctx context.Context, q Querier, accountID uuid.UUID, order domain.RfqListItem, detail *domain.RfqDetail) error {
	var batch pgx.Batch
	batchRow(&batch, &detail.OriginalText, func(row pgx.Row) (*string, error) {
		source, err := scanRFQ(row)
		if err != nil {
			return nil, err
		}
		return source.RawText, nil
	}, rfqByIDSQL, accountID, order.BranchID, order.ID)
	if order.QuoteID != nil {
		batchRow(&batch, &detail.Quote, scanQuote, quoteByRFQIDSQL, accountID, order.ID)
	}
	batchRows(&batch, &detail.RFQStatusChanges, scanRFQStatusChanges,
		rfqStatusChangesSQL, accountID, order.BranchID, order.ID)
	return sendDetailBatch(ctx, q, &batch)
}

// ReadQuote uses the order snapshot's current version to load quote facts in one exchange.
func (r *RFQDetailRepository) ReadQuote(ctx context.Context, q Querier, detail *domain.RfqDetail, sends, actions, discounts bool) error {
	quote := detail.Quote
	accountID, branchID := quote.AccountID, quote.BranchID
	var batch pgx.Batch
	batchRows(&batch, &detail.QuoteStatusChanges, scanQuoteStatusChanges,
		quoteStatusChangesSQL, accountID, branchID, quote.ID)
	if sends {
		batchRows(&batch, &detail.Deliveries, scanQuoteSends, quoteSendsByQuoteSQL, accountID, branchID, quote.ID)
	}
	if actions {
		batchRows(&batch, &detail.ClientActions, scanClientActions, clientActionsByQuoteSQL, accountID, branchID, quote.ID)
	}
	if quote.CurrentVersionID != nil {
		versionID := *quote.CurrentVersionID
		batchRow(&batch, &detail.Version, func(row pgx.Row) (*domain.QuoteVersion, error) {
			version, err := scanQuoteVersion(row)
			if errors.Is(err, domain.ErrNotFound) {
				return nil, nil
			}
			return version, err
		}, currentQuoteVersionSQL, accountID, branchID, quote.ID)
		batchRows(&batch, &detail.Items, scanQuoteItemsWithProduct, quoteItemsWithProductSQL, accountID, versionID)
		batchRows(&batch, &detail.Alternatives, scanQuoteAlternatives, quoteAlternativesByVersionSQL, accountID, versionID)
		if discounts {
			batchRows(&batch, &detail.Discounts, scanQuoteDiscounts, quoteDiscountsByVersionSQL, accountID, versionID)
		}
	}
	return sendDetailBatch(ctx, q, &batch)
}

const quoteAlternativesByVersionSQL = quoteAlternativesForAccount + `AND alternative.quote_item_id IN (
	SELECT item.id FROM quote_item item WHERE item.account_id = $1 AND item.version_id = $2
) ORDER BY alternative.rank`

func batchRow[T any](batch *pgx.Batch, target *T, scan func(pgx.Row) (T, error), sql string, args ...any) {
	batch.Queue(sql, args...).QueryRow(func(row pgx.Row) error {
		value, err := scan(row)
		*target = value
		return err
	})
}

func batchRows[T any](batch *pgx.Batch, target *T, scan func(pgx.Rows) (T, error), sql string, args ...any) {
	batch.Queue(sql, args...).Query(func(rows pgx.Rows) error {
		value, err := scan(rows)
		*target = value
		return err
	})
}

func sendDetailBatch(ctx context.Context, q Querier, batch *pgx.Batch) error {
	sender, ok := q.(interface {
		SendBatch(context.Context, *pgx.Batch) pgx.BatchResults
	})
	if !ok {
		return domain.ErrNotConfigured
	}
	if err := sender.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("read order detail batch: %w", err)
	}
	return nil
}
