-- +goose Up
CREATE INDEX idx_rfq_status_change_rfq
  ON rfq_status_change (account_id, rfq_id, new_status, changed_at DESC);
CREATE INDEX idx_quote_status_change_quote
  ON quote_status_change (account_id, quote_id, new_status, changed_at DESC);
CREATE INDEX idx_rfq_account_open_created
  ON rfq (account_id, created_at DESC) WHERE archived_at IS NULL;

-- +goose Down
DROP INDEX idx_rfq_account_open_created;
DROP INDEX idx_quote_status_change_quote;
DROP INDEX idx_rfq_status_change_rfq;
