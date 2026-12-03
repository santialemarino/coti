-- +goose Up
CREATE TABLE rfq_revision (
  account_id UUID NOT NULL REFERENCES account(id),
  rfq_id UUID PRIMARY KEY,
  revision BIGINT NOT NULL DEFAULT 1 CHECK (revision >= 0),
  CONSTRAINT fk_rfq_revision_rfq FOREIGN KEY (account_id, rfq_id)
    REFERENCES rfq(account_id, id) ON DELETE CASCADE
);

ALTER TABLE rfq_revision ENABLE ROW LEVEL SECURITY;
CREATE POLICY rfq_revision_account_isolation ON rfq_revision
  USING (account_id = app_current_account_id())
  WITH CHECK (account_id = app_current_account_id());

-- +goose StatementBegin
CREATE FUNCTION rfq_revision_affected(source_table text, owner_id uuid, source_row jsonb)
RETURNS uuid[] LANGUAGE plpgsql AS $$
DECLARE
  direct_id uuid;
  target_id uuid;
  version_id uuid;
  target_quote_id uuid;
BEGIN
  IF source_table = 'rfq' THEN
    RETURN ARRAY[(source_row->>'id')::uuid];
  END IF;

  direct_id := (source_row->>'rfq_id')::uuid;
  target_quote_id := (source_row->>'quote_id')::uuid;
  version_id := COALESCE(source_row->>'version_id', source_row->>'quote_version_id')::uuid;

  IF source_table = 'quote_item_alternative' THEN
    SELECT item.version_id INTO version_id FROM quote_item item
    WHERE item.account_id = owner_id AND item.id = (source_row->>'quote_item_id')::uuid;
  ELSIF source_table = 'quote_discount_item' THEN
    SELECT discount.quote_version_id INTO version_id FROM quote_discount discount
    WHERE discount.account_id = owner_id AND discount.id = (source_row->>'quote_discount_id')::uuid;
  END IF;

  IF target_quote_id IS NULL AND version_id IS NOT NULL THEN
    SELECT version.quote_id INTO target_quote_id FROM quote_version version
    WHERE version.account_id = owner_id AND version.id = version_id;
  END IF;

  IF target_quote_id IS NOT NULL THEN
    SELECT q.rfq_id INTO target_id FROM quote q
    WHERE q.account_id = owner_id AND q.id = target_quote_id;
  END IF;

  RETURN ARRAY[direct_id, target_id];
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION bump_rfq_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  owner_id uuid;
  affected uuid[] := '{}';
  target_id uuid;
BEGIN
  IF TG_OP = 'DELETE' OR TG_OP = 'UPDATE' THEN
    owner_id := OLD.account_id;
    affected := rfq_revision_affected(TG_TABLE_NAME, owner_id, to_jsonb(OLD));
  END IF;
  IF TG_OP = 'INSERT' OR TG_OP = 'UPDATE' THEN
    owner_id := NEW.account_id;
    affected := affected || rfq_revision_affected(TG_TABLE_NAME, owner_id, to_jsonb(NEW));
  END IF;

  FOR target_id IN SELECT DISTINCT id FROM unnest(affected) AS ids(id) WHERE id IS NOT NULL ORDER BY id
  LOOP
    IF TG_OP = 'DELETE' THEN
      UPDATE rfq_revision SET revision = revision + 1
      WHERE account_id = owner_id AND rfq_id = target_id;
    ELSE
      INSERT INTO rfq_revision (account_id, rfq_id)
      SELECT account_id, id FROM rfq WHERE account_id = owner_id AND id = target_id
      ON CONFLICT (rfq_id) DO UPDATE SET revision = rfq_revision.revision + 1
      WHERE rfq_revision.account_id = EXCLUDED.account_id;
    END IF;
  END LOOP;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

INSERT INTO rfq_revision (account_id, rfq_id, revision)
  SELECT account_id, id, 0 FROM rfq;

CREATE TRIGGER trg_rfq_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON rfq
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_version_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_version
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_item_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_item
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_item_alternative_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_item_alternative
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_discount_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_discount
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_discount_item_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_discount_item
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_send_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_send
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_client_action_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON client_action
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_message_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_message
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_handler_decision_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON handler_decision
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_quote_status_change_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON quote_status_change
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_rfq_status_change_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON rfq_status_change
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_rfq_attachment_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON rfq_attachment
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_inbound_channel_message_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON inbound_channel_message
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_invoice_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON invoice
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_whatsapp_order_choice_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON whatsapp_order_choice
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_rfq_intake_window_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON rfq_intake_window
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

CREATE TRIGGER trg_message_batch_rfq_revision
  AFTER INSERT OR UPDATE OR DELETE ON message_batch
  FOR EACH ROW EXECUTE FUNCTION bump_rfq_revision();

-- +goose Down
DROP TRIGGER trg_rfq_rfq_revision ON rfq;
DROP TRIGGER trg_quote_rfq_revision ON quote;
DROP TRIGGER trg_quote_version_rfq_revision ON quote_version;
DROP TRIGGER trg_quote_item_rfq_revision ON quote_item;
DROP TRIGGER trg_quote_item_alternative_rfq_revision ON quote_item_alternative;
DROP TRIGGER trg_quote_discount_rfq_revision ON quote_discount;
DROP TRIGGER trg_quote_discount_item_rfq_revision ON quote_discount_item;
DROP TRIGGER trg_quote_send_rfq_revision ON quote_send;
DROP TRIGGER trg_client_action_rfq_revision ON client_action;
DROP TRIGGER trg_quote_message_rfq_revision ON quote_message;
DROP TRIGGER trg_handler_decision_rfq_revision ON handler_decision;
DROP TRIGGER trg_quote_status_change_rfq_revision ON quote_status_change;
DROP TRIGGER trg_rfq_status_change_rfq_revision ON rfq_status_change;
DROP TRIGGER trg_rfq_attachment_rfq_revision ON rfq_attachment;
DROP TRIGGER trg_inbound_channel_message_rfq_revision ON inbound_channel_message;
DROP TRIGGER trg_invoice_rfq_revision ON invoice;
DROP TRIGGER trg_whatsapp_order_choice_rfq_revision ON whatsapp_order_choice;
DROP TRIGGER trg_rfq_intake_window_rfq_revision ON rfq_intake_window;
DROP TRIGGER trg_message_batch_rfq_revision ON message_batch;
DROP FUNCTION bump_rfq_revision();
DROP FUNCTION rfq_revision_affected(text, uuid, jsonb);
DROP TABLE rfq_revision;
