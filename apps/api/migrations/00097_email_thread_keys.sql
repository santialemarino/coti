-- +goose Up

-- An email's own Message-ID and its Gmail thread, so a reply can find the order its thread is about.
ALTER TABLE inbound_channel_message
  ADD COLUMN email_message_id VARCHAR(255),
  ADD COLUMN email_thread_id  VARCHAR(255);

CREATE INDEX idx_inbound_channel_message_email_message
  ON inbound_channel_message (account_id, channel_id, email_message_id)
  WHERE email_message_id IS NOT NULL;
CREATE INDEX idx_inbound_channel_message_email_thread
  ON inbound_channel_message (account_id, channel_id, email_thread_id)
  WHERE email_thread_id IS NOT NULL;

-- +goose Down

DROP INDEX idx_inbound_channel_message_email_thread;
DROP INDEX idx_inbound_channel_message_email_message;
ALTER TABLE inbound_channel_message DROP COLUMN email_thread_id, DROP COLUMN email_message_id;
