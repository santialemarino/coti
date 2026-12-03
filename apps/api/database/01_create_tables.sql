CREATE TYPE iva_condition AS ENUM ('REGISTERED', 'MONOTRIBUTO', 'EXEMPT', 'FINAL_CONSUMER');
CREATE TYPE vat_rate AS ENUM ('VAT_0', 'VAT_2_5', 'VAT_5', 'VAT_10_5', 'VAT_21', 'VAT_27', 'EXEMPT');
CREATE TYPE invoice_type AS ENUM ('A', 'B', 'C');
CREATE TYPE invoice_status AS ENUM ('PENDING', 'ISSUED', 'REJECTED');
CREATE TYPE receiver_doc_type AS ENUM ('CUIT', 'DNI', 'NONE');
CREATE TYPE arca_environment AS ENUM ('HOMOLOGATION', 'PRODUCTION');
CREATE TYPE voucher_kind AS ENUM ('INVOICE', 'CREDIT_NOTE');
-- Coti — consolidated reference schema.
--
-- This file is READ, never applied: the executable source is the goose chain in
-- apps/api/migrations/, and `pnpm db:init` builds a fresh database by running it. This file
-- has to reflect the result of that chain.
--
-- It is what you consult to know the current shape of the model: a SELECT column list, a
-- scan order and a domain struct's fields all have to agree with what is here.

CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS unaccent;

-- The lexical half of the catalog search reads this configuration. Informal RFQ text drops
-- accents constantly, so "hormigon" has to reach "hormigón"; the stock spanish one keeps them.
CREATE TEXT SEARCH CONFIGURATION spanish_unaccent (COPY = spanish);
ALTER TEXT SEARCH CONFIGURATION spanish_unaccent
  ALTER MAPPING FOR hword, hword_part, word WITH unaccent, spanish_stem;

-- =============================================================================
-- ENUMS
-- =============================================================================

-- FAILED is terminal and never produces a quote: it is where an RFQ lands when reading it
-- never finished, so a seller can tell one apart from an order still being read.
CREATE TYPE rfq_status AS ENUM ('RECEIVED', 'GENERATED', 'FAILED');

-- DRAFT: the quote exists with matched materials but no accepted prices. It is the state
-- while the RFQ is GENERATED, and what lets the state x intention matrix evaluate on one
-- input. "Archived" is not a state: it is the orthogonal quote.archived_at flag.
CREATE TYPE quote_status AS ENUM (
  'DRAFT',
  'QUOTED',
  'SENT',
  'CHANGE_REQUESTED',
  'ACCEPTED',
  'REJECTED'
);

CREATE TYPE user_role AS ENUM ('ADMIN', 'SELLER');

CREATE TYPE onboarding_status AS ENUM ('IN_PROGRESS', 'COMPLETED', 'DISMISSED');
CREATE TYPE onboarding_step_status AS ENUM ('COMPLETED', 'SKIPPED');

-- Unmatched items are flagged, never discarded.
CREATE TYPE item_match_status AS ENUM ('MATCHED', 'AMBIGUOUS', 'NO_MATCH');

CREATE TYPE product_alternative_type AS ENUM ('EQUIVALENT', 'PREMIUM', 'ECONOMY');

-- Where a synonym came from: a person loaded it, the matching pipeline proposed it, or it
-- arrived with a bulk load (which is where the seed rows land).
CREATE TYPE product_synonym_source AS ENUM ('MANUAL', 'LEARNED', 'IMPORTED');

CREATE TYPE quote_item_alternative_type AS ENUM ('PRODUCT', 'COMBO');
CREATE TYPE quote_item_alternative_origin AS ENUM ('AI', 'SELLER');

CREATE TYPE client_action_type AS ENUM ('ACCEPT', 'REJECT', 'REQUEST_CHANGE', 'COMMENT');

-- Discount engine. ITEM_SET covers several lines; the catalog combo is a different entity.
-- Validity is an orthogonal axis, not a type.
CREATE TYPE promotion_condition_type AS ENUM ('PER_ITEM', 'QUANTITY_TIERED', 'ITEM_SET', 'ON_TOTAL');
CREATE TYPE promotion_action_type AS ENUM ('PERCENTAGE', 'FIXED_AMOUNT', 'SPECIAL_PRICE');
CREATE TYPE discount_scope AS ENUM ('ITEM', 'ITEM_SET', 'TOTAL');
CREATE TYPE discount_origin AS ENUM ('AUTOMATIC', 'AI_ADAPTATION', 'MANUAL_SELLER');

-- channel_type is the mechanism a request arrived by, not where the client stood:
-- MANUAL_ENTRY covers the counter, the phone and any channel we do not integrate, because
-- in all of them the seller types the order in. client_origin answers a different question —
-- where the client came from — and is its own type for that reason.
CREATE TYPE channel_type AS ENUM ('WHATSAPP', 'EMAIL', 'WEBAPP', 'MANUAL_ENTRY');
CREATE TYPE client_origin AS ENUM ('WHATSAPP', 'EMAIL', 'WEBAPP', 'PHONE', 'WALK_IN');
CREATE TYPE attachment_type AS ENUM ('IMAGE', 'PDF', 'SPREADSHEET', 'AUDIO', 'TEXT', 'OTHER');
CREATE TYPE attachment_processing_status AS ENUM ('PENDING', 'PROCESSING', 'DONE', 'FAILED');

CREATE TYPE send_format AS ENUM ('WEBAPP_LINK', 'PDF', 'MESSAGE');
CREATE TYPE send_tracking_status AS ENUM ('PENDING', 'SENT', 'DELIVERED', 'VIEWED', 'FAILED');

CREATE TYPE handler_seller_decision AS ENUM ('APPROVED_AS_IS', 'EDITED', 'REJECTED', 'MANUAL_OVERRIDE');
CREATE TYPE notification_status AS ENUM ('PENDING', 'SENT', 'FAILED');

CREATE TYPE job_run_status AS ENUM ('RUNNING', 'SUCCEEDED', 'FAILED');

-- What a single-use link entitles its bearer to do without a session.
CREATE TYPE auth_token_type AS ENUM ('PASSWORD_RESET', 'EMAIL_VERIFICATION', 'INVITE');

-- Conversational engine. The seller and the system are context, not a trigger.
CREATE TYPE message_author_type AS ENUM ('CLIENT', 'SELLER', 'SYSTEM');
CREATE TYPE message_batch_status AS ENUM ('OPEN', 'CLOSED', 'PROCESSING', 'PROCESSED', 'FAILED');
CREATE TYPE message_batch_failure_reason AS ENUM ('UNPROCESSABLE', 'ATTEMPTS_EXHAUSTED');
-- What an inbound message that opened no order was read as.
CREATE TYPE inbound_message_kind AS ENUM ('GREETING', 'QUESTION', 'OTHER', 'AUTOMATED');
-- Which recipe a «bajame el precio» runs first when the customer did not say.
CREATE TYPE lower_price_strategy AS ENUM ('FIND_CHEAPER_ALTERNATIVES', 'ADAPT_TO_REACH_DISCOUNT');

-- What an AI provider call was paid for. One value per call site that spends, so a cost report
-- groups by the work, not by the provider method.
CREATE TYPE ai_operation AS ENUM (
  'RFQ_EXTRACTION',
  'AUDIO_TRANSCRIPTION',
  'INTERPRETATION_LOOKUP',
  'CATALOG_SEARCH',
  'CATALOG_MATCH_REVIEW',
  'CATALOG_EMBEDDING',
  'CORRECTION_LEARNING',
  'CHANGE_REQUEST_HANDLING',
  'FOLLOWUP_DRAFT',
  'CATALOG_ALTERNATIVE_REVIEW'
);

-- =============================================================================
-- FUNCTIONS
-- =============================================================================

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS TRIGGER AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Inactivity is quote.updated_at: raising the follow-up flag must not count as activity, and any other
-- write to the quote is activity that settles the flag.
CREATE OR REPLACE FUNCTION set_quote_updated_at() RETURNS TRIGGER AS $$
BEGIN
  IF NEW.updated_at = OLD.updated_at
     AND (NEW.needs_followup, NEW.followup_flagged_at) IS DISTINCT FROM (OLD.needs_followup, OLD.followup_flagged_at)
     AND to_jsonb(NEW) - ARRAY['needs_followup', 'followup_flagged_at'] = to_jsonb(OLD) - ARRAY['needs_followup', 'followup_flagged_at'] THEN
    RETURN NEW;
  END IF;
  NEW.updated_at = now();
  NEW.needs_followup = FALSE;
  NEW.followup_flagged_at = NULL;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Resolves the request's account from the per-transaction GUC. current_setting with its
-- second argument true returns NULL when unset, so a session with no context matches no
-- row: it fails closed.
CREATE OR REPLACE FUNCTION app_current_account_id() RETURNS UUID
  LANGUAGE sql STABLE
  AS $$ SELECT NULLIF(current_setting('app.current_account_id', true), '')::uuid $$;

-- Called by every data migration: under forced RLS, or as a non-owner, its statements would match
-- zero rows.
CREATE FUNCTION assert_migration_sees_all_rows(VARIADIC tables regclass[]) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
 target regclass;
BEGIN
 IF (SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user) THEN
  RETURN;
 END IF;
 FOREACH target IN ARRAY tables LOOP
  IF EXISTS(SELECT 1 FROM pg_class WHERE oid=target AND relrowsecurity AND (relforcerowsecurity OR NOT pg_has_role(current_user,relowner,'USAGE'))) THEN
   RAISE EXCEPTION 'Row level security filters % for role %; a data migration on it would silently touch zero rows', target, current_user
    USING HINT='Run the migration as a superuser or a BYPASSRLS role.';
  END IF;
 END LOOP;
END;
$$;

-- =============================================================================
-- IDENTITY / TENANT
-- =============================================================================

CREATE TYPE quote_delivery_purpose AS ENUM ('QUOTE', 'FOLLOWUP');

CREATE TABLE account (
  followup_template TEXT CHECK (followup_template IS NULL OR length(followup_template) BETWEEN 1 AND 2000),
  public_hostname VARCHAR(253) CONSTRAINT uq_account_public_hostname UNIQUE
    CONSTRAINT ck_account_public_hostname CHECK (public_hostname = lower(public_hostname) AND public_hostname ~ '^[a-z0-9][a-z0-9.-]*[a-z0-9]$'),
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name            VARCHAR(255) NOT NULL,
  legal_name      VARCHAR(255),
  tax_id          VARCHAR(255),
  brand_logo_url  VARCHAR(512),
  brand_color     VARCHAR(32),
  is_active       BOOLEAN NOT NULL DEFAULT TRUE,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  iva_condition iva_condition,
  prices_include_vat BOOLEAN NOT NULL DEFAULT TRUE,
  invoice_profile JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(invoice_profile) = 'object'),
  preferred_lower_price_strategy lower_price_strategy NOT NULL DEFAULT 'FIND_CHEAPER_ALTERNATIVES',
  -- Whether the corralón invoices with Coti; off hides invoicing and refuses issuing.
  invoicing_enabled BOOLEAN NOT NULL DEFAULT FALSE,
  -- Whether «Marcar cobrado» starts with «Facturar también» ticked.
  invoice_on_payment BOOLEAN NOT NULL DEFAULT FALSE,
  -- Whether a customer's WhatsApp acceptance the backend confirms becomes ACCEPTED on its own;
  -- off, it waits for the seller's confirmation.
  whatsapp_auto_accept BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE account_onboarding (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id     UUID NOT NULL,
  flow_version   INTEGER NOT NULL DEFAULT 1 CHECK (flow_version > 0),
  status         onboarding_status NOT NULL DEFAULT 'IN_PROGRESS',
  current_step   VARCHAR(64) NOT NULL DEFAULT 'WELCOME',
  completed_at   TIMESTAMPTZ,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  checklist_hidden_at TIMESTAMPTZ,
  CONSTRAINT uq_account_onboarding_account UNIQUE (account_id)
);

CREATE TABLE onboarding_step_progress (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id     UUID NOT NULL,
  onboarding_id  UUID NOT NULL,
  step_key       VARCHAR(64) NOT NULL,
  status         onboarding_step_status NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_onboarding_step UNIQUE (onboarding_id, step_key)
);

