-- +goose Up
ALTER TABLE rfq
  ADD COLUMN declared_customer_name VARCHAR(255),
  ADD COLUMN declared_customer_name_dismissed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE rfq
  DROP COLUMN declared_customer_name_dismissed_at,
  DROP COLUMN declared_customer_name;
