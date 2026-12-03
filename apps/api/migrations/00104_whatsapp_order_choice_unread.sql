-- +goose Up
ALTER TABLE whatsapp_order_choice
  ADD COLUMN last_material_at TIMESTAMPTZ,
  ADD COLUMN seller_seen_at TIMESTAMPTZ;
CREATE INDEX idx_whatsapp_order_choice_waiting_quote
  ON whatsapp_order_choice(account_id, branch_id, quote_id) WHERE status = 'WAITING';

-- +goose Down
DROP INDEX idx_whatsapp_order_choice_waiting_quote;
ALTER TABLE whatsapp_order_choice
  DROP COLUMN seller_seen_at,
  DROP COLUMN last_material_at;
