-- +goose Up

-- An administrator's «Descartar» on a «Coti aprendió» suggestion, so it is not proposed again.
ALTER TABLE quote_correction_memory ADD COLUMN synonym_dismissed_at TIMESTAMPTZ;

-- How many seller corrections backed a learned synonym when it was approved.
ALTER TABLE product_synonym ADD COLUMN learned_support INTEGER;
ALTER TABLE product_synonym ADD CONSTRAINT ck_product_synonym_learned_support
  CHECK (learned_support IS NULL OR (source = 'LEARNED' AND learned_support > 0));

-- +goose Down

ALTER TABLE product_synonym DROP CONSTRAINT ck_product_synonym_learned_support;
ALTER TABLE product_synonym DROP COLUMN learned_support;
ALTER TABLE quote_correction_memory DROP COLUMN synonym_dismissed_at;
