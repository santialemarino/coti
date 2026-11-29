-- +goose Up

ALTER TYPE ai_operation ADD VALUE IF NOT EXISTS 'CATALOG_ALTERNATIVE_REVIEW';

-- +goose Down

-- PostgreSQL enum values are intentionally append-only.
