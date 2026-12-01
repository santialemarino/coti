-- +goose Up
ALTER TABLE rfq_intake_window
  ADD COLUMN applied_attachment_ids UUID[] NOT NULL DEFAULT '{}',
  ADD COLUMN appended_quantity_changes JSONB NOT NULL DEFAULT '[]',
  ADD COLUMN seller_split BOOLEAN NOT NULL DEFAULT FALSE,
  ADD CONSTRAINT ck_rfq_intake_quantity_changes CHECK (jsonb_typeof(appended_quantity_changes) = 'array');

-- +goose Down
ALTER TABLE rfq_intake_window
  DROP CONSTRAINT ck_rfq_intake_quantity_changes,
  DROP COLUMN seller_split,
  DROP COLUMN appended_quantity_changes,
  DROP COLUMN applied_attachment_ids;
