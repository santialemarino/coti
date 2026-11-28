-- When the customer first saw a delivered quote: WhatsApp reported it read, or the portal rendered it.

-- +goose Up
ALTER TABLE quote_send ADD COLUMN viewed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE quote_send DROP COLUMN viewed_at;
