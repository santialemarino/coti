package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// QuoteCorrectionRepository persists and retrieves bounded account-local learning evidence.
type QuoteCorrectionRepository struct{}

// NewQuoteCorrectionRepository builds a QuoteCorrectionRepository.
func NewQuoteCorrectionRepository() *QuoteCorrectionRepository { return &QuoteCorrectionRepository{} }

// Enqueue stores each correction idempotently and returns memories that still need embeddings.
func (r *QuoteCorrectionRepository) Enqueue(ctx context.Context, q Querier, accountID,
	evaluationID uuid.UUID, patterns []domain.NewQuoteCorrectionMemory, maxPatterns int,
) ([]domain.QuoteCorrectionMemory, error) {
	pending := make([]domain.QuoteCorrectionMemory, 0, len(patterns))
	for _, pattern := range patterns {
		normalized := normalizeCorrectionSource(pattern.SourceText)
		payload, err := json.Marshal(pattern.CorrectedItems)
		if err != nil {
			return nil, err
		}
		var row pgx.Row
		if pattern.Kind == domain.QuoteCorrectionMemoryInterpretation {
			row = q.QueryRow(ctx, `INSERT INTO quote_correction_memory
			  (account_id, kind, source_text, normalized_source, corrected_items, support_count)
			 VALUES ($1, $2, $3, $4, $5, 0)
			 ON CONFLICT (account_id, normalized_source) WHERE kind = 'INTERPRETATION'
			 DO UPDATE SET source_text = EXCLUDED.source_text,
			   corrected_items = EXCLUDED.corrected_items, last_seen_at = now()
			 RETURNING id, account_id, kind, source_text, corrected_items, product_id,
			   embedding, created_at`, accountID, pattern.Kind, pattern.SourceText, normalized, payload)
		} else {
			row = q.QueryRow(ctx, `INSERT INTO quote_correction_memory
			  (account_id, kind, source_text, normalized_source, product_id, support_count)
			 VALUES ($1, $2, $3, $4, $5, 0)
			 ON CONFLICT (account_id, normalized_source, product_id) WHERE kind = 'CATALOG'
			 DO UPDATE SET source_text = EXCLUDED.source_text, last_seen_at = now()
			 RETURNING id, account_id, kind, source_text, corrected_items, product_id,
			   embedding, created_at`, accountID, pattern.Kind, pattern.SourceText, normalized,
				pattern.ProductID)
		}
		memory, err := scanCorrectionMemory(row)
		if err != nil {
			return nil, err
		}
		// The seller's latest answer for a phrase replaces the ones before it, so a correction
		// undone later, as a stock substitution is, leaves no rival to keep the phrase open.
		if pattern.Kind == domain.QuoteCorrectionMemoryCatalog {
			if _, err := q.Exec(ctx, `DELETE FROM quote_correction_memory
			 WHERE account_id = $1 AND kind = 'CATALOG' AND normalized_source = $2
			   AND product_id <> $3`, accountID, normalized, pattern.ProductID); err != nil {
				return nil, err
			}
		}
		var inserted int
		err = q.QueryRow(ctx, `WITH added AS (
		  INSERT INTO quote_correction_memory_source (account_id, evaluation_id, memory_id, source_key)
		  VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING RETURNING 1
		) SELECT count(*) FROM added`, accountID, evaluationID, memory.ID, pattern.SourceKey).Scan(&inserted)
		if err != nil {
			return nil, err
		}
		if inserted == 1 {
			if _, err = q.Exec(ctx, `UPDATE quote_correction_memory SET support_count = support_count + 1
			 WHERE account_id = $1 AND id = $2`, accountID, memory.ID); err != nil {
				return nil, err
			}
		}
		if memory.Embedding == nil {
			pending = append(pending, *memory)
		}
	}
	_, err := q.Exec(ctx, `DELETE FROM quote_correction_memory memory
	 WHERE memory.account_id = $1 AND memory.id IN (
	   SELECT id FROM quote_correction_memory WHERE account_id = $1
	   ORDER BY support_count DESC, COALESCE(last_used_at, last_seen_at) DESC, id
	   OFFSET $2
	 )`, accountID, maxPatterns)
	return pending, err
}

