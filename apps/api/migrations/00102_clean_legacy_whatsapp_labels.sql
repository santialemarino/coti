-- +goose Up
UPDATE client AS c
SET name = regexp_replace(c.name, ' \(\+?[0-9]{8,15}\)$', '')
WHERE c.merged_into IS NULL
  AND c.name ~ ' \(\+?[0-9]{8,15}\)$'
  AND btrim(regexp_replace(c.name, ' \(\+?[0-9]{8,15}\)$', '')) <> ''
  AND NOT EXISTS (
    SELECT 1 FROM customer_identity AS identity
    WHERE identity.account_id = c.account_id
      AND identity.tax_id = c.tax_id
      AND identity.disabled_at IS NULL
  )
  AND EXISTS (
    SELECT 1 FROM client_contact AS contact
    WHERE contact.account_id = c.account_id
      AND contact.client_id = c.id
      AND contact.kind = 'WHATSAPP'
      AND contact.retired_at IS NULL
      AND regexp_replace(contact.value, '[^0-9]', '', 'g') =
          substring(c.name FROM ' \(\+?([0-9]{8,15})\)$')
  );

UPDATE rfq AS r
SET client_label = regexp_replace(r.client_label, ' \(\+?[0-9]{8,15}\)$', '')
FROM channel AS ch, client AS c
WHERE ch.account_id = r.account_id
  AND ch.branch_id = r.branch_id
  AND ch.id = r.channel_id
  AND ch.type = 'WHATSAPP'
  AND c.account_id = r.account_id
  AND c.id = r.client_id
  AND c.merged_into IS NULL
  AND r.client_label ~ ' \(\+?[0-9]{8,15}\)$'
  AND btrim(regexp_replace(r.client_label, ' \(\+?[0-9]{8,15}\)$', '')) <> ''
  AND EXISTS (
    SELECT 1 FROM client_contact AS contact
    WHERE contact.account_id = r.account_id
      AND contact.client_id = c.id
      AND contact.kind = 'WHATSAPP'
      AND contact.retired_at IS NULL
      AND regexp_replace(contact.value, '[^0-9]', '', 'g') =
          substring(r.client_label FROM ' \(\+?([0-9]{8,15})\)$')
  );

-- +goose Down
-- Labels cannot be reconstructed; original provider payloads remain unchanged.
SELECT 1;