CREATE TABLE branch (
  point_of_sale INTEGER CHECK (point_of_sale BETWEEN 1 AND 99998),
  CONSTRAINT uq_branch_point_of_sale UNIQUE (account_id, point_of_sale),
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id          UUID NOT NULL,
  name                VARCHAR(255) NOT NULL,
  address             VARCHAR(255),
  default_expiry_days INTEGER NOT NULL DEFAULT 7,
  is_active           BOOLEAN NOT NULL DEFAULT TRUE,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Bumping session_epoch invalidates every outstanding access token, which is immediate
-- logout without a blacklist. locked_until closes out the failed-attempt counter.
CREATE TABLE app_user (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id        UUID NOT NULL,
  name              VARCHAR(255) NOT NULL,
  email             VARCHAR(255) NOT NULL,
  password_hash     VARCHAR(255) NOT NULL,
  role              user_role NOT NULL,
  is_active         BOOLEAN NOT NULL DEFAULT TRUE,
  session_epoch     INTEGER NOT NULL DEFAULT 1,
  last_login_at     TIMESTAMPTZ,
  failed_attempts   INTEGER NOT NULL DEFAULT 0,
  locked_until      TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  email_verified_at TIMESTAMPTZ,
  CONSTRAINT uq_app_user_email UNIQUE (account_id, email),
  CONSTRAINT uq_app_user_account_id UNIQUE (account_id, id)
);

CREATE TABLE user_branch (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  user_id    UUID NOT NULL,
  branch_id  UUID NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_user_branch UNIQUE (user_id, branch_id)
);

-- Single-use refresh tokens, rotated per family. Only the SHA-256 is stored: the raw value
-- is high-entropy, so a slow hash is unnecessary. Replaying a consumed token past the grace
-- window revokes the whole family as theft.
CREATE TABLE refresh_token (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id  UUID NOT NULL,
  user_id     UUID NOT NULL,
  family_id   UUID NOT NULL,
  token_hash  CHAR(64) NOT NULL,
  expires_at  TIMESTAMPTZ NOT NULL,
  consumed_at TIMESTAMPTZ,
  revoked_at  TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_refresh_token_hash UNIQUE (token_hash)
);

-- Single-use tokens a user presents instead of a session: the password-recovery link, the
-- address-verification link and the invite link. consumed_at is what makes them single use,
-- and the row survives its use so a replay is a rejection rather than a miss.
CREATE TABLE auth_token (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id  UUID NOT NULL,
  user_id     UUID NOT NULL,
  type        auth_token_type NOT NULL,
  token_hash  CHAR(64) NOT NULL,
  expires_at  TIMESTAMPTZ NOT NULL,
  consumed_at TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_auth_token_hash UNIQUE (token_hash)
);

-- The single-use link the team hands a corralón so it can register while public sign-up is closed.
-- Pre-account, so no row level security: only the owner role reads or writes it. Only the SHA-256
-- of the token is stored, and account_id records which registration used it.
CREATE TABLE signup_invite (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  token_hash  CHAR(64) NOT NULL,
  email       VARCHAR(255),
  note        VARCHAR(500),
  expires_at  TIMESTAMPTZ NOT NULL,
  used_at     TIMESTAMPTZ,
  account_id  UUID,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_signup_invite_token_hash UNIQUE (token_hash),
  CONSTRAINT fk_signup_invite_account FOREIGN KEY (account_id) REFERENCES account(id),
  CONSTRAINT ck_signup_invite_used CHECK ((used_at IS NULL) = (account_id IS NULL))
);

-- =============================================================================
-- CATALOG
-- =============================================================================

CREATE TABLE product_family (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name       VARCHAR(255) NOT NULL UNIQUE,
  sort_order INTEGER NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE product_subgroup (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  family_id  UUID NOT NULL,
  name       VARCHAR(255) NOT NULL,
  sort_order INTEGER NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_product_subgroup_family_name UNIQUE (family_id, name),
  CONSTRAINT uq_product_subgroup_family_order UNIQUE (family_id, sort_order),
  CONSTRAINT uq_product_subgroup_id_family UNIQUE (id, family_id)
);

-- The catalog belongs to the account: one product row, one embedding, one set of synonyms
-- and alternatives per account. Which branch carries it and with how much stock lives in
-- branch_product; the price in product_price.
CREATE TABLE product (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id     UUID NOT NULL,
  code           VARCHAR(255),
  canonical_name VARCHAR(255) NOT NULL,
  description    VARCHAR(512),
  unit           VARCHAR(64),
  embedding      VECTOR(1536),
  is_active      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  family_id      UUID,
  subgroup_id    UUID,
  image_id       UUID,
  -- Older than updated_at means the row was edited after it was embedded, which is how the
  -- backfill knows what to re-embed without re-embedding the whole catalog.
  embedding_updated_at TIMESTAMPTZ,
  search_document TSVECTOR
    GENERATED ALWAYS AS (
      to_tsvector('spanish_unaccent'::regconfig, canonical_name || ' ' || coalesce(description, ''))
    ) STORED,
  vat_rate vat_rate NOT NULL DEFAULT 'VAT_21'
);

CREATE TABLE branch_product (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  branch_id  UUID NOT NULL,
  product_id UUID NOT NULL,
  stock      NUMERIC(14,2),
  is_active  BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_branch_product UNIQUE (branch_id, product_id)
);

-- Colloquial trade terms that improve lexical catalog matching.
CREATE TABLE product_synonym (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  product_id UUID NOT NULL,
  term       VARCHAR(255) NOT NULL,
  source     product_synonym_source NOT NULL DEFAULT 'MANUAL',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  search_document TSVECTOR
    GENERATED ALWAYS AS (to_tsvector('spanish_unaccent'::regconfig, term)) STORED,
  -- How many seller corrections backed a learned synonym when it was approved.
  learned_support INTEGER,
  CONSTRAINT ck_product_synonym_learned_support
    CHECK (learned_support IS NULL OR (source = 'LEARNED' AND learned_support > 0))
);

-- Validity-versioned history: never updated in place.
CREATE TABLE product_price (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  branch_id  UUID NOT NULL,
  product_id UUID NOT NULL,
  user_id    UUID,
  price      NUMERIC(14,2) NOT NULL,
  currency   VARCHAR(8) NOT NULL DEFAULT 'ARS',
  min_price  NUMERIC(14,2),
  valid_from TIMESTAMPTZ NOT NULL,
  valid_to   TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE product_alternative (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id             UUID NOT NULL,
  base_product_id        UUID NOT NULL,
  alternative_product_id UUID NOT NULL,
  type                   product_alternative_type NOT NULL,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_product_alternative UNIQUE (base_product_id, alternative_product_id)
);

CREATE UNIQUE INDEX uq_product_alternative_recommendation
  ON product_alternative (account_id, base_product_id, type)
  WHERE type IN ('ECONOMY', 'PREMIUM');

-- A composite product sold as one unit. Different from the ITEM_SET promotion type.
-- Account-scoped like the product: per-branch availability lives in branch_combo. It has no
-- price of its own — that derives from its items, already priced per branch — and no stock,
-- which derives from its components.
CREATE TABLE combo (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id  UUID NOT NULL,
  name        VARCHAR(255) NOT NULL,
  description VARCHAR(512),
  is_active   BOOLEAN NOT NULL DEFAULT TRUE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE combo_item (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  combo_id   UUID NOT NULL,
  product_id UUID NOT NULL,
  quantity   NUMERIC(14,2) NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- The item's place in the combo, in the order the administrator entered it, from 0.
  position   SMALLINT NOT NULL CHECK (position >= 0),
  CONSTRAINT uq_combo_item_position UNIQUE (combo_id, position)
);

-- The combo's commercial availability per branch, mirroring branch_product. No price and no
-- stock: both derive from the items.
CREATE TABLE branch_combo (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  branch_id  UUID NOT NULL,
  combo_id   UUID NOT NULL,
  is_active  BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_branch_combo UNIQUE (branch_id, combo_id)
);

-- =============================================================================
-- CLIENTS
-- =============================================================================

-- Contact details are nullable: a counter sale with none is allowed and enriched later.
-- Provisional clients have no fiscal identifier.
-- uq_client_account exists so a child can reference the (account, client) pair rather than the id
-- alone: the id alone would let another account's client be attached.
CREATE TABLE client (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id     UUID NOT NULL,
  name           VARCHAR(255),
  phone          VARCHAR(64),
  email          VARCHAR(255),
  origin_channel client_origin,
  merged_into UUID,
  notes          VARCHAR(512),
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_client_account UNIQUE (account_id, id),
  CONSTRAINT fk_client_merge FOREIGN KEY (account_id,merged_into) REFERENCES client(account_id,id),
  CONSTRAINT ck_client_merge CHECK(merged_into IS NULL OR merged_into<>id),
  legal_name VARCHAR(255),
  -- CUIT or CUIL, only from the customer's own account.
  tax_id VARCHAR(11) CONSTRAINT ck_client_tax_id CHECK (tax_id ~ '^[0-9]{11}$'),
  iva_condition iva_condition,
  fiscal_address VARCHAR(255),
  -- A consumidor final's DNI, loaded by the seller; not unique.
  dni VARCHAR(8) CONSTRAINT ck_client_dni CHECK (dni ~ '^[0-9]{7,8}$')
);

CREATE TYPE client_tag_rule_kind AS ENUM ('RECURRING', 'ABANDONER');

CREATE TABLE tag (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  name       VARCHAR(128) NOT NULL,
  color      VARCHAR(32),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  rule_kind client_tag_rule_kind,
  rule_enabled BOOLEAN,
  rule_minimum INTEGER,
  rule_window_days INTEGER,
  CONSTRAINT ck_tag_rule CHECK (
    (rule_kind IS NULL AND rule_enabled IS NULL AND rule_minimum IS NULL AND rule_window_days IS NULL)
    OR (rule_kind IS NOT NULL AND rule_enabled IS NOT NULL
      AND (rule_minimum IS NULL OR rule_minimum > 0)
      AND (rule_window_days IS NULL OR rule_window_days >= 0))
  ),
  CONSTRAINT uq_tag_account_rule UNIQUE (account_id, rule_kind),
  CONSTRAINT uq_tag_account UNIQUE (account_id, id)
);

CREATE TABLE client_tag (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  client_id  UUID NOT NULL,
  tag_id     UUID NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_client_tag UNIQUE (client_id, tag_id)
);

CREATE TABLE client_tag_exclusion (
  account_id UUID NOT NULL,
  client_id  UUID NOT NULL,
  tag_id     UUID NOT NULL,
  PRIMARY KEY (account_id, client_id, tag_id),
  CONSTRAINT fk_client_tag_exclusion_client FOREIGN KEY (account_id, client_id) REFERENCES client(account_id, id),
  CONSTRAINT fk_client_tag_exclusion_tag FOREIGN KEY (account_id, tag_id) REFERENCES tag(account_id, id)
);

-- =============================================================================
-- CHANNELS / INTAKE
-- =============================================================================

-- identifier is which instance of the channel this is: the WhatsApp number, the mailbox. It
-- stays NULL on channels a branch can only have one of, and for those the partial index is
-- what holds uniqueness up, since the composite constraint does not compare NULLs.
CREATE TABLE channel (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  branch_id  UUID NOT NULL,
  type       channel_type NOT NULL,
  config     JSONB,
  is_active  BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  identifier VARCHAR(255),
  CONSTRAINT uq_channel_branch_type_identifier UNIQUE (branch_id, type, identifier),
  CONSTRAINT uq_channel_account_branch UNIQUE(account_id,branch_id,id)
);

-- One provider event reserves the RFQ it starts, the quote_message that continues a sent quote's
-- conversation, or — for a message that is not an order — neither, carrying the kind it was read
-- as. The external identifier is unique per channel, so a retried webhook resumes the same outcome
-- rather than creating another.
CREATE TABLE inbound_channel_message (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id           UUID NOT NULL,
  branch_id            UUID NOT NULL,
  channel_id           UUID NOT NULL,
  rfq_id               UUID,
  quote_message_id     UUID,
  external_message_id  VARCHAR(255) NOT NULL,
  sender_id            VARCHAR(255) NOT NULL,
  sender_label         VARCHAR(255),
  body                 TEXT NOT NULL,
  payload              JSONB NOT NULL,
  provider_received_at TIMESTAMPTZ NOT NULL,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  kind                 inbound_message_kind,
  -- Set when the seller puts a message that is not an order away.
  dismissed_at         TIMESTAMPTZ,
  -- An email's own Message-ID and its Gmail thread, so a reply can find the order its thread is about.
  email_message_id     VARCHAR(255),
  email_thread_id      VARCHAR(255),
  CONSTRAINT uq_inbound_channel_message_external UNIQUE (channel_id, external_message_id),
  CONSTRAINT ck_inbound_channel_message_target CHECK (
    (rfq_id IS NOT NULL AND quote_message_id IS NULL AND kind IS NULL)
    OR (rfq_id IS NULL AND quote_message_id IS NOT NULL AND kind IS NULL)
    OR (rfq_id IS NULL AND quote_message_id IS NULL AND kind IS NOT NULL)),
  CONSTRAINT ck_inbound_channel_message_dismissed
    CHECK (dismissed_at IS NULL OR kind IS NOT NULL)
);

CREATE INDEX idx_inbound_channel_message_email_message
  ON inbound_channel_message (account_id, channel_id, email_message_id)
  WHERE email_message_id IS NOT NULL;
CREATE INDEX idx_inbound_channel_message_email_thread
  ON inbound_channel_message (account_id, channel_id, email_thread_id)
  WHERE email_thread_id IS NOT NULL;

CREATE TABLE gmail_mailbox (
  channel_id               UUID PRIMARY KEY REFERENCES channel(id),
  account_id               UUID NOT NULL REFERENCES account(id),
  branch_id                UUID NOT NULL REFERENCES branch(id),
  email_address            TEXT NOT NULL,
  refresh_token_ciphertext TEXT NOT NULL,
  history_id               TEXT NOT NULL,
  connected_at             TIMESTAMPTZ NOT NULL,
  initial_sync_pending     BOOLEAN NOT NULL DEFAULT TRUE,
  last_synced_at           TIMESTAMPTZ,
  updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE gmail_authorization_state (
  state_hash          BYTEA PRIMARY KEY,
  account_id          UUID NOT NULL REFERENCES account(id),
  branch_id           UUID NOT NULL REFERENCES branch(id),
  channel_id          UUID NOT NULL REFERENCES channel(id),
  user_id             UUID NOT NULL REFERENCES app_user(id),
  session_epoch       INTEGER NOT NULL,
  verifier_ciphertext TEXT NOT NULL,
  expires_at          TIMESTAMPTZ NOT NULL
);

-- What the client asked for. Separate from quote: the UI stepper is a projection over both,
-- not a third entity.
CREATE TABLE rfq (
  archived_at TIMESTAMPTZ,
 CONSTRAINT uq_rfq_account_id UNIQUE(account_id,id),
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id  UUID NOT NULL,
  branch_id   UUID NOT NULL,
  client_id   UUID,
  channel_id  UUID NOT NULL,
  raw_text    TEXT,
  status      rfq_status NOT NULL DEFAULT 'RECEIVED',
  work_type   VARCHAR(255),
  received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Who the order is for when there is no client record: on manual entry the seller notes a
  -- loose name and client_id stays NULL. It describes this order, not a person to match.
  client_label VARCHAR(255),
  -- When the client was told the order arrived; claimed once, so it is never sent twice.
  acknowledged_at TIMESTAMPTZ,
  -- The name the sender gave as their own in this order, read by the AI; a seller applies it.
  declared_customer_name VARCHAR(255),
  -- When the seller dismissed that suggestion; a later read of the order never brings it back.
  declared_customer_name_dismissed_at TIMESTAMPTZ
);

-- The span in which one WhatsApp sender's messages still join the order the first one opened. The
-- order is read once closes_at passes. appended_at marks a later message that reached the order
-- after it was drafted, and appended_item_ids the lines it added, which the seller can split back out.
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
  applied_attachment_ids UUID[] NOT NULL DEFAULT '{}',
  appended_quantity_changes JSONB NOT NULL DEFAULT '[]',
  seller_split BOOLEAN NOT NULL DEFAULT FALSE,
  PRIMARY KEY (account_id, rfq_id),
  CONSTRAINT fk_rfq_intake_window_rfq FOREIGN KEY (account_id, rfq_id) REFERENCES rfq(account_id, id),
  CONSTRAINT ck_rfq_intake_window_span CHECK (closes_at >= opened_at),
  CONSTRAINT ck_rfq_intake_quantity_changes CHECK (jsonb_typeof(appended_quantity_changes) = 'array')
);
CREATE INDEX idx_rfq_intake_window_sender
  ON rfq_intake_window (account_id, channel_id, sender_id, opened_at DESC);
CREATE INDEX idx_rfq_intake_window_closes ON rfq_intake_window (rfq_id, closes_at);

-- The original input is persisted before it is processed: a quote must always be
-- reconstructible from its source. The files live in object storage.
-- The two process timestamps answer different questions and neither substitutes for the other:
-- processing_started_at is when the sweep claimed the row, which is what lets a claim expire after
-- a run dies mid-work; processed_at is the transition that finished it.
CREATE TABLE rfq_attachment (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id            UUID NOT NULL,
  rfq_id                UUID NOT NULL,
  type                  attachment_type NOT NULL,
  file_url              VARCHAR(512),
  extracted_text        TEXT,
  processing_status     attachment_processing_status NOT NULL DEFAULT 'PENDING',
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  processing_started_at TIMESTAMPTZ,
  processed_at          TIMESTAMPTZ,
  original_filename     TEXT
);

CREATE TABLE rfq_status_change (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id      UUID NOT NULL,
  rfq_id          UUID NOT NULL,
  previous_status rfq_status,
  new_status      rfq_status NOT NULL,
  user_id         UUID,
  changed_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- =============================================================================
-- QUOTES
-- =============================================================================

-- One RFQ has exactly one quote (uq_quote_rfq enforces it). Reopening from
-- ACCEPTED/REJECTED reactivates the same quote, never a duplicate. seller_id is nullable
-- until someone claims the RFQ from the inbox. current_status has no default: it is set
-- explicitly on each transition alongside the quote_status_change insert, never by a human
-- or the AI.
CREATE TABLE quote (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id          UUID NOT NULL,
  number              BIGINT NOT NULL,
  branch_id           UUID NOT NULL,
  client_id           UUID,
  rfq_id              UUID NOT NULL,
  seller_id           UUID,
  current_version_id  UUID,
  current_status      quote_status NOT NULL,
  expires_at          TIMESTAMPTZ,
  archived_at         TIMESTAMPTZ,
  needs_followup      BOOLEAN NOT NULL DEFAULT FALSE,
  followup_flagged_at TIMESTAMPTZ,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Closing an accepted sale: facts with who and when, never statuses.
  paid_at                   TIMESTAMPTZ,
  paid_by_user_id           UUID,
  invoice_waived_at         TIMESTAMPTZ,
  invoice_waived_by_user_id UUID,
  -- An acceptance read from a reply that waits for the seller's confirmation.
  acceptance_unconfirmed_at TIMESTAMPTZ,
  CONSTRAINT ck_quote_paid CHECK ((paid_at IS NULL) = (paid_by_user_id IS NULL)),
  CONSTRAINT ck_quote_acceptance_unconfirmed
    CHECK (acceptance_unconfirmed_at IS NULL OR current_status = 'ACCEPTED'),
  CONSTRAINT ck_quote_invoice_waived
    CHECK ((invoice_waived_at IS NULL) = (invoice_waived_by_user_id IS NULL)),
  CONSTRAINT uq_quote_rfq UNIQUE (rfq_id),
  CONSTRAINT uq_quote_account_number UNIQUE (account_id, number),
  CONSTRAINT ck_quote_number CHECK (number > 0),
  CONSTRAINT uq_invoice_quote_tenant UNIQUE (account_id, branch_id, id)
);

CREATE TABLE quote_number_counter (
  account_id  UUID PRIMARY KEY,
  last_number BIGINT NOT NULL CHECK (last_number > 0),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A snapshot of the quote. Immutable once frozen.
CREATE TABLE quote_version (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id     UUID NOT NULL,
  quote_id       UUID NOT NULL,
  author_id      UUID,
  version_number INTEGER NOT NULL,
  currency       VARCHAR(8) NOT NULL DEFAULT 'ARS',
  total          NUMERIC(14,2) NOT NULL DEFAULT 0,
  is_immutable   BOOLEAN NOT NULL DEFAULT FALSE,
  frozen_at      TIMESTAMPTZ,
  comment        VARCHAR(512),
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_quote_version UNIQUE (quote_id, version_number),
  CONSTRAINT ck_quote_version_currency CHECK (currency ~ '^[A-Z]{3}$'),
  CONSTRAINT ck_quote_version_frozen_at CHECK (
    (is_immutable = TRUE AND frozen_at IS NOT NULL)
    OR (is_immutable = FALSE AND frozen_at IS NULL)
  ),
  CONSTRAINT uq_invoice_version_tenant UNIQUE (account_id, quote_id, id)
);

CREATE TABLE quote_representation (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id         UUID NOT NULL,
  branch_id          UUID NOT NULL,
  quote_id           UUID NOT NULL,
  version_id         UUID NOT NULL,
  schema_version     SMALLINT NOT NULL DEFAULT 1,
  payload            JSONB NOT NULL,
  message            TEXT NOT NULL,
  pdf_storage_key    TEXT NOT NULL,
  pdf_content_type   VARCHAR(64) NOT NULL,
  pdf_size_bytes     BIGINT NOT NULL,
  pdf_sha256         CHAR(64) NOT NULL,
  logo_fallback_used BOOLEAN NOT NULL DEFAULT FALSE,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  selection_pricing_snapshot JSONB,
  CONSTRAINT uq_quote_representation_version UNIQUE (account_id, version_id),
  CONSTRAINT ck_quote_representation_schema CHECK (schema_version = 1),
  CONSTRAINT ck_quote_representation_payload CHECK (jsonb_typeof(payload) = 'object'),
  CONSTRAINT ck_quote_representation_selection_snapshot CHECK (
    selection_pricing_snapshot IS NULL OR jsonb_typeof(selection_pricing_snapshot) = 'object'
  ),
  CONSTRAINT ck_quote_representation_message CHECK (length(message) > 0),
  CONSTRAINT ck_quote_representation_pdf_type CHECK (pdf_content_type = 'application/pdf'),
  CONSTRAINT ck_quote_representation_pdf_size CHECK (pdf_size_bytes > 0),
  CONSTRAINT ck_quote_representation_pdf_sha256 CHECK (pdf_sha256 ~ '^[0-9a-f]{64}$')
);

-- The item does NOT carry its discount: a discount is its own entity. min_price_snapshot is
-- the discount engine's floor, snapshotted alongside the price so re-sweeping a version is
-- deterministic. Rows on a non-frozen version are edited in place; the service rejects any
-- mutation whose parent version has is_immutable = true.
CREATE TABLE quote_item (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id            UUID NOT NULL,
  version_id            UUID NOT NULL,
  product_id            UUID,
  requested_description VARCHAR(512) NOT NULL,
  quantity              NUMERIC(14,2) NOT NULL,
  unit                  VARCHAR(64),
  unit_price_snapshot   NUMERIC(14,2),
  min_price_snapshot    NUMERIC(14,2),
  subtotal              NUMERIC(14,2),
  confidence_score      NUMERIC(5,4),
  match_status          item_match_status NOT NULL DEFAULT 'MATCHED',
  quantity_rationale    VARCHAR(512),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- The sent line a draft line was copied from; null for a line added to the draft.
  source_item_id        UUID
);

-- The client never chooses among alternatives the seller did not approve.
CREATE TABLE quote_item_alternative (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id         UUID NOT NULL,
  quote_item_id      UUID NOT NULL,
  product_id         UUID,
  combo_id           UUID,
  type               quote_item_alternative_type NOT NULL,
  origin             quote_item_alternative_origin NOT NULL,
  price_snapshot     NUMERIC(14,2),
  approved_by_seller BOOLEAN NOT NULL DEFAULT FALSE,
  chosen_by_client   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- The candidate's own place in the matcher's ranking, best first; nothing else on the row
  -- records it. confidence_score is what it scored, on quote_item.confidence_score's scale.
  rank               SMALLINT NOT NULL,
  confidence_score   NUMERIC(5,4),
  recommendation_type product_alternative_type,
  min_price_snapshot NUMERIC(14,2),
  CONSTRAINT ck_qia_target CHECK (product_id IS NOT NULL OR combo_id IS NOT NULL),
  CONSTRAINT ck_qia_recommendation_type
    CHECK (recommendation_type IS NULL OR type = 'PRODUCT')
);

-- The original AI proposal is append-only and independent of the mutable commercial version.
CREATE TABLE quote_ai_generation (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id         UUID NOT NULL,
  quote_id           UUID NOT NULL,
  quote_version_id   UUID NOT NULL,
  provider           VARCHAR(64) NOT NULL,
  model              VARCHAR(255) NOT NULL,
  prompt_version     VARCHAR(64) NOT NULL,
  schema_version     VARCHAR(64) NOT NULL,
  input_tokens       INTEGER NOT NULL CHECK (input_tokens >= 0),
  output_tokens      INTEGER NOT NULL CHECK (output_tokens >= 0),
  cache_read_tokens  INTEGER NOT NULL CHECK (cache_read_tokens >= 0),
  cache_write_tokens INTEGER NOT NULL CHECK (cache_write_tokens >= 0),
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_quote_ai_generation_version UNIQUE (quote_version_id)
);

CREATE TABLE quote_ai_generation_item (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id            UUID NOT NULL,
  generation_id         UUID NOT NULL,
  position              SMALLINT NOT NULL CHECK (position >= 0),
  source_quote_item_id  UUID NOT NULL,
  product_id            UUID,
  requested_description VARCHAR(512) NOT NULL,
  quantity              NUMERIC(14,2) NOT NULL,
  unit                  VARCHAR(64),
  quantity_source       VARCHAR(16) NOT NULL
                        CHECK (quantity_source IN ('EXPLICIT', 'DERIVED', 'UNRESOLVED')),
  quantity_rationale    VARCHAR(512) NOT NULL,
  match_status          item_match_status NOT NULL,
  confidence_score      NUMERIC(5,4),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_quote_ai_generation_item_position UNIQUE (generation_id, position)
);

CREATE TABLE quote_quality_evaluation (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id             UUID NOT NULL,
  generation_id          UUID NOT NULL,
  final_quote_version_id UUID NOT NULL,
  evaluator_version      VARCHAR(64) NOT NULL,
  whole_quote_correct    BOOLEAN NOT NULL,
  same_item_count        BOOLEAN NOT NULL,
  all_items_equivalent   BOOLEAN NOT NULL,
  all_items_matched      BOOLEAN NOT NULL,
  all_items_priced       BOOLEAN NOT NULL,
  all_subtotals_valid    BOOLEAN NOT NULL,
  total_valid            BOOLEAN NOT NULL,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_quote_quality_evaluation
    UNIQUE (generation_id, final_quote_version_id, evaluator_version),
  CONSTRAINT ck_quote_quality_whole_correct CHECK (
    whole_quote_correct = (
      same_item_count AND all_items_equivalent AND all_items_matched AND all_items_priced
      AND all_subtotals_valid AND total_valid
    )
  )
);

CREATE TABLE quote_quality_difference (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id          UUID NOT NULL,
  evaluation_id       UUID NOT NULL,
  kind                VARCHAR(32) NOT NULL CHECK (kind IN (
                        'ITEM_REMOVED', 'ITEM_ADDED', 'FIELD_CHANGED', 'UNRESOLVED_MATCH',
                        'MISSING_PRICE', 'INVALID_SUBTOTAL', 'INVALID_TOTAL'
                      )),
  generation_item_id  UUID,
  final_quote_item_id UUID,
  field               VARCHAR(64),
  expected_value      TEXT,
  actual_value        TEXT,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE quote_correction_memory (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id        UUID NOT NULL,
  kind              VARCHAR(32) NOT NULL CHECK (kind IN ('INTERPRETATION', 'CATALOG')),
  source_text       TEXT NOT NULL,
  normalized_source TEXT NOT NULL,
  embedding         VECTOR(1536),
  status            VARCHAR(16) NOT NULL DEFAULT 'PENDING'
                    CHECK (status IN ('PENDING', 'READY')),
  corrected_items   JSONB,
  product_id        UUID,
  support_count     INTEGER NOT NULL DEFAULT 0 CHECK (support_count >= 0),
  use_count         INTEGER NOT NULL DEFAULT 0 CHECK (use_count >= 0),
  last_seen_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_used_at      TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_error        TEXT,
  -- An administrator's «Descartar» on the «Coti aprendió» suggestion this correction makes.
  synonym_dismissed_at TIMESTAMPTZ,
  CONSTRAINT ck_quote_correction_memory_payload CHECK (
    (kind = 'INTERPRETATION' AND corrected_items IS NOT NULL
      AND jsonb_typeof(corrected_items) = 'array' AND product_id IS NULL)
    OR
    (kind = 'CATALOG' AND corrected_items IS NULL AND product_id IS NOT NULL)
  ),
  CONSTRAINT ck_quote_correction_memory_ready CHECK (
    (status = 'PENDING' AND embedding IS NULL) OR
    (status = 'READY' AND embedding IS NOT NULL AND last_error IS NULL)
  )
);

CREATE TABLE quote_correction_memory_source (
  account_id    UUID NOT NULL,
  evaluation_id UUID NOT NULL,
  memory_id     UUID NOT NULL,
  source_key    VARCHAR(128) NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (evaluation_id, source_key)
);

CREATE TABLE quote_status_change (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id      UUID NOT NULL,
  quote_id        UUID NOT NULL,
  previous_status quote_status,
  new_status      quote_status NOT NULL,
  user_id         UUID,
  changed_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- =============================================================================
-- SENDING / CLIENT INTERACTION
-- =============================================================================

-- The link is issued per send and channel, not stored on quote. public_token is the
-- webapp's only lookup key, so it is unique.
CREATE TABLE quote_send (
  purpose quote_delivery_purpose NOT NULL DEFAULT 'QUOTE',
  message TEXT,
  client_association_hash VARCHAR(64) NOT NULL DEFAULT '',
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id      UUID NOT NULL,
  version_id      UUID NOT NULL,
  channel_id      UUID NOT NULL,
  idempotency_key UUID NOT NULL DEFAULT gen_random_uuid(),
  destination     VARCHAR(255),
  provider_reference VARCHAR(255),
  public_token    VARCHAR(255),
  format          send_format NOT NULL,
  validity_days   INTEGER NOT NULL DEFAULT 7,
  sent_at         TIMESTAMPTZ,
  expires_at      TIMESTAMPTZ,
  tracking_status send_tracking_status NOT NULL DEFAULT 'PENDING',
  -- When the customer first saw it: WhatsApp reported it read, or the portal rendered it.
  viewed_at       TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_quote_send_public_token UNIQUE (public_token),
  CONSTRAINT ck_quote_send_validity_days CHECK (validity_days BETWEEN 1 AND 365),
  CONSTRAINT uq_quote_send_idempotency_channel
    UNIQUE (account_id, idempotency_key, channel_id, destination)
);

CREATE UNIQUE INDEX uq_quote_send_channel_provider_reference
  ON quote_send (channel_id, provider_reference)
  WHERE provider_reference IS NOT NULL;

-- Rejection is an explicit client or seller action, never inferred by the AI.
CREATE TABLE client_action (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id    UUID NOT NULL,
  version_id    UUID NOT NULL,
  quote_send_id UUID,
  quote_item_id UUID,
  type          client_action_type NOT NULL,
  comment       VARCHAR(512),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Set when the seller undoes the action; a revoked action no longer stands for the send.
  revoked_at    TIMESTAMPTZ,
  -- The conversation batch an acceptance was read from; null for the customer's own click.
  message_batch_id UUID
);

-- =============================================================================
-- CONVERSATIONAL ENGINE
-- =============================================================================

-- The window and the queue. closes_at is recomputed on each new message as
-- min(now + reset, opened_at + cap); a job closes the expired ones. The partial unique
-- indexes guarantee one open window and one processing batch per quote; CLOSED ones wait
-- FIFO by closed_at. A failed attempt returns the batch to CLOSED until attempts reaches the
-- limit, then FAILED; processing_started_at fences a claim and dates it for reclaiming.
CREATE TABLE message_batch (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id            UUID NOT NULL,
  quote_id              UUID NOT NULL,
  status                message_batch_status NOT NULL DEFAULT 'OPEN',
  opened_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  closes_at             TIMESTAMPTZ NOT NULL,
  closed_at             TIMESTAMPTZ,
  processed_at          TIMESTAMPTZ,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  attempts              INTEGER NOT NULL DEFAULT 0,
  last_error            TEXT,
  processing_started_at TIMESTAMPTZ,
  -- Why a FAILED batch failed: only one that ran out of attempts can be retried.
  failure_reason        message_batch_failure_reason,
  CONSTRAINT ck_message_batch_attempts CHECK (attempts >= 0),
  CONSTRAINT ck_message_batch_failure_reason CHECK ((status = 'FAILED') = (failure_reason IS NOT NULL))
);

-- One message in a quote's conversation. author_type separates the trigger (CLIENT) from
-- context (SELLER, SYSTEM). client_action_id ties the message to the webapp action that
-- produced it, so a REQUEST_CHANGE with a comment is not represented twice. batch_id is
-- assigned when the window closes; nothing else on the row is touched.
CREATE TABLE quote_message (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id       UUID NOT NULL,
  quote_id         UUID NOT NULL,
  channel_id       UUID,
  batch_id         UUID,
  client_action_id UUID,
  author_type      message_author_type NOT NULL,
  author_user_id   UUID,
  body             TEXT NOT NULL,
  received_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Other live quotes the same sender could have meant when the message was routed.
  other_live_quotes INTEGER NOT NULL DEFAULT 0,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT ck_quote_message_other_live_quotes CHECK (other_live_quotes >= 0),
  CONSTRAINT uq_quote_message_account_id UNIQUE (account_id, id)
);

-- =============================================================================
-- DISCOUNT ENGINE
-- =============================================================================

-- The reusable rule. Hangs off a mandatory account and a nullable branch (null = the whole
-- account). Distinct from its application, which is quote_discount.
CREATE TABLE promotion (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id     UUID NOT NULL,
  branch_id      UUID,
  condition_type promotion_condition_type NOT NULL,
  action_type    promotion_action_type NOT NULL,
  action_value   NUMERIC(14,2) NOT NULL,
  valid_from     TIMESTAMPTZ,
  valid_to       TIMESTAMPTZ,
  is_active      BOOLEAN NOT NULL DEFAULT TRUE,
  is_exclusive   BOOLEAN NOT NULL DEFAULT FALSE,
  priority       INTEGER NOT NULL DEFAULT 0,
  description    VARCHAR(512),
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  name           VARCHAR(128) NOT NULL,
  -- The net an ON_TOTAL promotion needs before it applies; null = no threshold.
  min_total      NUMERIC(14,2),
  CONSTRAINT ck_promotion_min_total CHECK (
    min_total IS NULL OR (condition_type = 'ON_TOTAL'::promotion_condition_type AND min_total > 0)
  )
);

CREATE TABLE promotion_condition_item (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id   UUID NOT NULL,
  promotion_id UUID NOT NULL,
  product_id   UUID,
  min_quantity NUMERIC(14,2),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  family_id    UUID,
  subgroup_id  UUID,
  CONSTRAINT ck_pci_target CHECK (
    product_id IS NOT NULL OR family_id IS NOT NULL OR subgroup_id IS NOT NULL
  ),
  -- Three of the four key columns are null on any given row, so nulls have to compare as equal
  -- or the index bounds nothing. It is also the ON CONFLICT target the seed names.
  CONSTRAINT uq_promotion_condition_item_target
    UNIQUE NULLS NOT DISTINCT (promotion_id, product_id, family_id, subgroup_id)
);

CREATE TABLE promotion_tier (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id    UUID NOT NULL,
  promotion_id  UUID NOT NULL,
  from_quantity NUMERIC(14,2) NOT NULL,
  to_quantity   NUMERIC(14,2),
  value         NUMERIC(14,2) NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_promotion_tier_from_quantity UNIQUE (promotion_id, from_quantity)
);

-- One application of a discount to a version. The amount is computed by the deterministic
-- engine, NEVER by the AI. suppressed_by_seller stops the sweep re-applying it: suppressing
-- an AUTOMATIC is reversible, deleting a MANUAL_SELLER is not. A MANUAL_SELLER row also
-- carries the rule it was typed with — action_type (FIXED_AMOUNT | PERCENTAGE) and the raw
-- action_value — while amount always holds the computed money.
CREATE TABLE quote_discount (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id           UUID NOT NULL,
  quote_version_id     UUID NOT NULL,
  promotion_id         UUID,
  condition_type       promotion_condition_type NOT NULL,
  scope                discount_scope NOT NULL,
  origin               discount_origin NOT NULL,
  amount               NUMERIC(14,2) NOT NULL,
  action_type          promotion_action_type NOT NULL DEFAULT 'FIXED_AMOUNT',
  action_value         NUMERIC(14,2),
  description          VARCHAR(512),
  suppressed_by_seller BOOLEAN NOT NULL DEFAULT FALSE,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT ck_quote_discount_manual_action CHECK (
    origin <> 'MANUAL_SELLER'::discount_origin
    OR (action_value > 0)
  ),
  CONSTRAINT ck_quote_discount_percentage_bounds CHECK (
    action_type <> 'PERCENTAGE'::promotion_action_type
    OR (action_value > 0 AND action_value <= 100)
  )
);

CREATE TABLE quote_discount_item (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id        UUID NOT NULL,
  quote_discount_id UUID NOT NULL,
  quote_item_id     UUID NOT NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_quote_discount_item UNIQUE (quote_discount_id, quote_item_id)
);

-- =============================================================================
-- HANDLER LOG (LEVEL 1) + NOTIFICATIONS
-- =============================================================================

-- A two-phase record: the row is inserted when the handler proposes (user_id and
-- seller_decision nullable) and completed when the seller decides. Inserting only on the
-- decision would lose the proposals nobody ever touches, which is exactly what the pilot
-- metric needs to count.
CREATE TABLE handler_decision (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id        UUID NOT NULL,
  quote_version_id  UUID NOT NULL,
  message_batch_id  UUID,
  user_id           UUID,
  client_input      TEXT,
  ai_interpretation VARCHAR(512),
  ai_proposal       TEXT,
  seller_decision   handler_seller_decision,
  state_at_decision quote_status,
  decided_at        TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- The draft's lines and seller-controlled discounts around the AI's change; what tells the
  -- seller's own edits apart when the decision is settled.
  draft_before      JSONB,
  draft_after       JSONB
);

CREATE TABLE notification (
  id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL,
  user_id    UUID,
  client_id  UUID,
  quote_id   UUID,
  event      VARCHAR(128) NOT NULL,
  medium     VARCHAR(64) NOT NULL,
  status     notification_status NOT NULL DEFAULT 'PENDING',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at    TIMESTAMPTZ
);

-- =============================================================================
-- SCHEDULED JOBS
-- =============================================================================

-- What each scheduled run swept and changed. No account_id: a job runs as the owner across every
-- account, so one run is one row for all of them, and a per-account column would be a list.
CREATE TABLE job_run (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  job_name    VARCHAR(64) NOT NULL,
  status      job_run_status NOT NULL DEFAULT 'RUNNING',
  scanned     INTEGER NOT NULL DEFAULT 0,
  changed     INTEGER NOT NULL DEFAULT 0,
  error       TEXT,
  started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- =============================================================================
-- AI USAGE
-- =============================================================================

-- One row per provider call, failed ones included: every attempt was charged. The counts are
-- summed over the call's attempts, and the two cache figures are not part of input_tokens.
-- rfq_id is null for spend that served no order, or ran before the order existed.
CREATE TABLE ai_usage (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id         UUID NOT NULL,
  branch_id          UUID,
  rfq_id             UUID,
  operation          ai_operation NOT NULL,
  provider           VARCHAR(64) NOT NULL,
  model              VARCHAR(255) NOT NULL,
  succeeded          BOOLEAN NOT NULL,
  attempts           SMALLINT NOT NULL CHECK (attempts >= 0),
  elapsed_ms         INTEGER NOT NULL CHECK (elapsed_ms >= 0),
  input_tokens       INTEGER NOT NULL CHECK (input_tokens >= 0),
  output_tokens      INTEGER NOT NULL CHECK (output_tokens >= 0),
  cache_read_tokens  INTEGER NOT NULL CHECK (cache_read_tokens >= 0),
  cache_write_tokens INTEGER NOT NULL CHECK (cache_write_tokens >= 0),
  audio_seconds      NUMERIC(10,2) NOT NULL CHECK (audio_seconds >= 0),
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- =============================================================================
-- FOREIGN KEYS
-- (at the end, to resolve the circular quote <-> quote_version dependency)
-- =============================================================================

ALTER TABLE branch ADD CONSTRAINT fk_branch_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE account_onboarding ADD CONSTRAINT fk_account_onboarding_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE onboarding_step_progress ADD CONSTRAINT fk_onboarding_step_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE onboarding_step_progress ADD CONSTRAINT fk_onboarding_step_onboarding FOREIGN KEY (onboarding_id) REFERENCES account_onboarding(id);
ALTER TABLE app_user ADD CONSTRAINT fk_app_user_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE user_branch ADD CONSTRAINT fk_user_branch_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE user_branch ADD CONSTRAINT fk_user_branch_user FOREIGN KEY (user_id) REFERENCES app_user(id);
ALTER TABLE user_branch ADD CONSTRAINT fk_user_branch_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE refresh_token ADD CONSTRAINT fk_refresh_token_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE refresh_token ADD CONSTRAINT fk_refresh_token_user FOREIGN KEY (user_id) REFERENCES app_user(id);
ALTER TABLE auth_token ADD CONSTRAINT fk_auth_token_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE auth_token ADD CONSTRAINT fk_auth_token_user FOREIGN KEY (user_id) REFERENCES app_user(id);

ALTER TABLE product_subgroup ADD CONSTRAINT product_subgroup_family_id_fkey FOREIGN KEY (family_id) REFERENCES product_family(id) ON DELETE RESTRICT;
ALTER TABLE product ADD CONSTRAINT fk_product_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE product ADD CONSTRAINT product_family_id_fkey FOREIGN KEY (family_id) REFERENCES product_family(id) ON DELETE RESTRICT;
ALTER TABLE product ADD CONSTRAINT fk_product_subgroup_family FOREIGN KEY (subgroup_id, family_id) REFERENCES product_subgroup(id, family_id) ON DELETE RESTRICT;
ALTER TABLE branch_product ADD CONSTRAINT fk_branch_product_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE branch_product ADD CONSTRAINT fk_branch_product_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE branch_product ADD CONSTRAINT fk_branch_product_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE product_synonym ADD CONSTRAINT fk_product_synonym_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE product_synonym ADD CONSTRAINT fk_product_synonym_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE product_price ADD CONSTRAINT fk_product_price_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE product_price ADD CONSTRAINT fk_product_price_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE product_price ADD CONSTRAINT fk_product_price_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE product_price ADD CONSTRAINT fk_product_price_user FOREIGN KEY (user_id) REFERENCES app_user(id);
ALTER TABLE product_alternative ADD CONSTRAINT fk_product_alt_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE product_alternative ADD CONSTRAINT fk_product_alt_base FOREIGN KEY (base_product_id) REFERENCES product(id);
ALTER TABLE product_alternative ADD CONSTRAINT fk_product_alt_alt FOREIGN KEY (alternative_product_id) REFERENCES product(id);
ALTER TABLE combo ADD CONSTRAINT fk_combo_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE combo_item ADD CONSTRAINT fk_combo_item_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE combo_item ADD CONSTRAINT fk_combo_item_combo FOREIGN KEY (combo_id) REFERENCES combo(id);
ALTER TABLE combo_item ADD CONSTRAINT fk_combo_item_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE branch_combo ADD CONSTRAINT fk_branch_combo_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE branch_combo ADD CONSTRAINT fk_branch_combo_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE branch_combo ADD CONSTRAINT fk_branch_combo_combo FOREIGN KEY (combo_id) REFERENCES combo(id);

ALTER TABLE client ADD CONSTRAINT fk_client_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE tag ADD CONSTRAINT fk_tag_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE client_tag ADD CONSTRAINT fk_client_tag_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE client_tag ADD CONSTRAINT fk_client_tag_client FOREIGN KEY (account_id, client_id) REFERENCES client(account_id, id);
ALTER TABLE client_tag ADD CONSTRAINT fk_client_tag_tag FOREIGN KEY (account_id, tag_id) REFERENCES tag(account_id, id);

ALTER TABLE channel ADD CONSTRAINT fk_channel_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE channel ADD CONSTRAINT fk_channel_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE inbound_channel_message ADD CONSTRAINT fk_inbound_channel_message_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE inbound_channel_message ADD CONSTRAINT fk_inbound_channel_message_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE inbound_channel_message ADD CONSTRAINT fk_inbound_channel_message_channel FOREIGN KEY (channel_id) REFERENCES channel(id);
ALTER TABLE inbound_channel_message ADD CONSTRAINT fk_inbound_channel_message_quote_message FOREIGN KEY (account_id, quote_message_id) REFERENCES quote_message(account_id, id);
ALTER TABLE inbound_channel_message ADD CONSTRAINT uq_inbound_channel_message_account UNIQUE (account_id, id);
ALTER TABLE rfq ADD CONSTRAINT fk_rfq_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE rfq ADD CONSTRAINT fk_rfq_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE rfq ADD CONSTRAINT fk_rfq_client FOREIGN KEY (account_id, client_id) REFERENCES client(account_id, id);
ALTER TABLE rfq ADD CONSTRAINT fk_rfq_channel FOREIGN KEY (channel_id) REFERENCES channel(id);
ALTER TABLE rfq_attachment ADD CONSTRAINT fk_rfq_attachment_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE rfq_attachment ADD CONSTRAINT fk_rfq_attachment_rfq FOREIGN KEY (rfq_id) REFERENCES rfq(id);
ALTER TABLE rfq_status_change ADD CONSTRAINT fk_rfq_status_change_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE rfq_status_change ADD CONSTRAINT fk_rfq_status_change_rfq FOREIGN KEY (rfq_id) REFERENCES rfq(id);
ALTER TABLE rfq_status_change ADD CONSTRAINT fk_rfq_status_change_user FOREIGN KEY (user_id) REFERENCES app_user(id);

ALTER TABLE quote ADD CONSTRAINT fk_quote_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_client FOREIGN KEY (account_id, client_id) REFERENCES client(account_id, id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_rfq FOREIGN KEY (rfq_id) REFERENCES rfq(id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_seller FOREIGN KEY (seller_id) REFERENCES app_user(id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_paid_by FOREIGN KEY (account_id, paid_by_user_id) REFERENCES app_user(account_id, id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_invoice_waived_by FOREIGN KEY (account_id, invoice_waived_by_user_id) REFERENCES app_user(account_id, id);
ALTER TABLE quote ADD CONSTRAINT fk_quote_current_version FOREIGN KEY (current_version_id) REFERENCES quote_version(id);
ALTER TABLE quote_number_counter ADD CONSTRAINT fk_quote_number_counter_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_version ADD CONSTRAINT fk_quote_version_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_version ADD CONSTRAINT fk_quote_version_quote FOREIGN KEY (quote_id) REFERENCES quote(id);
ALTER TABLE quote_version ADD CONSTRAINT fk_quote_version_author FOREIGN KEY (author_id) REFERENCES app_user(id);
ALTER TABLE quote_representation ADD CONSTRAINT fk_quote_representation_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_representation ADD CONSTRAINT fk_quote_representation_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE quote ADD CONSTRAINT uq_quote_tenant_branch_id UNIQUE (account_id, branch_id, id);
ALTER TABLE quote_version ADD CONSTRAINT uq_quote_version_tenant_quote_id UNIQUE (account_id, quote_id, id);
ALTER TABLE quote_representation ADD CONSTRAINT fk_quote_representation_quote FOREIGN KEY (account_id, branch_id, quote_id) REFERENCES quote(account_id, branch_id, id);
ALTER TABLE quote_representation ADD CONSTRAINT fk_quote_representation_version FOREIGN KEY (account_id, quote_id, version_id) REFERENCES quote_version(account_id, quote_id, id);
ALTER TABLE quote_item ADD CONSTRAINT fk_quote_item_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_item ADD CONSTRAINT fk_quote_item_version FOREIGN KEY (version_id) REFERENCES quote_version(id);
ALTER TABLE quote_item ADD CONSTRAINT fk_quote_item_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE quote_item ADD CONSTRAINT fk_quote_item_source FOREIGN KEY (source_item_id) REFERENCES quote_item(id) ON DELETE SET NULL;
ALTER TABLE quote_item_alternative ADD CONSTRAINT fk_qia_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_item_alternative ADD CONSTRAINT fk_qia_item FOREIGN KEY (quote_item_id) REFERENCES quote_item(id);
ALTER TABLE quote_item_alternative ADD CONSTRAINT fk_qia_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE quote_item_alternative ADD CONSTRAINT fk_qia_combo FOREIGN KEY (combo_id) REFERENCES combo(id);
ALTER TABLE quote_ai_generation ADD CONSTRAINT fk_quote_ai_generation_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_ai_generation ADD CONSTRAINT fk_quote_ai_generation_quote FOREIGN KEY (quote_id) REFERENCES quote(id);
ALTER TABLE quote_ai_generation ADD CONSTRAINT fk_quote_ai_generation_version FOREIGN KEY (quote_version_id) REFERENCES quote_version(id);
ALTER TABLE quote_ai_generation_item ADD CONSTRAINT fk_quote_ai_generation_item_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_ai_generation_item ADD CONSTRAINT fk_quote_ai_generation_item_generation FOREIGN KEY (generation_id) REFERENCES quote_ai_generation(id);
ALTER TABLE quote_ai_generation_item ADD CONSTRAINT fk_quote_ai_generation_item_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE quote_quality_evaluation ADD CONSTRAINT fk_quote_quality_evaluation_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_quality_evaluation ADD CONSTRAINT fk_quote_quality_evaluation_generation FOREIGN KEY (generation_id) REFERENCES quote_ai_generation(id);
ALTER TABLE quote_quality_evaluation ADD CONSTRAINT fk_quote_quality_evaluation_version FOREIGN KEY (final_quote_version_id) REFERENCES quote_version(id);
ALTER TABLE quote_quality_difference ADD CONSTRAINT fk_quote_quality_difference_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_quality_difference ADD CONSTRAINT fk_quote_quality_difference_evaluation FOREIGN KEY (evaluation_id) REFERENCES quote_quality_evaluation(id);
ALTER TABLE quote_quality_difference ADD CONSTRAINT fk_quote_quality_difference_generation_item FOREIGN KEY (generation_item_id) REFERENCES quote_ai_generation_item(id) ON DELETE SET NULL;
ALTER TABLE quote_quality_difference ADD CONSTRAINT fk_quote_quality_difference_final_item FOREIGN KEY (final_quote_item_id) REFERENCES quote_item(id) ON DELETE SET NULL;
ALTER TABLE quote_correction_memory ADD CONSTRAINT fk_quote_correction_memory_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_correction_memory ADD CONSTRAINT fk_quote_correction_memory_product FOREIGN KEY (product_id) REFERENCES product(id) ON DELETE CASCADE;
ALTER TABLE quote_correction_memory_source ADD CONSTRAINT fk_quote_correction_memory_source_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_correction_memory_source ADD CONSTRAINT fk_quote_correction_memory_source_evaluation FOREIGN KEY (evaluation_id) REFERENCES quote_quality_evaluation(id) ON DELETE CASCADE;
ALTER TABLE quote_correction_memory_source ADD CONSTRAINT fk_quote_correction_memory_source_memory FOREIGN KEY (memory_id) REFERENCES quote_correction_memory(id) ON DELETE CASCADE;
ALTER TABLE quote_status_change ADD CONSTRAINT fk_quote_status_change_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_status_change ADD CONSTRAINT fk_quote_status_change_quote FOREIGN KEY (quote_id) REFERENCES quote(id);
ALTER TABLE quote_status_change ADD CONSTRAINT fk_quote_status_change_user FOREIGN KEY (user_id) REFERENCES app_user(id);

ALTER TABLE quote_send ADD CONSTRAINT fk_quote_send_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_send ADD CONSTRAINT fk_quote_send_version FOREIGN KEY (version_id) REFERENCES quote_version(id);
ALTER TABLE quote_send ADD CONSTRAINT fk_quote_send_channel FOREIGN KEY (channel_id) REFERENCES channel(id);
ALTER TABLE client_action ADD CONSTRAINT fk_client_action_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE client_action ADD CONSTRAINT fk_client_action_version FOREIGN KEY (version_id) REFERENCES quote_version(id);
ALTER TABLE client_action ADD CONSTRAINT fk_client_action_send FOREIGN KEY (quote_send_id) REFERENCES quote_send(id);
ALTER TABLE client_action ADD CONSTRAINT fk_client_action_item FOREIGN KEY (quote_item_id) REFERENCES quote_item(id);
ALTER TABLE client_action ADD CONSTRAINT fk_client_action_batch FOREIGN KEY (message_batch_id) REFERENCES message_batch(id);

ALTER TABLE message_batch ADD CONSTRAINT fk_message_batch_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE message_batch ADD CONSTRAINT fk_message_batch_quote FOREIGN KEY (quote_id) REFERENCES quote(id);
ALTER TABLE quote_message ADD CONSTRAINT fk_quote_message_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_message ADD CONSTRAINT fk_quote_message_quote FOREIGN KEY (quote_id) REFERENCES quote(id);
ALTER TABLE quote_message ADD CONSTRAINT fk_quote_message_channel FOREIGN KEY (channel_id) REFERENCES channel(id);
ALTER TABLE quote_message ADD CONSTRAINT fk_quote_message_batch FOREIGN KEY (batch_id) REFERENCES message_batch(id);
ALTER TABLE quote_message ADD CONSTRAINT fk_quote_message_action FOREIGN KEY (client_action_id) REFERENCES client_action(id);
ALTER TABLE quote_message ADD CONSTRAINT fk_quote_message_user FOREIGN KEY (author_user_id) REFERENCES app_user(id);

ALTER TABLE promotion ADD CONSTRAINT fk_promotion_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE promotion ADD CONSTRAINT fk_promotion_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
ALTER TABLE promotion_condition_item ADD CONSTRAINT fk_pci_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE promotion_condition_item ADD CONSTRAINT fk_pci_promotion FOREIGN KEY (promotion_id) REFERENCES promotion(id);
ALTER TABLE promotion_condition_item ADD CONSTRAINT fk_pci_product FOREIGN KEY (product_id) REFERENCES product(id);
ALTER TABLE promotion_condition_item ADD CONSTRAINT promotion_condition_item_family_id_fkey FOREIGN KEY (family_id) REFERENCES product_family(id) ON DELETE RESTRICT;
ALTER TABLE promotion_condition_item ADD CONSTRAINT promotion_condition_item_subgroup_id_fkey FOREIGN KEY (subgroup_id) REFERENCES product_subgroup(id) ON DELETE RESTRICT;
ALTER TABLE promotion_tier ADD CONSTRAINT fk_promotion_tier_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE promotion_tier ADD CONSTRAINT fk_promotion_tier_promotion FOREIGN KEY (promotion_id) REFERENCES promotion(id);
ALTER TABLE quote_discount ADD CONSTRAINT fk_quote_discount_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_discount ADD CONSTRAINT fk_quote_discount_version FOREIGN KEY (quote_version_id) REFERENCES quote_version(id);
ALTER TABLE quote_discount ADD CONSTRAINT fk_quote_discount_promotion FOREIGN KEY (promotion_id) REFERENCES promotion(id);
ALTER TABLE quote_discount_item ADD CONSTRAINT fk_qdi_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE quote_discount_item ADD CONSTRAINT fk_qdi_discount FOREIGN KEY (quote_discount_id) REFERENCES quote_discount(id);
ALTER TABLE quote_discount_item ADD CONSTRAINT fk_qdi_item FOREIGN KEY (quote_item_id) REFERENCES quote_item(id);

ALTER TABLE handler_decision ADD CONSTRAINT fk_handler_decision_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE handler_decision ADD CONSTRAINT fk_handler_decision_version FOREIGN KEY (quote_version_id) REFERENCES quote_version(id);
ALTER TABLE handler_decision ADD CONSTRAINT fk_handler_decision_batch FOREIGN KEY (message_batch_id) REFERENCES message_batch(id);
ALTER TABLE handler_decision ADD CONSTRAINT fk_handler_decision_user FOREIGN KEY (user_id) REFERENCES app_user(id);
ALTER TABLE notification ADD CONSTRAINT fk_notification_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE notification ADD CONSTRAINT fk_notification_user FOREIGN KEY (user_id) REFERENCES app_user(id);
ALTER TABLE notification ADD CONSTRAINT fk_notification_client FOREIGN KEY (account_id, client_id) REFERENCES client(account_id, id);
ALTER TABLE notification ADD CONSTRAINT fk_notification_quote FOREIGN KEY (quote_id) REFERENCES quote(id);

ALTER TABLE ai_usage ADD CONSTRAINT fk_ai_usage_account FOREIGN KEY (account_id) REFERENCES account(id);
ALTER TABLE ai_usage ADD CONSTRAINT fk_ai_usage_branch FOREIGN KEY (branch_id) REFERENCES branch(id);
-- The spend happened whatever becomes of the order it served.
ALTER TABLE ai_usage ADD CONSTRAINT fk_ai_usage_rfq FOREIGN KEY (rfq_id) REFERENCES rfq(id) ON DELETE SET NULL;

-- =============================================================================
-- INDEXES
-- =============================================================================

-- The vector index is created AFTER the catalog loads and is embedded: built on an empty table
-- it is degenerate. Commented out on purpose — `pnpm db:vector-index` creates it, sizing lists
-- to the number of embedded rows.
-- CREATE INDEX idx_product_embedding ON product USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100);

CREATE INDEX idx_branch_account ON branch(account_id);
CREATE INDEX idx_onboarding_step_account ON onboarding_step_progress(account_id);
CREATE INDEX idx_app_user_account ON app_user(account_id);
-- Login resolves a user by email alone, so an address identifies exactly one of them across
-- every account. Functional, so case-insensitivity does not depend on the service lowercasing
-- on write the way uq_app_user_email does.
CREATE UNIQUE INDEX uq_app_user_email_global ON app_user (lower(email));
CREATE INDEX idx_refresh_token_user ON refresh_token(user_id);
CREATE INDEX idx_refresh_token_family ON refresh_token(family_id);
-- Asking for a new link invalidates the outstanding ones, which is the only hot read.
CREATE INDEX idx_auth_token_user_type ON auth_token(user_id, type) WHERE consumed_at IS NULL;
-- The users screen reads each user's newest invite, id breaking a created_at tie.
CREATE INDEX idx_auth_token_latest_invite ON auth_token (account_id, user_id, created_at DESC, id DESC)
  WHERE type = 'INVITE';

CREATE INDEX idx_product_account ON product(account_id);
-- A code identifies one row per account, so "update the price by code" has a single target.
-- Partial because code is nullable.
CREATE UNIQUE INDEX uq_product_account_code ON product (account_id, code) WHERE code IS NOT NULL;
CREATE INDEX idx_branch_product_branch ON branch_product(branch_id) WHERE is_active = TRUE;
-- The lexical half of the hybrid search: one document per product, one per synonym term.
CREATE INDEX idx_product_search_document ON product USING GIN (search_document);
CREATE INDEX idx_product_synonym_search_document ON product_synonym USING GIN (search_document);
CREATE INDEX idx_product_synonym_product ON product_synonym(product_id);
-- One term per product, case-insensitively: "Portland" and "portland" are the same term to
-- a matcher. It is also the ON CONFLICT target the insert names.
CREATE UNIQUE INDEX uq_product_synonym_term
  ON product_synonym (account_id, product_id, lower(term));
-- One tag name per account, case-insensitively, and the ON CONFLICT target the seed names.
CREATE UNIQUE INDEX uq_tag_account_name ON tag (account_id, lower(name));
CREATE INDEX idx_product_price_product ON product_price(product_id, branch_id);
CREATE INDEX idx_branch_combo_branch ON branch_combo(branch_id) WHERE is_active = TRUE;

CREATE INDEX idx_client_account ON client(account_id);
CREATE UNIQUE INDEX uq_client_account_tax_id ON client(account_id, tax_id) WHERE tax_id IS NOT NULL;
CREATE INDEX idx_inbound_channel_message_rfq ON inbound_channel_message(rfq_id);
CREATE UNIQUE INDEX uq_inbound_channel_message_quote_message ON inbound_channel_message(quote_message_id) WHERE quote_message_id IS NOT NULL;
CREATE INDEX idx_inbound_channel_message_open_non_order ON inbound_channel_message(account_id, branch_id, provider_received_at DESC) WHERE kind IS NOT NULL AND dismissed_at IS NULL;
CREATE INDEX idx_rfq_branch_status ON rfq(branch_id, status);
CREATE INDEX idx_rfq_account_branch_received ON rfq(account_id, branch_id, received_at);
CREATE INDEX idx_rfq_account_open_created ON rfq(account_id, created_at DESC) WHERE archived_at IS NULL;
CREATE INDEX idx_rfq_attachment_pending ON rfq_attachment(processing_status) WHERE processing_status IN ('PENDING', 'PROCESSING');
CREATE INDEX idx_rfq_attachment_account_rfq ON rfq_attachment(account_id, rfq_id);

CREATE INDEX idx_quote_branch_status ON quote(branch_id, current_status);
CREATE INDEX idx_quote_account_created ON quote(account_id, created_at);
CREATE INDEX idx_quote_expires ON quote(expires_at) WHERE expires_at IS NOT NULL AND archived_at IS NULL;
CREATE INDEX idx_quote_needs_followup ON quote(needs_followup) WHERE needs_followup = TRUE;
CREATE INDEX idx_quote_acceptance_unconfirmed ON quote(branch_id) WHERE acceptance_unconfirmed_at IS NOT NULL;
CREATE INDEX idx_quote_version_quote ON quote_version(quote_id);
CREATE INDEX idx_quote_representation_quote ON quote_representation(account_id, branch_id, quote_id);
CREATE INDEX idx_quote_item_version ON quote_item(version_id);
CREATE INDEX idx_quote_item_alternative_account_item ON quote_item_alternative(account_id, quote_item_id);
-- One economy and one premium option per line; equivalents are open-ended.
CREATE UNIQUE INDEX uq_quote_item_alternative_recommendation
  ON quote_item_alternative (quote_item_id, recommendation_type)
  WHERE recommendation_type IN ('ECONOMY', 'PREMIUM');
CREATE INDEX idx_quote_ai_generation_account_quote ON quote_ai_generation(account_id, quote_id);
CREATE INDEX idx_quote_ai_generation_account_quote_created ON quote_ai_generation(account_id, quote_id, created_at DESC);
CREATE INDEX idx_quote_client_tag_activity ON quote (account_id, client_id)
  WHERE current_status IN ('ACCEPTED', 'REJECTED') OR archived_at IS NOT NULL;
CREATE INDEX idx_quote_status_change_client_tag_activity
  ON quote_status_change (account_id, quote_id, new_status, changed_at DESC)
  WHERE new_status IN ('ACCEPTED', 'REJECTED');

CREATE INDEX idx_quote_status_change_report ON quote_status_change(account_id, new_status, changed_at, quote_id) WHERE new_status IN ('SENT', 'ACCEPTED');
CREATE INDEX idx_quote_status_change_quote_report ON quote_status_change(account_id, quote_id, new_status, changed_at) WHERE new_status IN ('SENT', 'ACCEPTED');
CREATE INDEX idx_rfq_status_change_rfq ON rfq_status_change(account_id, rfq_id, new_status, changed_at DESC);
CREATE INDEX idx_quote_status_change_quote ON quote_status_change(account_id, quote_id, new_status, changed_at DESC);
CREATE INDEX idx_quote_send_report ON quote_send(account_id, version_id, sent_at DESC) WHERE tracking_status IN ('SENT', 'DELIVERED', 'VIEWED');
CREATE INDEX idx_client_action_report ON client_action(account_id, version_id, created_at DESC) WHERE type = 'ACCEPT';
CREATE INDEX idx_quote_ai_generation_item_account_generation ON quote_ai_generation_item(account_id, generation_id);
CREATE INDEX idx_quote_quality_evaluation_account_generation ON quote_quality_evaluation(account_id, generation_id);
CREATE INDEX idx_quote_quality_difference_account_evaluation ON quote_quality_difference(account_id, evaluation_id);
CREATE UNIQUE INDEX uq_quote_correction_catalog_pattern ON quote_correction_memory(account_id, normalized_source, product_id) WHERE kind = 'CATALOG';
CREATE UNIQUE INDEX uq_quote_correction_interpretation_pattern ON quote_correction_memory(account_id, normalized_source) WHERE kind = 'INTERPRETATION';
CREATE INDEX idx_quote_correction_memory_account_kind ON quote_correction_memory(account_id, kind);
CREATE INDEX idx_quote_correction_memory_pending ON quote_correction_memory(created_at, id) WHERE status = 'PENDING';
CREATE INDEX idx_quote_correction_memory_source_account ON quote_correction_memory_source(account_id, memory_id);
CREATE INDEX idx_product_family_id ON product(family_id);
CREATE INDEX idx_product_subgroup_id ON product(subgroup_id);
CREATE INDEX idx_product_subgroup_family_id ON product_subgroup(family_id);
CREATE INDEX idx_quote_discount_version ON quote_discount(quote_version_id);
CREATE INDEX idx_promotion_account ON promotion(account_id) WHERE is_active = TRUE;
CREATE INDEX idx_quote_message_quote ON quote_message(quote_id, received_at);
CREATE UNIQUE INDEX uq_quote_message_client_action ON quote_message(client_action_id) WHERE client_action_id IS NOT NULL;
CREATE INDEX idx_quote_send_channel_destination ON quote_send(channel_id, destination);
-- The order list reads every send of each order's current version, whatever its status.
CREATE INDEX idx_quote_send_version ON quote_send(account_id, version_id);
CREATE INDEX idx_message_batch_due ON message_batch(closes_at) WHERE status = 'OPEN';
CREATE INDEX idx_message_batch_queue ON message_batch(quote_id, closed_at) WHERE status = 'CLOSED';
CREATE INDEX idx_message_batch_processing_started ON message_batch(processing_started_at) WHERE status = 'PROCESSING';
CREATE INDEX idx_handler_decision_version ON handler_decision(quote_version_id, created_at);
CREATE INDEX idx_handler_decision_account_created ON handler_decision(account_id, created_at);

-- Business invariants expressed in the database, not left to the good will of the code.
-- uq_channel_branch_type_identifier does not compare NULLs, so without this index a branch
-- could hold N identifier-less channels of one type — N manual-entry channels, say, with
-- the rfq pointing at any of them.
CREATE UNIQUE INDEX uq_channel_branch_type_no_identifier
  ON channel (branch_id, type) WHERE identifier IS NULL;
-- External ingress arrives before an account is known, so its provider destination must resolve
-- to exactly one active channel across the deployment. This leaves the per-branch cardinality
-- unchanged: a branch can still hold many WhatsApp or email channels with distinct destinations.
CREATE UNIQUE INDEX uq_channel_active_whatsapp_phone_number_id
  ON channel ((config ->> 'phone_number_id'))
  WHERE type = 'WHATSAPP' AND is_active = TRUE
    AND (config ->> 'phone_number_id') IS NOT NULL;
CREATE UNIQUE INDEX uq_channel_active_email_identifier_global
  ON channel (lower(identifier))
  WHERE type = 'EMAIL' AND is_active = TRUE AND identifier IS NOT NULL;
CREATE UNIQUE INDEX uq_quote_version_draft ON quote_version(quote_id) WHERE is_immutable = FALSE;
-- One open price period per branch and product. The service also takes a FOR UPDATE on the
-- parent product row, which is what lets two concurrent repricings both succeed; this index
-- is the backstop that makes a missing lock loud instead of silently duplicating a period.
CREATE UNIQUE INDEX uq_product_price_open_period
  ON product_price (branch_id, product_id) WHERE valid_to IS NULL;
CREATE UNIQUE INDEX uq_message_batch_open ON message_batch(quote_id) WHERE status = 'OPEN';
CREATE UNIQUE INDEX uq_message_batch_processing ON message_batch(quote_id) WHERE status = 'PROCESSING';

-- "Which run changed this row?" is answered by the row's own timestamp falling inside a run's
-- window, so the history is read newest-first per job.
CREATE INDEX idx_job_run_name_started ON job_run(job_name, started_at DESC);

-- Spend is read per account over a period, and per order.
CREATE INDEX idx_ai_usage_account_created ON ai_usage(account_id, created_at);
CREATE INDEX idx_ai_usage_account_rfq ON ai_usage(account_id, rfq_id) WHERE rfq_id IS NOT NULL;

-- =============================================================================
-- updated_at TRIGGERS (only tables that mutate in place)
-- =============================================================================

CREATE TRIGGER trg_account_updated        BEFORE UPDATE ON account        FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_branch_updated         BEFORE UPDATE ON branch         FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_account_onboarding_updated BEFORE UPDATE ON account_onboarding FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_onboarding_step_updated BEFORE UPDATE ON onboarding_step_progress FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_app_user_updated       BEFORE UPDATE ON app_user       FOR EACH ROW EXECUTE FUNCTION set_updated_at();
-- product is the exception: updated_at says a person changed the row, and it is what
-- embedding_updated_at is compared against, so a vector written by the backfill must not bump it.
CREATE TRIGGER trg_product_updated        BEFORE UPDATE ON product        FOR EACH ROW
  WHEN (
    OLD.code IS DISTINCT FROM NEW.code
    OR OLD.canonical_name IS DISTINCT FROM NEW.canonical_name
    OR OLD.description IS DISTINCT FROM NEW.description
    OR OLD.unit IS DISTINCT FROM NEW.unit
    OR OLD.family_id IS DISTINCT FROM NEW.family_id
    OR OLD.subgroup_id IS DISTINCT FROM NEW.subgroup_id
    OR OLD.is_active IS DISTINCT FROM NEW.is_active
  )
  EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_branch_product_updated BEFORE UPDATE ON branch_product FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_combo_updated          BEFORE UPDATE ON combo          FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_branch_combo_updated   BEFORE UPDATE ON branch_combo   FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_client_updated         BEFORE UPDATE ON client         FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_channel_updated        BEFORE UPDATE ON channel        FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_rfq_updated            BEFORE UPDATE ON rfq            FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_quote_updated          BEFORE UPDATE ON quote          FOR EACH ROW EXECUTE FUNCTION set_quote_updated_at();
CREATE TRIGGER trg_promotion_updated      BEFORE UPDATE ON promotion      FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- =============================================================================
-- RESTRICTED ROLE + RLS
-- =============================================================================
--
-- Two roles hold the isolation up:
--   * the owner (this script, the migrations, the follow-up cron and the pre-auth lookups)
--     bypasses RLS because it owns the tables. That is what the jobs and the reads which
--     legitimately cross accounts need: login by email, and resolving
--     quote_send.public_token for the sessionless webapp;
--   * coti_app has DML but is NOT the owner and is NOBYPASSRLS, so every request connection
--     is subject to the policies.
--
-- Each transaction sets app.current_account_id, re-applied on every BEGIN because the pool
-- reuses connections. With no GUC the policy matches no row.
--
-- ENABLE rather than FORCE is deliberate: FORCE would subject the owner too.
--
-- Only the account is enforced. Branch scoping stays in the application: an admin
-- legitimately reads every branch of their own account.

DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'coti_app') THEN
    CREATE ROLE coti_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
END $$;

GRANT USAGE ON SCHEMA public TO coti_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO coti_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO coti_app;
GRANT EXECUTE ON FUNCTION app_current_account_id() TO coti_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO coti_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO coti_app;

REVOKE INSERT, UPDATE, DELETE ON product_family, product_subgroup FROM coti_app;
REVOKE UPDATE ON quote_representation FROM coti_app;

-- The baseline AI proposal is evidence for later evaluation, never live state to rewrite.
REVOKE UPDATE, DELETE ON quote_ai_generation, quote_ai_generation_item,
  quote_quality_evaluation, quote_quality_difference FROM coti_app;

-- A ledger of what was spent is only a ledger if no request can rewrite it.
REVOKE UPDATE, DELETE ON ai_usage FROM coti_app;

-- The grant above reaches every table, and job_run is an audit trail no request has any reason to
-- read, let alone rewrite. Only the owner the scheduled jobs run as touches it.
REVOKE ALL ON job_run FROM coti_app;

-- A sign-up invite exists before any account does; registration and cmd/invite run as the owner.
REVOKE ALL ON signup_invite FROM coti_app;

-- account matches on its own id; everything else on its account_id column.
ALTER TABLE account ENABLE ROW LEVEL SECURITY;
CREATE POLICY account_isolation ON account
  USING (id = app_current_account_id())
  WITH CHECK (id = app_current_account_id());

DO $$
DECLARE t TEXT;
BEGIN
  FOREACH t IN ARRAY ARRAY[
    'account_onboarding', 'onboarding_step_progress',
    'branch', 'app_user', 'user_branch', 'refresh_token', 'auth_token',
    'product', 'branch_product', 'product_synonym', 'product_price', 'product_alternative',
    'combo', 'combo_item', 'branch_combo',
    'client', 'tag', 'client_tag',
    'channel', 'inbound_channel_message', 'gmail_mailbox', 'gmail_authorization_state',
    'rfq', 'rfq_attachment', 'rfq_status_change',
    'quote', 'quote_number_counter', 'quote_version', 'quote_representation',
    'quote_item', 'quote_item_alternative',
    'quote_ai_generation', 'quote_ai_generation_item',
    'quote_quality_evaluation', 'quote_quality_difference',
    'quote_correction_memory', 'quote_correction_memory_source', 'quote_status_change',
    'quote_send', 'client_action',
    'message_batch', 'quote_message',
    'promotion', 'promotion_condition_item', 'promotion_tier',
    'quote_discount', 'quote_discount_item',
    'handler_decision', 'notification', 'ai_usage'
  ] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY %I ON %I USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id())',
      t || '_account_isolation', t);
  END LOOP;
END $$;


-- A frozen version's representation stays immutable; only a draft's preview may be deleted.
CREATE POLICY quote_representation_draft_delete ON quote_representation AS RESTRICTIVE FOR DELETE
  USING (EXISTS (SELECT 1 FROM quote_version version
    WHERE version.account_id = quote_representation.account_id
      AND version.id = quote_representation.version_id AND NOT version.is_immutable));

ALTER TABLE branch ADD CONSTRAINT uq_branch_account_id UNIQUE (account_id, id);
CREATE TABLE arca_setup (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL UNIQUE REFERENCES account(id) ON DELETE CASCADE,
  -- The ARCA deployment the certificate was requested for; a server set to the other cannot use it.
  environment arca_environment NOT NULL,
  tax_id VARCHAR(11) NOT NULL,
  csr TEXT NOT NULL,
  sealed_key TEXT NOT NULL,
  certificate TEXT NOT NULL DEFAULT '',
  sealed_ticket TEXT NOT NULL DEFAULT '',
  certificate_expires_at TIMESTAMPTZ,
  UNIQUE (account_id, id)
);

ALTER TABLE arca_setup ENABLE ROW LEVEL SECURITY;
ALTER TABLE arca_setup FORCE ROW LEVEL SECURITY;
CREATE POLICY arca_setup_tenant ON arca_setup
  USING (account_id = NULLIF(current_setting('app.current_account_id', true), '')::uuid)
  WITH CHECK (account_id = NULLIF(current_setting('app.current_account_id', true), '')::uuid);

CREATE TABLE invoice (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id             UUID NOT NULL,
  branch_id              UUID NOT NULL,
  quote_id               UUID NOT NULL,
  quote_version_id       UUID NOT NULL,
  -- The ARCA deployment that authorizes it; HOMOLOGATION invoices have no fiscal validity.
  environment            arca_environment NOT NULL,
  kind                   voucher_kind NOT NULL,
  -- On a credit note: the invoice it cancels.
  credited_invoice_id    UUID,
  -- On an invoice issued after a credit note: the credited invoice it bills the sale again after.
  replaces_invoice_id    UUID,
  status                 invoice_status NOT NULL DEFAULT 'PENDING',
  invoice_type           invoice_type NOT NULL,
  point_of_sale          INTEGER NOT NULL,
  number                 BIGINT,
  -- The number last requested from ARCA, written before the request: how an unknown outcome is checked.
  claimed_number         BIGINT,
  issued_on              DATE NOT NULL,
  cae                    VARCHAR(14),
  cae_expires_on         DATE,
  issuer_cuit            VARCHAR(11) NOT NULL,
  receiver_name          VARCHAR(255) NOT NULL,
  receiver_doc_type      receiver_doc_type NOT NULL,
  receiver_doc_number    VARCHAR(11),
  receiver_iva_condition iva_condition NOT NULL,
  net_amount             NUMERIC(14,2) NOT NULL,
  exempt_amount          NUMERIC(14,2) NOT NULL,
  vat_amount             NUMERIC(14,2) NOT NULL,
  total                  NUMERIC(14,2) NOT NULL,
  currency               CHAR(3) NOT NULL,
  snapshot               JSONB NOT NULL DEFAULT '{}',
  issuer_profile         JSONB NOT NULL DEFAULT '{}',
  issuer_iva_condition   iva_condition NOT NULL DEFAULT 'REGISTERED',
  -- [{rate, base, amount}] as decimal strings, as authorized.
  vat_breakdown          JSONB NOT NULL DEFAULT '[]',
  issues                 JSONB NOT NULL DEFAULT '[]',
  arca_request           TEXT,
  arca_response          TEXT,
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT fk_invoice_account FOREIGN KEY (account_id) REFERENCES account(id),
  CONSTRAINT fk_invoice_branch FOREIGN KEY (account_id, branch_id) REFERENCES branch(account_id, id),
  CONSTRAINT fk_invoice_quote FOREIGN KEY (account_id, branch_id, quote_id) REFERENCES quote(account_id, branch_id, id),
  CONSTRAINT fk_invoice_quote_version FOREIGN KEY (account_id, quote_id, quote_version_id) REFERENCES quote_version(account_id, quote_id, id),
  CONSTRAINT chk_invoice_amounts CHECK (net_amount >= 0 AND exempt_amount >= 0 AND vat_amount >= 0 AND total > 0 AND total = net_amount + exempt_amount + vat_amount),
  CONSTRAINT chk_invoice_identifiers CHECK (point_of_sale BETWEEN 1 AND 99999 AND issuer_cuit ~ '^[0-9]{11}$' AND (number IS NULL OR number > 0) AND (claimed_number IS NULL OR claimed_number > 0) AND (cae IS NULL OR cae ~ '^[0-9]{14}$')),
  CONSTRAINT chk_invoice_issued CHECK (
    status <> 'ISSUED' OR (number IS NOT NULL AND cae IS NOT NULL AND cae_expires_on IS NOT NULL)
  ),
  CONSTRAINT uq_invoice_link_tenant UNIQUE (account_id, quote_id, environment, id),
  CONSTRAINT fk_invoice_credited FOREIGN KEY (account_id, quote_id, environment, credited_invoice_id)
    REFERENCES invoice(account_id, quote_id, environment, id),
  CONSTRAINT fk_invoice_replaces FOREIGN KEY (account_id, quote_id, environment, replaces_invoice_id)
    REFERENCES invoice(account_id, quote_id, environment, id),
  CONSTRAINT chk_invoice_links CHECK (
    (kind = 'CREDIT_NOTE' AND credited_invoice_id IS NOT NULL AND replaces_invoice_id IS NULL)
    OR (kind = 'INVOICE' AND credited_invoice_id IS NULL)
  )
);

-- One live invoice per sale and environment: each new one names the credited invoice it follows.
CREATE UNIQUE INDEX uq_invoice_active_quote ON invoice(quote_id, environment, replaces_invoice_id) NULLS NOT DISTINCT
  WHERE kind = 'INVOICE' AND status <> 'REJECTED';
-- One credit note per invoice: a pending one holds it, an issued one cancels it for good.
CREATE UNIQUE INDEX uq_invoice_credit_note ON invoice(credited_invoice_id, environment)
  WHERE kind = 'CREDIT_NOTE' AND status <> 'REJECTED';
CREATE UNIQUE INDEX uq_invoice_number ON invoice(account_id, environment, issuer_cuit, point_of_sale, kind, invoice_type, number)
  WHERE number IS NOT NULL;
CREATE UNIQUE INDEX uq_invoice_pending_series ON invoice(account_id, environment, issuer_cuit, point_of_sale, kind, invoice_type)
  WHERE status = 'PENDING';
ALTER TABLE invoice FORCE ROW LEVEL SECURITY;
CREATE INDEX idx_invoice_account_quote ON invoice(account_id, quote_id);

CREATE TRIGGER trg_invoice_updated BEFORE UPDATE ON invoice
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE invoice ENABLE ROW LEVEL SECURITY;
CREATE POLICY invoice_account_isolation ON invoice
  USING (account_id = app_current_account_id())
  WITH CHECK (account_id = app_current_account_id());

-- An authorized invoice is a fiscal record: it is corrected with a credit note, never deleted.
GRANT SELECT, INSERT, UPDATE ON invoice TO coti_app;
REVOKE DELETE ON invoice FROM coti_app;


CREATE FUNCTION protect_issued_invoice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'ISSUED' THEN RAISE EXCEPTION 'Authorized invoices are immutable'; END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER trg_invoice_immutable BEFORE UPDATE ON invoice FOR EACH ROW EXECUTE FUNCTION protect_issued_invoice();

CREATE FUNCTION check_invoice_links() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.credited_invoice_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM invoice WHERE id = NEW.credited_invoice_id AND kind = 'INVOICE' AND status = 'ISSUED'
  ) THEN
    RAISE EXCEPTION 'A credit note cancels an issued invoice';
  END IF;
  IF NEW.replaces_invoice_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM invoice WHERE credited_invoice_id = NEW.replaces_invoice_id AND kind = 'CREDIT_NOTE' AND status = 'ISSUED'
  ) THEN
    RAISE EXCEPTION 'An invoice replaces only an invoice an issued credit note cancelled';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER trg_invoice_links BEFORE INSERT OR UPDATE OF kind, credited_invoice_id, replaces_invoice_id ON invoice
  FOR EACH ROW EXECUTE FUNCTION check_invoice_links();

CREATE TABLE customer_identity (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL REFERENCES account(id),
  tax_id VARCHAR(11) NOT NULL CHECK (tax_id ~ '^[0-9]{11}$'),
  password_hash TEXT,
  google_subject VARCHAR(255),
  name VARCHAR(255),
  failed_attempts INTEGER NOT NULL DEFAULT 0,
  locked_until TIMESTAMPTZ,
  disabled_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT uq_customer_identity_scope UNIQUE (account_id, id),
  CONSTRAINT ck_customer_identity_credential CHECK (password_hash IS NOT NULL OR google_subject IS NOT NULL)
);
CREATE UNIQUE INDEX uq_customer_identity_active_tax_id ON customer_identity(account_id, tax_id)
  WHERE disabled_at IS NULL;

CREATE TABLE customer_session (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id UUID NOT NULL REFERENCES account(id),
  customer_id UUID NOT NULL,
  token_hash VARCHAR(64) NOT NULL UNIQUE,
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (account_id, customer_id) REFERENCES customer_identity(account_id, id)
);
CREATE INDEX idx_customer_session_subject ON customer_session(account_id, customer_id);

ALTER TABLE customer_identity ENABLE ROW LEVEL SECURITY;
CREATE POLICY customer_identity_account_isolation ON customer_identity
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());
ALTER TABLE customer_session ENABLE ROW LEVEL SECURITY;
CREATE POLICY customer_session_account_isolation ON customer_session
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());
CREATE UNIQUE INDEX uq_customer_google_subject ON customer_identity(account_id,google_subject) WHERE disabled_at IS NULL AND google_subject IS NOT NULL;
CREATE TYPE customer_auth_purpose AS ENUM ('GOOGLE_SIGNUP');
CREATE TABLE customer_auth_challenge (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 customer_id UUID,
 purpose customer_auth_purpose NOT NULL,
 token_hash VARCHAR(64) NOT NULL UNIQUE,
 payload JSONB NOT NULL DEFAULT '{}',
 expires_at TIMESTAMPTZ NOT NULL,
 consumed_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY (account_id,customer_id) REFERENCES customer_identity(account_id,id)
);
CREATE INDEX idx_customer_challenge_subject ON customer_auth_challenge(account_id,customer_id,purpose);
ALTER TABLE customer_auth_challenge ENABLE ROW LEVEL SECURITY;
CREATE POLICY customer_auth_challenge_account_isolation ON customer_auth_challenge USING (account_id=app_current_account_id()) WITH CHECK (account_id=app_current_account_id());

CREATE TYPE client_contact_source AS ENUM ('LEGACY','CHANNEL','CUSTOMER','SELLER');
CREATE TYPE client_contact_review_status AS ENUM ('PENDING','ASSOCIATED','SEPARATE','RECORDED','MERGED');

CREATE TABLE client_contact (
 CONSTRAINT uq_client_contact_account_id UNIQUE(account_id,id),
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 client_id UUID NOT NULL,
 kind channel_type NOT NULL CHECK (kind IN ('WHATSAPP','EMAIL')),
 value VARCHAR(255) NOT NULL,
 is_primary BOOLEAN NOT NULL DEFAULT FALSE,
 -- The main contact the customer chose; without one it is the first WhatsApp proved, else the first contact.
 is_main BOOLEAN NOT NULL DEFAULT FALSE,
 source client_contact_source NOT NULL,
 original_value VARCHAR(255),
 -- Set only on proof: the channel a message came from, or the customer's own verification.
 verified_at TIMESTAMPTZ,
 retired_at TIMESTAMPTZ,
 declared_by UUID,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY (account_id,client_id) REFERENCES client(account_id,id) ON DELETE CASCADE,
 CONSTRAINT fk_client_contact_declared_by FOREIGN KEY (account_id,declared_by) REFERENCES customer_identity(account_id,id),
 UNIQUE(account_id,client_id,kind,value),
 CONSTRAINT ck_client_contact_main CHECK (NOT is_main OR (verified_at IS NOT NULL AND retired_at IS NULL))
);
CREATE UNIQUE INDEX uq_client_contact_primary ON client_contact(account_id,client_id,kind) WHERE is_primary;
CREATE UNIQUE INDEX uq_client_contact_main ON client_contact(account_id,client_id) WHERE is_main;
CREATE INDEX idx_client_contact_lookup ON client_contact(account_id,kind,value);


CREATE UNIQUE INDEX uq_verified_client_contact ON client_contact(account_id,kind,value) WHERE verified_at IS NOT NULL AND retired_at IS NULL;

CREATE TABLE client_contact_observation (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 branch_id UUID NOT NULL,
 -- NULL when a migration, not an inbound message, raised the observation.
 message_id UUID,
 source_client_id UUID,
 candidate_client_id UUID,
 tax_id VARCHAR(11),
 kind channel_type NOT NULL CHECK (kind IN ('WHATSAPP','EMAIL')),
 value VARCHAR(255) NOT NULL,
 declared_name VARCHAR(255),
 original_text TEXT NOT NULL,
 status client_contact_review_status NOT NULL DEFAULT 'PENDING',
 decided_by UUID,
 decided_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY (account_id,branch_id) REFERENCES branch(account_id,id),
 FOREIGN KEY (account_id,source_client_id) REFERENCES client(account_id,id),
 FOREIGN KEY (account_id,candidate_client_id) REFERENCES client(account_id,id),
 FOREIGN KEY (account_id,decided_by) REFERENCES app_user(account_id,id),
 CONSTRAINT fk_client_contact_observation_message FOREIGN KEY (account_id,message_id) REFERENCES inbound_channel_message(account_id,id),
 UNIQUE(account_id,message_id,kind,value)
);
CREATE INDEX idx_contact_observation_pending ON client_contact_observation(account_id,branch_id,created_at) WHERE status='PENDING';
ALTER TABLE client_contact ENABLE ROW LEVEL SECURITY;
CREATE POLICY client_contact_account_isolation ON client_contact USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());
ALTER TABLE client_contact_observation ENABLE ROW LEVEL SECURITY;
CREATE POLICY client_contact_observation_account_isolation ON client_contact_observation USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

CREATE FUNCTION seed_client_contacts() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.phone IS NOT NULL AND btrim(NEW.phone)<>'' THEN
  INSERT INTO client_contact(account_id,client_id,kind,value,is_primary,source) VALUES(NEW.account_id,NEW.id,'WHATSAPP',regexp_replace(NEW.phone,'[^0-9+]','','g'),TRUE,'SELLER');
 END IF;
 IF NEW.email IS NOT NULL AND btrim(NEW.email)<>'' THEN
  INSERT INTO client_contact(account_id,client_id,kind,value,is_primary,source) VALUES(NEW.account_id,NEW.id,'EMAIL',lower(btrim(NEW.email)),TRUE,'SELLER');
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER seed_client_contacts AFTER INSERT ON client FOR EACH ROW EXECUTE FUNCTION seed_client_contacts();

CREATE TYPE client_contact_challenge_purpose AS ENUM ('VERIFY','RECOVER');

CREATE TABLE client_contact_challenge (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 customer_id UUID NOT NULL,
 client_id UUID NOT NULL,
 purpose client_contact_challenge_purpose NOT NULL,
 kind channel_type NOT NULL CHECK(kind IN ('WHATSAPP','EMAIL')),
 value VARCHAR(255) NOT NULL,
 token_hash VARCHAR(64) NOT NULL,
 attempts INTEGER NOT NULL DEFAULT 0,
 expires_at TIMESTAMPTZ NOT NULL,
 consumed_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 -- The portal page a verification returns to, so an emailed link leads back to the quote it was for.
 next_path VARCHAR(255),
 -- Set only when this proof succeeded; a newer request consumes a proof without proving it.
 proved_at TIMESTAMPTZ,
 FOREIGN KEY(account_id,customer_id) REFERENCES customer_identity(account_id,id),
 FOREIGN KEY(account_id,client_id) REFERENCES client(account_id,id)
);
CREATE INDEX idx_contact_challenge_customer ON client_contact_challenge(account_id,customer_id,created_at);
CREATE INDEX idx_contact_challenge_destination ON client_contact_challenge(kind,value,created_at);
ALTER TABLE client_contact_challenge ENABLE ROW LEVEL SECURITY;
CREATE POLICY contact_challenge_account_isolation ON client_contact_challenge USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

-- One row per wrong proof, so failed guesses against a destination are counted across every supplier.
CREATE TABLE client_contact_challenge_failure (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 -- Empty for a wrong code a customer sent by WhatsApp, which names only the sender's number.
 challenge_id UUID REFERENCES client_contact_challenge(id) ON DELETE CASCADE,
 kind channel_type NOT NULL CHECK(kind IN ('WHATSAPP','EMAIL')),
 value VARCHAR(255) NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_contact_challenge_failure_destination ON client_contact_challenge_failure(account_id,kind,value,created_at);
ALTER TABLE client_contact_challenge_failure ENABLE ROW LEVEL SECURITY;
CREATE POLICY contact_challenge_failure_account_isolation ON client_contact_challenge_failure USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

-- Runs as the table owner so the anti-spam cap sees every supplier's proofs; returns only counts, and
-- only for the caller's own account.
CREATE FUNCTION contact_destination_activity(p_account_id UUID, p_kind channel_type, p_value TEXT, p_challenges_since TIMESTAMPTZ, p_failures_since TIMESTAMPTZ, p_all_since TIMESTAMPTZ)
 RETURNS TABLE(supplier_challenges INTEGER, supplier_failures INTEGER, all_challenges INTEGER)
 LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
 IF p_account_id IS DISTINCT FROM app_current_account_id() THEN
  RAISE EXCEPTION 'Destination activity is readable only for the current account' USING ERRCODE='42501';
 END IF;
 RETURN QUERY SELECT
  (SELECT count(*)::int FROM client_contact_challenge c WHERE c.account_id=p_account_id AND c.kind=p_kind AND c.value=p_value AND c.created_at>p_challenges_since),
  (SELECT count(*)::int FROM client_contact_challenge_failure f WHERE f.account_id=p_account_id AND f.kind=p_kind AND f.value=p_value AND f.created_at>p_failures_since),
  (SELECT count(*)::int FROM client_contact_challenge c WHERE c.kind=p_kind AND c.value=p_value AND c.created_at>p_all_since);
END;
$$;
REVOKE ALL ON FUNCTION contact_destination_activity(UUID,channel_type,TEXT,TIMESTAMPTZ,TIMESTAMPTZ,TIMESTAMPTZ) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION contact_destination_activity(UUID,channel_type,TEXT,TIMESTAMPTZ,TIMESTAMPTZ,TIMESTAMPTZ) TO coti_app;

CREATE TYPE client_contact_outbox_purpose AS ENUM ('REQUEST_NAME');
CREATE TYPE client_contact_outbox_status AS ENUM ('PENDING','SENDING','SENT','FAILED','COMPLETED');

CREATE TABLE client_contact_outbox (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 branch_id UUID NOT NULL,
 channel_id UUID NOT NULL,
 kind channel_type NOT NULL CHECK(kind IN ('WHATSAPP','EMAIL')),
 value VARCHAR(255) NOT NULL,
 purpose client_contact_outbox_purpose NOT NULL,
 status client_contact_outbox_status NOT NULL DEFAULT 'PENDING',
 provider_reference TEXT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 status_changed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(account_id,branch_id) REFERENCES branch(account_id,id),
 FOREIGN KEY(account_id,branch_id,channel_id) REFERENCES channel(account_id,branch_id,id),
 UNIQUE(account_id,kind,value,purpose)
);
ALTER TABLE client_contact_outbox ENABLE ROW LEVEL SECURITY;
CREATE POLICY contact_outbox_account_isolation ON client_contact_outbox USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());


CREATE FUNCTION protect_client_tax_id() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.tax_id IS NOT NULL AND NEW.tax_id IS DISTINCT FROM OLD.tax_id THEN
  RAISE EXCEPTION 'Client fiscal identifiers are immutable' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END;
$$;

CREATE TRIGGER protect_client_tax_id BEFORE UPDATE OF tax_id ON client FOR EACH ROW EXECUTE FUNCTION protect_client_tax_id();

-- A registered profile is its customer's; only the schema owner, which runs migrations and teardown,
-- may delete one.
CREATE FUNCTION protect_registered_client() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.tax_id IS NOT NULL AND NOT pg_has_role(current_user,(SELECT relowner FROM pg_class WHERE oid=TG_RELID),'USAGE') THEN
  RAISE EXCEPTION 'A client with a CUIT cannot be deleted' USING ERRCODE='23514';
 END IF;
 RETURN OLD;
END;
$$;

CREATE TRIGGER protect_registered_client BEFORE DELETE ON client FOR EACH ROW EXECUTE FUNCTION protect_registered_client();

CREATE TABLE customer_contact_ownership (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 customer_id UUID NOT NULL,
 contact_id UUID NOT NULL,
 includes_profile_history BOOLEAN NOT NULL,
 verified_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(account_id,customer_id) REFERENCES customer_identity(account_id,id) ON DELETE CASCADE,
 FOREIGN KEY(account_id,contact_id) REFERENCES client_contact(account_id,id) ON DELETE CASCADE,
 UNIQUE(account_id,customer_id,contact_id)
);
ALTER TABLE customer_contact_ownership ENABLE ROW LEVEL SECURITY;
CREATE POLICY customer_contact_ownership_account_isolation ON customer_contact_ownership
 USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

CREATE TABLE customer_contact_history (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 customer_id UUID NOT NULL,
 rfq_id UUID NOT NULL,
 FOREIGN KEY(account_id,rfq_id) REFERENCES rfq(account_id,id) ON DELETE CASCADE,
 kind channel_type NOT NULL CHECK(kind IN ('EMAIL','WHATSAPP')),
 value VARCHAR(255) NOT NULL,
 FOREIGN KEY(account_id,customer_id) REFERENCES customer_identity(account_id,id) ON DELETE CASCADE,
 UNIQUE(account_id,customer_id,rfq_id,kind,value)
);
ALTER TABLE customer_contact_history ENABLE ROW LEVEL SECURITY;
CREATE POLICY customer_contact_history_account_isolation ON customer_contact_history
 USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

CREATE TABLE client_merge_audit (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 account_id UUID NOT NULL REFERENCES account(id),
 source_client_id UUID NOT NULL,
 target_client_id UUID NOT NULL,
 -- NULL when the customer's own contact proof merged the profiles.
 merged_by UUID,
 merged_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 -- A seller merge into a customer's account: its orders stay out of the portal until confirmed.
 requires_customer_proof BOOLEAN NOT NULL DEFAULT FALSE,
 -- When the customer proved one of the merged profile's contacts.
 customer_confirmed_at TIMESTAMPTZ,
 CONSTRAINT uq_client_merge_audit_account_id UNIQUE (account_id, id),
 CONSTRAINT ck_client_merge_audit_confirmation
   CHECK (customer_confirmed_at IS NULL OR requires_customer_proof),
 FOREIGN KEY (account_id,source_client_id) REFERENCES client(account_id,id),
 FOREIGN KEY (account_id,target_client_id) REFERENCES client(account_id,id),
 FOREIGN KEY (account_id,merged_by) REFERENCES app_user(account_id,id)
);
CREATE INDEX idx_client_merge_audit_target ON client_merge_audit(account_id,target_client_id);
ALTER TABLE client_merge_audit ENABLE ROW LEVEL SECURITY;
CREATE POLICY client_merge_audit_account_isolation ON client_merge_audit
 USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

-- Orders a seller merged into a customer's account, kept out of the portal until the customer proves
-- one of the merged profile's contacts.
CREATE TABLE client_merge_rfq (
 account_id UUID NOT NULL REFERENCES account(id),
 merge_audit_id UUID NOT NULL,
 rfq_id UUID NOT NULL,
 PRIMARY KEY (account_id, merge_audit_id, rfq_id),
 FOREIGN KEY (account_id, merge_audit_id) REFERENCES client_merge_audit(account_id, id),
 FOREIGN KEY (account_id, rfq_id) REFERENCES rfq(account_id, id)
);
CREATE INDEX idx_client_merge_rfq_rfq ON client_merge_rfq(account_id, rfq_id);
ALTER TABLE client_merge_rfq ENABLE ROW LEVEL SECURITY;
CREATE POLICY client_merge_rfq_account_isolation ON client_merge_rfq
 USING(account_id=app_current_account_id()) WITH CHECK(account_id=app_current_account_id());

ALTER TABLE client_tag_exclusion ENABLE ROW LEVEL SECURITY;
CREATE POLICY client_tag_exclusion_account_isolation ON client_tag_exclusion
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());

ALTER TABLE rfq_intake_window ENABLE ROW LEVEL SECURITY;
CREATE POLICY rfq_intake_window_account_isolation ON rfq_intake_window
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());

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
  last_material_at TIMESTAMPTZ,
  seller_seen_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (account_id, rfq_id) REFERENCES rfq(account_id, id) ON DELETE CASCADE,
  FOREIGN KEY (account_id, branch_id, quote_id) REFERENCES quote(account_id, branch_id, id),
  FOREIGN KEY (account_id, branch_id, channel_id) REFERENCES channel(account_id, branch_id, id)
);
CREATE UNIQUE INDEX uq_whatsapp_order_choice_waiting
  ON whatsapp_order_choice(account_id, branch_id, channel_id, sender_id) WHERE status = 'WAITING';
CREATE INDEX idx_whatsapp_order_choice_waiting_quote
  ON whatsapp_order_choice(account_id, branch_id, quote_id) WHERE status = 'WAITING';
ALTER TABLE whatsapp_order_choice ENABLE ROW LEVEL SECURITY;
CREATE POLICY whatsapp_order_choice_account_isolation ON whatsapp_order_choice
  USING (account_id = app_current_account_id()) WITH CHECK (account_id = app_current_account_id());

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