// normalizedPhrase spells a column the way normalizeCorrectionSource does: lower case, every run of
// whitespace, non-breaking spaces included, one space, none at the ends.
func normalizedPhrase(column string) string {
	return `lower(btrim(regexp_replace(` + column + `, '[\s\u00a0]+', ' ', 'g')))`
}

// synonymSuggestionFilter keeps the catalog corrections sellers repeated at least $2 times, to an
// active product, that nobody dismissed, that fit a synonym's 255 characters and that are neither
// its name nor already its synonym.
var synonymSuggestionFilter = `m.account_id = $1 AND m.kind = 'CATALOG' AND m.support_count >= $2
	AND m.synonym_dismissed_at IS NULL AND p.is_active
	AND char_length(m.normalized_source) <= 255
	AND ` + normalizedPhrase("p.canonical_name") + ` <> m.normalized_source
	AND NOT EXISTS (SELECT 1 FROM product_synonym s WHERE s.account_id = $1 AND s.product_id = p.id
	                AND ` + normalizedPhrase("s.term") + ` = m.normalized_source)`

const synonymSuggestionColumns = `m.id, m.source_text, m.support_count, p.id, p.code,
	p.canonical_name, m.last_seen_at`

// ListSynonymSuggestions returns up to limit «Coti aprendió» suggestions, the most repeated first.
func (r *QuoteCorrectionRepository) ListSynonymSuggestions(ctx context.Context, q Querier,
	accountID uuid.UUID, minSupport, limit int,
) ([]domain.LearnedSynonymSuggestion, error) {
	rows, err := q.Query(ctx, `SELECT `+synonymSuggestionColumns+`
	 FROM quote_correction_memory m
	 JOIN product p ON p.id = m.product_id AND p.account_id = m.account_id
	 WHERE `+synonymSuggestionFilter+`
	 ORDER BY m.support_count DESC, m.last_seen_at DESC, m.id
	 LIMIT $3`, accountID, minSupport, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var suggestions []domain.LearnedSynonymSuggestion
	for rows.Next() {
		var s domain.LearnedSynonymSuggestion
		if err := rows.Scan(&s.MemoryID, &s.Term, &s.Support, &s.ProductID, &s.ProductCode,
			&s.ProductName, &s.LastSeenAt); err != nil {
			return nil, err
		}
		suggestions = append(suggestions, s)
	}
	return suggestions, rows.Err()
}

// GetSynonymSuggestionForUpdate locks one correction while it is still a suggestion; domain.ErrNotFound
// when it no longer is one.
func (r *QuoteCorrectionRepository) GetSynonymSuggestionForUpdate(ctx context.Context, q Querier,
	accountID, memoryID uuid.UUID, minSupport int,
) (*domain.LearnedSynonymSuggestion, error) {
	var s domain.LearnedSynonymSuggestion
	err := q.QueryRow(ctx, `SELECT `+synonymSuggestionColumns+`
	 FROM quote_correction_memory m
	 JOIN product p ON p.id = m.product_id AND p.account_id = m.account_id
	 WHERE `+synonymSuggestionFilter+` AND m.id = $3
	 FOR UPDATE OF m`, accountID, minSupport, memoryID).Scan(&s.MemoryID, &s.Term, &s.Support,
		&s.ProductID, &s.ProductCode, &s.ProductName, &s.LastSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// DismissSynonymSuggestion records that the administrator does not want the correction proposed
// as a synonym again; domain.ErrNotFound when it is not an undismissed catalog correction.
func (r *QuoteCorrectionRepository) DismissSynonymSuggestion(ctx context.Context, q Querier,
	accountID, memoryID uuid.UUID,
) error {
	tag, err := q.Exec(ctx, `UPDATE quote_correction_memory SET synonym_dismissed_at = now()
	 WHERE account_id = $1 AND id = $2 AND kind = 'CATALOG' AND synonym_dismissed_at IS NULL`,
		accountID, memoryID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ListPending returns unvectorized memories across accounts for the owner-run retry job.
func (r *QuoteCorrectionRepository) ListPending(ctx context.Context, q Querier,
	limit int) ([]domain.QuoteCorrectionMemory, error) {
	rows, err := q.Query(ctx, `SELECT id, account_id, kind, source_text, corrected_items,
	 product_id, embedding, created_at FROM quote_correction_memory
	 WHERE status = 'PENDING' ORDER BY created_at, id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var memories []domain.QuoteCorrectionMemory
	for rows.Next() {
		memory, scanErr := scanCorrectionMemory(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		memories = append(memories, *memory)
	}
	return memories, rows.Err()
}

// MarkReady makes one successfully embedded correction available to retrieval.
func (r *QuoteCorrectionRepository) MarkReady(ctx context.Context, q Querier, accountID,
	id uuid.UUID, embedding pgvector.Vector) error {
	tag, err := q.Exec(ctx, `UPDATE quote_correction_memory SET embedding = $3,
	 status = 'READY', last_error = NULL WHERE account_id = $1 AND id = $2`, accountID, id,
		embedding)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// RecordFailure preserves the pending state and its latest operational failure.
func (r *QuoteCorrectionRepository) RecordFailure(ctx context.Context, q Querier, accountID,
	id uuid.UUID, message string) error {
	_, err := q.Exec(ctx, `UPDATE quote_correction_memory SET last_error = $3
	 WHERE account_id = $1 AND id = $2 AND status = 'PENDING'`, accountID, id, message)
	return err
}

// HasReadyInterpretation avoids a provider call before an account has anything to retrieve.
func (r *QuoteCorrectionRepository) HasReadyInterpretation(ctx context.Context, q Querier,
	accountID uuid.UUID) (bool, error) {
	var found bool
	err := q.QueryRow(ctx, `SELECT EXISTS (
	 SELECT 1 FROM quote_correction_memory WHERE account_id = $1
	   AND kind = 'INTERPRETATION' AND status = 'READY'
	)`, accountID).Scan(&found)
	return found, err
}

// FindInterpretationExamples returns close, ready examples from the same account.
func (r *QuoteCorrectionRepository) FindInterpretationExamples(ctx context.Context, q Querier,
	accountID uuid.UUID, embedding pgvector.Vector, maxDistance float64,
	limit int) ([]domain.RFQInterpretationExample, error) {
	rows, err := q.Query(ctx, `WITH selected AS MATERIALIZED (
	 SELECT id, source_text, corrected_items, embedding <=> $2 AS distance
	 FROM quote_correction_memory WHERE account_id = $1 AND kind = 'INTERPRETATION'
	   AND status = 'READY' AND embedding <=> $2 <= $3
	 ORDER BY embedding <=> $2, support_count DESC LIMIT $4
	), touched AS (
	 UPDATE quote_correction_memory memory SET use_count = use_count + 1, last_used_at = now()
	 FROM selected WHERE memory.account_id = $1 AND memory.id = selected.id RETURNING memory.id
	)
	SELECT selected.source_text, selected.corrected_items FROM selected
	JOIN touched ON touched.id = selected.id ORDER BY selected.distance`, accountID, embedding,
		maxDistance, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var examples []domain.RFQInterpretationExample
	for rows.Next() {
		var example domain.RFQInterpretationExample
		var payload []byte
		if err := rows.Scan(&example.SourceText, &payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &example.CorrectedItems); err != nil {
			return nil, err
		}
		examples = append(examples, example)
	}
	return examples, rows.Err()
}

func normalizeCorrectionSource(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func scanCorrectionMemory(row pgx.Row) (*domain.QuoteCorrectionMemory, error) {
	var memory domain.QuoteCorrectionMemory
	var payload []byte
	err := row.Scan(&memory.ID, &memory.AccountID, &memory.Kind, &memory.SourceText, &payload,
		&memory.ProductID, &memory.Embedding, &memory.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &memory.CorrectedItems); err != nil {
			return nil, err
		}
	}
	return &memory, nil
}
