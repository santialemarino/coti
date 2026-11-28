-- When the customer first saw a delivered quote: WhatsApp reported it read, or the portal rendered it.

-- +goose Up
ALTER TABLE quote_send ADD COLUMN viewed_at TIMESTAMPTZ;
-- The order list reads every send of each order's current version, whatever its status.
CREATE INDEX idx_quote_send_version ON quote_send(account_id, version_id);

-- +goose Down
DROP INDEX idx_quote_send_version;
ALTER TABLE quote_send DROP COLUMN viewed_at;
