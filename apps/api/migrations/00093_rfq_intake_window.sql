-- The span in which one WhatsApp sender's messages still join the order the first one opened. The
-- order is read once closes_at passes. appended_at marks a later message that reached the order
-- after it was drafted, and appended_item_ids the lines it added, which the seller can split back out.

-- +goose Up
CREATE TABLE rfq_intake_window (
  account_id  UUID NOT NULL,
  rfq_id      UUID NOT NULL,
  branch_id   UUID NOT NULL,
  channel_id  UUID NOT NULL,
  sender_id   VARCHAR(255) NOT NULL,
  opened_at   TIMESTAMPTZ NOT NULL,
  closes_at   TIMESTAMPTZ NOT NULL,
  appended_at TIMESTAMPTZ,
  appended_item_ids UUID[] NOT NULL DEFAULT '{}',
  PRIMARY KEY (account_id, rfq_id),
  CONSTRAINT fk_rfq_intake_window_rfq FOREIGN KEY (account_id, rfq_id) REFERENCES rfq(account_id, id),
  CONSTRAINT ck_rfq_intake_window_span CHECK (closes_at >= opened_at)
);

CREATE INDEX idx_rfq_intake_window_sender
  ON rfq_intake_window (account_id, channel_id, sender_id, opened_at DESC);
CREATE INDEX idx_rfq_intake_window_closes ON rfq_intake_window (rfq_id, closes_at);

ALTER TABLE rfq_intake_window ENABLE ROW LEVEL SECURITY;
CREATE POLICY rfq_intake_window_account_isolation ON rfq_intake_window
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());

-- +goose Down
DROP TABLE rfq_intake_window;
