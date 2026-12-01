-- +goose Up
CREATE TYPE whatsapp_order_choice_status AS ENUM ('WAITING', 'NEW', 'EXISTING');
CREATE TABLE whatsapp_order_choice (
  rfq_id UUID PRIMARY KEY,
  account_id UUID NOT NULL REFERENCES account(id),
  branch_id UUID NOT NULL,
  channel_id UUID NOT NULL,
  quote_id UUID NOT NULL,
  quote_number BIGINT NOT NULL,
  other_live_quotes INTEGER NOT NULL DEFAULT 0 CHECK (other_live_quotes >= 0),
  sender_id VARCHAR(255) NOT NULL,
  status whatsapp_order_choice_status NOT NULL DEFAULT 'WAITING',
  prompt_sent_at TIMESTAMPTZ,
  expires_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (account_id, rfq_id) REFERENCES rfq(account_id, id) ON DELETE CASCADE,
  FOREIGN KEY (account_id, branch_id, quote_id) REFERENCES quote(account_id, branch_id, id),
  FOREIGN KEY (account_id, branch_id, channel_id) REFERENCES channel(account_id, branch_id, id)
);
CREATE UNIQUE INDEX uq_whatsapp_order_choice_waiting
  ON whatsapp_order_choice(account_id, branch_id, channel_id, sender_id) WHERE status = 'WAITING';
ALTER TABLE whatsapp_order_choice ENABLE ROW LEVEL SECURITY;
CREATE POLICY whatsapp_order_choice_account_isolation ON whatsapp_order_choice
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());

-- +goose Down
DROP TABLE whatsapp_order_choice;
DROP TYPE whatsapp_order_choice_status;
