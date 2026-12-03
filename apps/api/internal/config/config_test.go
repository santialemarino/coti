package config

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

const validSecret = "0123456789abcdef0123456789abcdef" // 32 chars.

// setEnv applies the given variables for the test and clears everything else Load
// reads, so a stray value in the developer's shell cannot change the outcome.
func setEnv(t *testing.T, vars map[string]string) {
	t.Helper()
	known := []string{
		"ENV", "LOG_LEVEL", "API_PORT",
		"CUSTOMER_GOOGLE_CLIENT_ID", "CUSTOMER_GOOGLE_CLIENT_SECRET", "CUSTOMER_GOOGLE_LOCAL_ORIGIN", "CUSTOMER_GOOGLE_TIMEOUT_SECONDS", "CUSTOMER_GOOGLE_SIGNUP_TTL_MINUTES", "CUSTOMER_RECOVERY_TTL_MINUTES", "CUSTOMER_ORDER_PAGE_SIZE",
		"CUSTOMER_SESSION_TTL_DAYS", "CUSTOMER_MAX_FAILED_ATTEMPTS", "CUSTOMER_LOCKOUT_MINUTES", "CUSTOMER_PASSWORD_MIN_LENGTH",
		"ARCA_SETUP_ENCRYPTION_KEY", "ARCA_SETUP_TIMEOUT_SECONDS", "ARCA_ENVIRONMENT",
		"INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT",
		"SERVER_READ_TIMEOUT_SECONDS", "SERVER_WRITE_TIMEOUT_SECONDS", "SERVER_SHUTDOWN_TIMEOUT_SECONDS",
		"DATABASE_URL", "DATABASE_ADMIN_URL", "DB_MAX_CONNS", "DB_MIN_CONNS",
		"DB_MAX_CONN_LIFETIME_MINUTES", "DB_MAX_CONN_IDLE_MINUTES", "DB_CONNECT_TIMEOUT_SECONDS",
		"AUTH_JWT_SECRET", "AUTH_ACCESS_TTL_MINUTES", "AUTH_REFRESH_TTL_HOURS",
		"AUTH_REFRESH_REMEMBER_DAYS", "AUTH_REFRESH_REUSE_GRACE_SECONDS",
		"AUTH_MAX_FAILED_ATTEMPTS", "AUTH_LOCKOUT_MINUTES", "AUTH_PASSWORD_MIN_LENGTH",
		"AUTH_PASSWORD_RESET_TTL_MINUTES", "AUTH_EMAIL_VERIFICATION_TTL_HOURS",
		"AUTH_REQUIRE_VERIFIED_EMAIL", "AUTH_INVITE_TTL_HOURS",
		"SIGNUP_ENABLED", "SIGNUP_INVITE_TTL_DAYS",
		"RATE_LIMIT_ENABLED", "RATE_LIMIT_WINDOW_SECONDS", "RATE_LIMIT_GLOBAL_MAX",
		"RATE_LIMIT_CREDENTIALS_MAX", "RATE_LIMIT_SIGNUP_MAX", "RATE_LIMIT_MAIL_MAX",
		"RATE_LIMIT_AI_MAX", "RATE_LIMIT_CONTACT_VERIFICATION_MAX", "RATE_LIMIT_PROFILE_MAX",
		"RATE_LIMIT_MAIL_PER_ADDRESS_MAX", "RATE_LIMIT_TRUSTED_PROXY_HOPS",
		"RATE_LIMIT_TRUSTED_PROXY_CIDRS",
		"MAIL_PROVIDER", "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME",
		"MAIL_SMTP_HOST", "MAIL_SMTP_PORT", "MAIL_SMTP_USERNAME", "MAIL_SMTP_PASSWORD",
		"MAIL_SMTP_STARTTLS", "MAIL_SMTP_TIMEOUT_SECONDS",
		"AI_ANTHROPIC_API_KEY", "AI_ANTHROPIC_BASE_URL", "AI_OPENAI_API_KEY", "AI_OPENAI_BASE_URL",
		"AI_LLM_PROVIDER", "AI_LLM_MODEL", "AI_LLM_EFFORT", "AI_LLM_MAX_TOKENS",
		"AI_LLM_TIMEOUT_SECONDS",
		"AI_EMBEDDINGS_PROVIDER", "AI_EMBEDDINGS_MODEL", "AI_EMBEDDINGS_TIMEOUT_SECONDS",
		"AI_TRANSCRIPTION_PROVIDER", "AI_TRANSCRIPTION_MODEL", "AI_TRANSCRIPTION_TIMEOUT_SECONDS",
		"AI_MAX_ATTEMPTS", "AI_RETRY_BACKOFF_SECONDS", "AI_MAX_BACKOFF_SECONDS",
		"AI_EMBEDDINGS_BATCH_SIZE", "AI_USAGE_WRITE_TIMEOUT_SECONDS",
		"WEB_BACKOFFICE_URL",
		"CATALOG_DEFAULT_PAGE_SIZE", "CATALOG_MAX_PAGE_SIZE",
		"CATALOG_SEARCH_TOP_K", "CATALOG_SEARCH_OVER_FETCH_FACTOR",
		"CATALOG_SEARCH_MAX_FETCH", "CATALOG_SEARCH_IVFFLAT_PROBES", "CATALOG_SEARCH_RRF_K",
		"CATALOG_EMBEDDING_BATCH_SIZE",
		"CATALOG_MATCH_MIN_CONFIDENCE_PERCENT", "CATALOG_MATCH_AMBIGUITY_MARGIN_PERCENT",
		"CATALOG_MATCH_COVERAGE_WEIGHT_PERCENT", "CATALOG_MATCH_SIMILARITY_FLOOR_PERCENT",
		"CATALOG_MATCH_SIMILARITY_CEILING_PERCENT", "CATALOG_MATCH_HIGH_CONFIDENCE_PERCENT",
		"CATALOG_MATCH_REVIEW_FLOOR_PERCENT", "CATALOG_MATCH_REVIEW_MAX_LINES",
		"QUOTE_CORRECTION_SYNONYM_MIN_SUPPORT",
		"CATALOG_ALTERNATIVE_SUGGESTION_BATCH", "CATALOG_ALTERNATIVE_SUGGESTION_CANDIDATES",
		"CATALOG_IMPORT_MAX_BYTES",
		"PRICE_IMPORT_MAX_BYTES",
		"JOB_TIMEOUT_MINUTES",
		"QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS", "QUOTE_AUTO_ARCHIVE_CLOSED_DAYS", "QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS",
		"QUOTE_AUTO_ARCHIVE_BATCH_SIZE",
		"QUOTE_FOLLOWUP_SELLER_IDLE_DAYS", "QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS",
		"QUOTE_FOLLOWUP_BATCH_SIZE", "QUEUE_STALE_AFTER_DAYS",
		"RFQ_MAX_TEXT_CHARACTERS", "RFQ_MAX_ITEMS", "RFQ_MAX_SPREADSHEET_ROWS",
		"RFQ_PIPELINE_TIMEOUT_SECONDS", "RFQ_AUTO_QUOTE_ENABLED", "RFQ_INTAKE_WINDOW_IDLE_SECONDS",
		"RFQ_INTAKE_WINDOW_MAX_SECONDS", "CHANNEL_HEALTH_WINDOW_DAYS",
		"REPORTS_MAX_RANGE_DAYS",
		"QUOTE_CORRECTION_SIMILARITY_PERCENT", "QUOTE_CORRECTION_MAX_PATTERNS_PER_ACCOUNT",
		"QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES", "QUOTE_CORRECTION_PROCESSING_BATCH_SIZE",
		"QUOTE_LOGO_FETCH_TIMEOUT_SECONDS", "QUOTE_LOGO_MAX_SIZE_BYTES",
		"QUOTE_LOGO_MAX_PIXELS", "QUOTE_LOGO_MAX_REDIRECTS",
		"STORAGE_PROVIDER", "STORAGE_LOCAL_DIR", "STORAGE_LOCAL_API_BASE_URL",
		"STORAGE_LOCAL_SIGNING_SECRET", "STORAGE_ENDPOINT", "STORAGE_REGION", "STORAGE_BUCKET",
		"STORAGE_ACCESS_KEY", "STORAGE_SECRET_KEY",
		"STORAGE_MAX_FILE_SIZE_BYTES", "STORAGE_SIGNED_URL_EXPIRY_MINUTES",
		"CHANNEL_CONFIG_ENCRYPTION_KEY",
		"WHATSAPP_APP_SECRET", "WHATSAPP_GRAPH_API_VERSION", "WHATSAPP_REQUEST_TIMEOUT_SECONDS",
		"WHATSAPP_WEBHOOK_MAX_BYTES",
		"GMAIL_OAUTH_CLIENT_ID", "GMAIL_OAUTH_CLIENT_SECRET", "GMAIL_OAUTH_REDIRECT_URL",
		"GMAIL_REQUEST_TIMEOUT_SECONDS", "GMAIL_POLL_INTERVAL_SECONDS", "GMAIL_OAUTH_STATE_TTL_MINUTES",
		"GMAIL_MAX_RAW_BYTES", "GMAIL_MAX_JSON_BYTES", "GMAIL_MAX_MIME_PARTS",
		"GMAIL_SIGNATURE_IMAGE_MAX_BYTES",
	}
	for _, k := range known {
		t.Setenv(k, "")
	}
	for k, v := range vars {
		t.Setenv(k, v)
	}
}

func minimalEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL":       "postgres://app@localhost:5432/coti",
		"DATABASE_ADMIN_URL": "postgres://owner@localhost:5432/coti",
		"AUTH_JWT_SECRET":    validSecret,
		// The default storage provider signs its own links, so its secret is as required as
		// the token one.
		"STORAGE_LOCAL_SIGNING_SECRET": validSecret,
	}
}

func TestLoad_Defaults(t *testing.T) {
	setEnv(t, minimalEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}

	if cfg.Environment != EnvironmentDevelopment {
		t.Errorf("Environment = %q, want %q", cfg.Environment, EnvironmentDevelopment)
	}
	if cfg.Server.Port != "8000" {
		t.Errorf("Server.Port = %q, want %q", cfg.Server.Port, "8000")
	}
	if cfg.Server.ReadTimeout != 15*time.Second || cfg.Server.WriteTimeout != 90*time.Second ||
		cfg.Server.ShutdownTimeout != 10*time.Second {
		t.Errorf("Server timeouts = %v/%v/%v, want 15s/90s/10s",
			cfg.Server.ReadTimeout, cfg.Server.WriteTimeout, cfg.Server.ShutdownTimeout)
	}
	if cfg.Server.EdgeTimeout != 100*time.Second {
		t.Errorf("Server.EdgeTimeout = %v, want 100s", cfg.Server.EdgeTimeout)
	}
	if cfg.Database.MaxConns != 10 {
		t.Errorf("Database.MaxConns = %d, want 10", cfg.Database.MaxConns)
	}
	if cfg.QuoteLogo.FetchTimeout != 3*time.Second || cfg.QuoteLogo.MaxSizeBytes != 2*1024*1024 ||
		cfg.QuoteLogo.MaxPixels != 12_000_000 || cfg.QuoteLogo.MaxRedirects != 3 {
		t.Errorf("QuoteLogo = %+v, want documented defaults", cfg.QuoteLogo)
	}
	if cfg.Auth.AccessTTL != 15*time.Minute {
		t.Errorf("Auth.AccessTTL = %v, want 15m", cfg.Auth.AccessTTL)
	}
	if cfg.Auth.RefreshRememberTTL != 30*24*time.Hour {
		t.Errorf("Auth.RefreshRememberTTL = %v, want 720h", cfg.Auth.RefreshRememberTTL)
	}
	if cfg.PriceImport.MaxBytes != defaultPriceImportMaxBytes {
		t.Errorf("PriceImport.MaxBytes = %d, want %d", cfg.PriceImport.MaxBytes, defaultPriceImportMaxBytes)
	}
	if cfg.CatalogImport.MaxBytes != defaultCatalogImportMaxBytes {
		t.Errorf("CatalogImport.MaxBytes = %d, want %d", cfg.CatalogImport.MaxBytes, defaultCatalogImportMaxBytes)
	}
	// Pinned exactly rather than as a relationship: .env.example and docs/technical quote these
	// three numbers, and a drifting default would leave them describing a different product.
	if cfg.RFQ.MaxTextCharacters != 20000 {
		t.Errorf("RFQ.MaxTextCharacters = %d, want 20000", cfg.RFQ.MaxTextCharacters)
	}
	if cfg.RFQ.MaxItems != 200 {
		t.Errorf("RFQ.MaxItems = %d, want 200", cfg.RFQ.MaxItems)
	}
	if cfg.RFQ.PipelineTimeout != 165*time.Second {
		t.Errorf("RFQ.PipelineTimeout = %v, want 165s", cfg.RFQ.PipelineTimeout)
	}
	if cfg.Reports.MaxRangeDays != 366 {
		t.Errorf("Reports.MaxRangeDays = %d, want 366", cfg.Reports.MaxRangeDays)
	}
	if cfg.QuoteCorrection.SimilarityPercent != 80 ||
		cfg.QuoteCorrection.MaxPatternsPerAccount != 1000 ||
		cfg.QuoteCorrection.MaxInterpretationExamples != 3 ||
		cfg.QuoteCorrection.ProcessingBatchSize != 100 {
		t.Errorf("QuoteCorrection defaults = %+v, want 80/1000/3/100", cfg.QuoteCorrection)
	}
	// The pipeline that runs with a request open has to answer inside the response budget, or its
	// reply is cut off mid-write and the client reads a broken connection instead of a model that
	// ran out of time. The sweep's own budget answers to the job and is deliberately longer.
	if cfg.RFQ.InlinePipelineTimeout >= cfg.Server.WriteTimeout {
		t.Errorf("RFQ.InlinePipelineTimeout = %v, want it below Server.WriteTimeout %v",
			cfg.RFQ.InlinePipelineTimeout, cfg.Server.WriteTimeout)
	}
	if cfg.Mail.Provider != MailProviderConsole {
		t.Errorf("Mail.Provider = %q, want %q", cfg.Mail.Provider, MailProviderConsole)
	}
	// A transport that reaches nobody still needs an address to sign messages with, so the
	// console default must not leave one missing.
	if cfg.Mail.FromAddress == "" {
		t.Error("Mail.FromAddress is empty under the console provider, want a default")
	}
	if cfg.Auth.PasswordResetTTL != time.Hour {
		t.Errorf("Auth.PasswordResetTTL = %v, want 1h", cfg.Auth.PasswordResetTTL)
	}
	if cfg.Auth.InviteTTL != 168*time.Hour {
		t.Errorf("Auth.InviteTTL = %v, want 168h", cfg.Auth.InviteTTL)
	}
	// The requirement has to arrive off, or a fresh environment locks everyone out.
	if cfg.Auth.RequireVerifiedEmail {
		t.Error("Auth.RequireVerifiedEmail = true, want false by default")
	}
	if cfg.RateLimit.AI != 10 {
		t.Errorf("RateLimit.AI = %d, want 10", cfg.RateLimit.AI)
	}
	if cfg.RateLimit.ContactVerification != 5 || cfg.RateLimit.Profile != 10 {
		t.Errorf("RateLimit.ContactVerification, Profile = %d, %d, want 5, 10", cfg.RateLimit.ContactVerification, cfg.RateLimit.Profile)
	}
	if !cfg.RateLimit.Enabled {
		t.Error("RateLimit.Enabled = false, want true by default")
	}
	if cfg.RateLimit.TrustedProxyHops != 0 {
		t.Errorf("RateLimit.TrustedProxyHops = %d, want 0: nothing is in front by default",
			cfg.RateLimit.TrustedProxyHops)
	}
	// An over-fetch factor of one would ask for exactly what the caller wants, which the
	// branch filter then cuts into, and one probe recalls too little to make up for it.
	if cfg.Catalog.SearchOverFetchFactor < 2 {
		t.Errorf("Catalog.SearchOverFetchFactor = %d, want more than 1 by default",
			cfg.Catalog.SearchOverFetchFactor)
	}
	if cfg.Catalog.SearchProbes < 2 {
		t.Errorf("Catalog.SearchProbes = %d, want more than the database's own 1",
			cfg.Catalog.SearchProbes)
	}
	if cfg.Catalog.SearchTopK != 10 {
		t.Errorf("Catalog.SearchTopK = %d, want 10", cfg.Catalog.SearchTopK)
	}
	// A ceiling below the first fetch would make the widening shrink instead of grow.
	if cfg.Catalog.SearchMaxFetch < cfg.Catalog.SearchTopK*cfg.Catalog.SearchOverFetchFactor {
		t.Errorf("Catalog.SearchMaxFetch = %d, want at least the first fetch width",
			cfg.Catalog.SearchMaxFetch)
	}
	if cfg.Catalog.SearchRRFK != 60 {
		t.Errorf("Catalog.SearchRRFK = %d, want 60", cfg.Catalog.SearchRRFK)
	}
	if cfg.Catalog.EmbeddingBatchSize != 200 {
		t.Errorf("Catalog.EmbeddingBatchSize = %d, want 200", cfg.Catalog.EmbeddingBatchSize)
	}
	// Pinned exactly, because .env.example and the catalog documentation both quote these and
	// nothing else would notice them drifting apart. They are the calibration the benchmark over a
	// real 879-product catalog settled on, so moving one is a measurement, not a preference.
	for _, tc := range []struct {
		name string
		got  int
		want int
	}{
		{"Catalog.MatchMinConfidencePercent", cfg.Catalog.MatchMinConfidencePercent, 55},
		{"Catalog.MatchAmbiguityMarginPercent", cfg.Catalog.MatchAmbiguityMarginPercent, 5},
		{"Catalog.MatchCoverageWeightPercent", cfg.Catalog.MatchCoverageWeightPercent, 75},
		{"Catalog.MatchSimilarityFloorPercent", cfg.Catalog.MatchSimilarityFloorPercent, 25},
		{"Catalog.MatchSimilarityCeilingPercent", cfg.Catalog.MatchSimilarityCeilingPercent, 90},
		{"Catalog.MatchHighConfidencePercent", cfg.Catalog.MatchHighConfidencePercent, 80},
		{"Catalog.MatchReviewFloorPercent", cfg.Catalog.MatchReviewFloorPercent, 40},
		{"Catalog.MatchReviewMaxLines", cfg.Catalog.MatchReviewMaxLines, 0},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
	// A line whose words a product's name carries in full has to match it out of the box, however
	// far its vector sits: the coverage share alone must clear the floor.
	if cfg.Catalog.MatchCoverageWeightPercent < cfg.Catalog.MatchMinConfidencePercent {
		t.Errorf("Catalog.MatchCoverageWeightPercent = %d, want at least the floor of %d",
			cfg.Catalog.MatchCoverageWeightPercent, cfg.Catalog.MatchMinConfidencePercent)
	}
	// The review settles only lines the floor already refused, so its own floor sits under it.
	if cfg.Catalog.MatchReviewFloorPercent >= cfg.Catalog.MatchMinConfidencePercent {
		t.Errorf("Catalog.MatchReviewFloorPercent = %d, want it under the floor of %d",
			cfg.Catalog.MatchReviewFloorPercent, cfg.Catalog.MatchMinConfidencePercent)
	}
	// At zero every leading candidate is decided, whatever sits behind it.
	if cfg.Catalog.MatchAmbiguityMarginPercent < 1 {
		t.Errorf("Catalog.MatchAmbiguityMarginPercent = %d, want a margin by default",
			cfg.Catalog.MatchAmbiguityMarginPercent)
	}
	if cfg.Job.Timeout != 30*time.Minute {
		t.Errorf("Job.Timeout = %v, want 30m", cfg.Job.Timeout)
	}
	if cfg.WhatsApp.GraphAPIVersion != "v25.0" || cfg.WhatsApp.RequestTimeout != 10*time.Second ||
		cfg.WhatsApp.WebhookMaxBytes != 1*1024*1024 {
		t.Errorf("WhatsApp = %+v, want v25.0/10s/1MiB", cfg.WhatsApp)
	}
	if cfg.ARCA.Environment != ARCAEnvironmentHomologation ||
		!cfg.ARCA.ReceiverIDThreshold.Equal(decimal.RequireFromString("10000000")) {
		t.Errorf("ARCA = %s/%s, want homologation/10000000", cfg.ARCA.Environment, cfg.ARCA.ReceiverIDThreshold)
	}
	if cfg.IsProduction() {
		t.Error("IsProduction() = true, want false")
	}
}

func TestLoad_GmailRequiresCompleteCredentialsAndAnEncryptionKey(t *testing.T) {
	env := minimalEnv()
	env["GMAIL_OAUTH_CLIENT_ID"] = "client"
	setEnv(t, env)
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "GMAIL_OAUTH_CLIENT_SECRET") ||
		!strings.Contains(err.Error(), "GMAIL_OAUTH_REDIRECT_URL") {
		t.Fatalf("incomplete Gmail configuration error = %v", err)
	}
	env["GMAIL_OAUTH_CLIENT_SECRET"] = "secret"
	env["GMAIL_OAUTH_REDIRECT_URL"] = "https://api.example.test/v1/public/gmail/callback"
	setEnv(t, env)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "CHANNEL_CONFIG_ENCRYPTION_KEY") {
		t.Fatalf("missing Gmail encryption key error = %v", err)
	}
}

func TestLoad_GmailSettingsAreDistinct(t *testing.T) {
	env := minimalEnv()
	env["GMAIL_OAUTH_CLIENT_ID"] = "client"
	env["GMAIL_OAUTH_CLIENT_SECRET"] = "secret"
	env["GMAIL_OAUTH_REDIRECT_URL"] = "https://api.example.test/v1/public/gmail/callback"
	env["CHANNEL_CONFIG_ENCRYPTION_KEY"] = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	env["GMAIL_REQUEST_TIMEOUT_SECONDS"] = "15"
	env["GMAIL_POLL_INTERVAL_SECONDS"] = "35"
	env["GMAIL_OAUTH_STATE_TTL_MINUTES"] = "7"
	env["GMAIL_MAX_RAW_BYTES"] = "2000"
	env["GMAIL_MAX_JSON_BYTES"] = "4000"
	env["GMAIL_MAX_MIME_PARTS"] = "30"
	env["GMAIL_SIGNATURE_IMAGE_MAX_BYTES"] = "9000"
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Gmail.Enabled() || cfg.Gmail.RequestTimeout != 15*time.Second ||
		cfg.Gmail.PollInterval != 35*time.Second || cfg.Gmail.StateTTL != 7*time.Minute ||
		cfg.Gmail.MaxRawBytes != 2000 || cfg.Gmail.MaxJSONBytes != 4000 || cfg.Gmail.MaxParts != 30 ||
		cfg.Gmail.SignatureImageMaxBytes != 9000 {
		t.Fatalf("Gmail configuration = %+v", cfg.Gmail)
	}
}

func TestLoad_ARCAInvoicingKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["ARCA_ENVIRONMENT"] = "production"
	env["INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT"] = "12500000.50"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ARCA.Environment != ARCAEnvironmentProduction ||
		!cfg.ARCA.ReceiverIDThreshold.Equal(decimal.RequireFromString("12500000.50")) {
		t.Errorf("ARCA = %s/%s, want production/12500000.50", cfg.ARCA.Environment, cfg.ARCA.ReceiverIDThreshold)
	}
}

// The suffix on a duration key carries its unit, so the env file holds plain numbers.
// TestLoad_RFQKeysLandOnTheirOwnFields reads three distinct values, because three sibling keys
// mapped onto three sibling fields is the copy-paste the compiler cannot see: swapping two of them
// builds, vets clean, and every default pin still passes.
func TestLoad_RFQKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["RFQ_MAX_TEXT_CHARACTERS"] = "1234"
	env["RFQ_MAX_ITEMS"] = "77"
	env["RFQ_MAX_SPREADSHEET_ROWS"] = "321"
	env["RFQ_PIPELINE_TIMEOUT_SECONDS"] = "9"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.RFQ.MaxTextCharacters != 1234 {
		t.Errorf("RFQ.MaxTextCharacters = %d, want 1234", cfg.RFQ.MaxTextCharacters)
	}
	if cfg.RFQ.MaxItems != 77 {
		t.Errorf("RFQ.MaxItems = %d, want 77", cfg.RFQ.MaxItems)
	}
	if cfg.RFQ.MaxSpreadsheetRows != 321 {
		t.Errorf("RFQ.MaxSpreadsheetRows = %d, want 321", cfg.RFQ.MaxSpreadsheetRows)
	}
	if cfg.RFQ.PipelineTimeout != 9*time.Second {
		t.Errorf("RFQ.PipelineTimeout = %v, want 9s", cfg.RFQ.PipelineTimeout)
	}
}

// Automatic quotation is off unless the environment turns it on (decision 96).
func TestLoad_AutoQuoteIsOffUnlessEnabled(t *testing.T) {
	setEnv(t, minimalEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.RFQ.AutoQuoteEnabled {
		t.Error("RFQ.AutoQuoteEnabled = true with the key unset, want false")
	}

	env := minimalEnv()
	env["RFQ_AUTO_QUOTE_ENABLED"] = "true"
	setEnv(t, env)
	if cfg, err = Load(); err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if !cfg.RFQ.AutoQuoteEnabled {
		t.Error("RFQ.AutoQuoteEnabled = false with RFQ_AUTO_QUOTE_ENABLED=true, want true")
	}
}

func TestLoad_IntakeWindowDefaultsAndRefusesACapBelowTheIdle(t *testing.T) {
	setEnv(t, minimalEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.RFQ.IntakeWindowIdle != 90*time.Second || cfg.RFQ.IntakeWindowMax != 300*time.Second {
		t.Errorf("intake window = %v / %v, want 1m30s / 5m0s", cfg.RFQ.IntakeWindowIdle,
			cfg.RFQ.IntakeWindowMax)
	}

	env := minimalEnv()
	env["RFQ_INTAKE_WINDOW_IDLE_SECONDS"] = "120"
	env["RFQ_INTAKE_WINDOW_MAX_SECONDS"] = "60"
	setEnv(t, env)
	if _, err := Load(); err == nil ||
		!strings.Contains(err.Error(), "RFQ_INTAKE_WINDOW_MAX_SECONDS must be at least") {
		t.Errorf("Load() = %v, want the cap refused", err)
	}
}

func TestLoad_WhatsAppKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["WHATSAPP_APP_SECRET"] = "app-secret"
	env["WHATSAPP_GRAPH_API_VERSION"] = "v26.1"
	env["WHATSAPP_REQUEST_TIMEOUT_SECONDS"] = "13"
	env["WHATSAPP_WEBHOOK_MAX_BYTES"] = "262144"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.WhatsApp.AppSecret != "app-secret" || cfg.WhatsApp.GraphAPIVersion != "v26.1" ||
		cfg.WhatsApp.RequestTimeout != 13*time.Second || cfg.WhatsApp.WebhookMaxBytes != 262144 {
		t.Errorf("WhatsApp = %+v, want app-secret/v26.1/13s/262144", cfg.WhatsApp)
	}
}

/*
 * A batch of orders costs a model call each, so a full batch can run for the batch size times the
 * pipeline budget. Past the reclaim window the run's own claims expire while it still holds them
 * and the next firing extracts the same orders again, paying twice and writing two drafts.
 * Nothing at runtime would report that, so startup refuses the combination.
 */
func TestLoad_RejectsAnAttachmentBatchThatOutlastsItsClaim(t *testing.T) {
	env := minimalEnv()
	env["ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE"] = "10"
	env["RFQ_PIPELINE_TIMEOUT_SECONDS"] = "165"
	env["ATTACHMENT_EXTRACTION_RECLAIM_MINUTES"] = "15"
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil, want the batch refused for outlasting its own claim")
	}
	if !strings.Contains(err.Error(), "ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE") {
		t.Errorf("error = %v, want it to name the key that has to give way", err)
	}
}

// The same three keys in a combination that fits must load, or the check above is just a ban.
func TestLoad_AcceptsAnAttachmentBatchThatFitsItsClaim(t *testing.T) {
	env := minimalEnv()
	env["ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE"] = "5"
	env["RFQ_PIPELINE_TIMEOUT_SECONDS"] = "165"
	env["ATTACHMENT_EXTRACTION_RECLAIM_MINUTES"] = "15"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Attachment.ExtractionRFQBatchSize != 5 {
		t.Errorf("Attachment.ExtractionRFQBatchSize = %d, want 5",
			cfg.Attachment.ExtractionRFQBatchSize)
	}
}

/*
 * The whole chain in one assertion, on the DEFAULTS, because the defaults are what a deployment
 * that sets none of these runs on: the inline pass has to finish before this server's own write
 * deadline, which has to fire before the platform in front gives up on us.
 *
 * The sweep's budget is deliberately NOT in that chain — nothing is waiting on a response there.
 */
func TestLoad_DefaultTimeoutsFitInsideTheEdge(t *testing.T) {
	setEnv(t, minimalEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if !(cfg.RFQ.InlinePipelineTimeout < cfg.Server.WriteTimeout) {
		t.Errorf("inline pipeline %s is not below the write budget %s",
			cfg.RFQ.InlinePipelineTimeout, cfg.Server.WriteTimeout)
	}
	if !(cfg.Server.WriteTimeout < cfg.Server.EdgeTimeout) {
		t.Errorf("write budget %s is not below the edge %s", cfg.Server.WriteTimeout,
			cfg.Server.EdgeTimeout)
	}
	if cfg.RFQ.PipelineTimeout <= cfg.RFQ.InlinePipelineTimeout {
		t.Errorf("sweep budget %s is not longer than the inline one %s — splitting them is the "+
			"point", cfg.RFQ.PipelineTimeout, cfg.RFQ.InlinePipelineTimeout)
	}
}

/*
 * A write budget above the edge never fires: the platform severs the connection first, so the
 * caller reads a broken connection instead of an answer AND the handler is cancelled mid-flight,
 * which takes the code that records the failure with it. Nothing at runtime reports that, and it
 * cannot happen locally, where nothing is in front of the server.
 */
func TestLoad_RejectsAWriteBudgetTheEdgeWouldCutFirst(t *testing.T) {
	env := minimalEnv()
	env["SERVER_WRITE_TIMEOUT_SECONDS"] = "180"
	env["SERVER_EDGE_TIMEOUT_SECONDS"] = "100"
	env["RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS"] = "75"
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil, want the write budget refused for outlasting the edge")
	}
	if !strings.Contains(err.Error(), "SERVER_EDGE_TIMEOUT_SECONDS") {
		t.Errorf("error = %v, want it to name the ceiling being exceeded", err)
	}
}

// Nothing in front is the local case, and a bare container is a real deployment shape, so zero
// turns the check off rather than being refused as nonsense.
func TestLoad_AnEdgeOfZeroMeansNothingIsInFront(t *testing.T) {
	env := minimalEnv()
	env["SERVER_WRITE_TIMEOUT_SECONDS"] = "600"
	env["SERVER_EDGE_TIMEOUT_SECONDS"] = "0"
	env["RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS"] = "75"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error with no edge in front", err)
	}
	if cfg.Server.EdgeTimeout != 0 {
		t.Errorf("Server.EdgeTimeout = %v, want zero", cfg.Server.EdgeTimeout)
	}
}

// The sweep's budget answers to the job, not to a request, so it may exceed the write budget that
// bounds a handler. Checking it against the response budget would cut it short for no reason.
func TestLoad_TheSweepBudgetMayExceedTheResponseBudget(t *testing.T) {
	env := minimalEnv()
	env["RFQ_PIPELINE_TIMEOUT_SECONDS"] = "165"
	env["RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS"] = "75"
	env["SERVER_WRITE_TIMEOUT_SECONDS"] = "90"
	env["SERVER_EDGE_TIMEOUT_SECONDS"] = "100"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want the sweep budget accepted above the write budget", err)
	}
	if cfg.RFQ.PipelineTimeout != 165*time.Second {
		t.Errorf("RFQ.PipelineTimeout = %v, want 165s", cfg.RFQ.PipelineTimeout)
	}
	if cfg.RFQ.InlinePipelineTimeout != 75*time.Second {
		t.Errorf("RFQ.InlinePipelineTimeout = %v, want 75s", cfg.RFQ.InlinePipelineTimeout)
	}
}

// The defaults are what a deployment that sets neither key runs on, and the docs quote them.
func TestLoad_QuoteArchiveDefaults(t *testing.T) {
	setEnv(t, minimalEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.QuoteArchive.InactiveAfter != 30*24*time.Hour || cfg.QuoteArchive.ClosedAfter != 30*24*time.Hour ||
		cfg.QuoteArchive.ExpiredSentAfter != 7*24*time.Hour || cfg.QuoteArchive.BatchSize != 100 {
		t.Errorf("QuoteArchive = %+v, want 720h/720h/168h/100", cfg.QuoteArchive)
	}
}

func TestLoad_QuoteArchiveKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS"] = "45"
	env["QUOTE_AUTO_ARCHIVE_CLOSED_DAYS"] = "12"
	env["QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS"] = "11"
	env["QUOTE_AUTO_ARCHIVE_BATCH_SIZE"] = "7"
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.QuoteArchive.InactiveAfter != 45*24*time.Hour || cfg.QuoteArchive.ClosedAfter != 12*24*time.Hour ||
		cfg.QuoteArchive.ExpiredSentAfter != 11*24*time.Hour || cfg.QuoteArchive.BatchSize != 7 {
		t.Errorf("QuoteArchive = %+v, want 1080h/288h/264h/7", cfg.QuoteArchive)
	}
}

func TestLoad_QuoteFollowupDefaults(t *testing.T) {
	setEnv(t, minimalEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.QuoteFollowup.SellerIdleAfter != 3*24*time.Hour ||
		cfg.QuoteFollowup.CustomerSilentAfter != 3*24*time.Hour || cfg.QuoteFollowup.BatchSize != 100 {
		t.Errorf("QuoteFollowup = %+v, want 72h/72h/100", cfg.QuoteFollowup)
	}
}

func TestLoad_QuoteFollowupKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["QUOTE_FOLLOWUP_SELLER_IDLE_DAYS"] = "2"
	env["QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS"] = "5"
	env["QUOTE_FOLLOWUP_BATCH_SIZE"] = "9"
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.QuoteFollowup.SellerIdleAfter != 2*24*time.Hour ||
		cfg.QuoteFollowup.CustomerSilentAfter != 5*24*time.Hour || cfg.QuoteFollowup.BatchSize != 9 {
		t.Errorf("QuoteFollowup = %+v, want 48h/120h/9", cfg.QuoteFollowup)
	}
}

func TestLoad_QuoteCorrectionKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["QUOTE_CORRECTION_SIMILARITY_PERCENT"] = "81"
	env["QUOTE_CORRECTION_MAX_PATTERNS_PER_ACCOUNT"] = "901"
	env["QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES"] = "4"
	env["QUOTE_CORRECTION_PROCESSING_BATCH_SIZE"] = "73"
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.QuoteCorrection.SimilarityPercent != 81 ||
		cfg.QuoteCorrection.MaxPatternsPerAccount != 901 ||
		cfg.QuoteCorrection.MaxInterpretationExamples != 4 ||
		cfg.QuoteCorrection.ProcessingBatchSize != 73 {
		t.Errorf("QuoteCorrection = %+v, want 81/901/4/73", cfg.QuoteCorrection)
	}
}

// Examples are a switch: zero turns them off, and only a negative count is a mistake.
func TestLoad_InterpretationExamplesCanBeTurnedOff(t *testing.T) {
	env := minimalEnv()
	env["QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES"] = "0"
	setEnv(t, env)
	if cfg, err := Load(); err != nil || cfg.QuoteCorrection.MaxInterpretationExamples != 0 {
		t.Fatalf("Load() = %v, want zero examples accepted", err)
	}

	env["QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES"] = "-1"
	setEnv(t, env)
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(),
		"QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES must be zero or more") {
		t.Errorf("Load() = %v, want a negative count refused", err)
	}
}

func TestLoad_QuoteLogoKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["QUOTE_LOGO_FETCH_TIMEOUT_SECONDS"] = "7"
	env["QUOTE_LOGO_MAX_SIZE_BYTES"] = "123456"
	env["QUOTE_LOGO_MAX_PIXELS"] = "7654321"
	env["QUOTE_LOGO_MAX_REDIRECTS"] = "2"
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.QuoteLogo.FetchTimeout != 7*time.Second || cfg.QuoteLogo.MaxSizeBytes != 123456 ||
		cfg.QuoteLogo.MaxPixels != 7654321 || cfg.QuoteLogo.MaxRedirects != 2 {
		t.Errorf("QuoteLogo = %+v, want 7s/123456/7654321/2", cfg.QuoteLogo)
	}
}

func TestLoad_DurationUnitsComeFromKeySuffix(t *testing.T) {
	env := minimalEnv()
	env["AUTH_ACCESS_TTL_MINUTES"] = "5"
	env["AUTH_REFRESH_TTL_HOURS"] = "2"
	env["AUTH_REFRESH_REMEMBER_DAYS"] = "7"
	env["DB_CONNECT_TIMEOUT_SECONDS"] = "3"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}

	cases := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{"AccessTTL", cfg.Auth.AccessTTL, 5 * time.Minute},
		{"RefreshTTL", cfg.Auth.RefreshTTL, 2 * time.Hour},
		{"RefreshRememberTTL", cfg.Auth.RefreshRememberTTL, 7 * 24 * time.Hour},
		{"ConnectTimeout", cfg.Database.ConnectTimeout, 3 * time.Second},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
}

// Open by default so a local checkout registers as it always has; production closes it.
func TestLoad_SignupDefaults(t *testing.T) {
	setEnv(t, minimalEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if !cfg.Signup.Enabled || cfg.Signup.InviteTTL != 14*24*time.Hour {
		t.Errorf("Signup = %+v, want enabled with a 336h invite", cfg.Signup)
	}
}

func TestLoad_SignupKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["SIGNUP_ENABLED"] = "false"
	env["SIGNUP_INVITE_TTL_DAYS"] = "3"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Signup.Enabled || cfg.Signup.InviteTTL != 3*24*time.Hour {
		t.Errorf("Signup = %+v, want closed with a 72h invite", cfg.Signup)
	}
}

func TestLoad_Invalid(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(map[string]string)
		wantSub string
	}{
		{
			name:    "unknown arca environment",
			mutate:  func(e map[string]string) { e["ARCA_ENVIRONMENT"] = "prod" },
			wantSub: "ARCA_ENVIRONMENT must be",
		},
		{
			name:    "non-positive receiver id threshold",
			mutate:  func(e map[string]string) { e["INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT"] = "0" },
			wantSub: "INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT must be a positive amount",
		},
		{
			name:    "unparseable receiver id threshold",
			mutate:  func(e map[string]string) { e["INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT"] = "10.000.000" },
			wantSub: "INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT must be a positive amount",
		},
		{
			name:    "non-positive signup invite ttl",
			mutate:  func(e map[string]string) { e["SIGNUP_INVITE_TTL_DAYS"] = "0" },
			wantSub: "SIGNUP_INVITE_TTL_DAYS must be greater than zero",
		},
		{
			name:    "missing app url",
			mutate:  func(e map[string]string) { delete(e, "DATABASE_URL") },
			wantSub: "DATABASE_URL is required",
		},
		{
			name:    "missing admin url",
			mutate:  func(e map[string]string) { delete(e, "DATABASE_ADMIN_URL") },
			wantSub: "DATABASE_ADMIN_URL is required",
		},
		{
			name:    "short jwt secret",
			mutate:  func(e map[string]string) { e["AUTH_JWT_SECRET"] = "too-short" },
			wantSub: "AUTH_JWT_SECRET must be at least 32 characters",
		},
		{
			name:    "unknown environment",
			mutate:  func(e map[string]string) { e["ENV"] = "staging" },
			wantSub: "ENV must be",
		},
		{
			name:    "non-numeric int",
			mutate:  func(e map[string]string) { e["DB_MAX_CONNS"] = "ten" },
			wantSub: "DB_MAX_CONNS must be an integer",
		},
		{
			name:    "min conns above max",
			mutate:  func(e map[string]string) { e["DB_MIN_CONNS"] = "50" },
			wantSub: "DB_MIN_CONNS (50) exceeds DB_MAX_CONNS (10)",
		},
		{
			// The request pool must not run as the owner in production: it would bypass
			// every row level security policy without any visible symptom.
			name: "production reuses the owner url for requests",
			mutate: func(e map[string]string) {
				e["ENV"] = "production"
				e["DATABASE_URL"] = e["DATABASE_ADMIN_URL"]
			},
			wantSub: "DATABASE_URL must differ from DATABASE_ADMIN_URL in production",
		},
		{
			name:    "unknown mail provider",
			mutate:  func(e map[string]string) { e["MAIL_PROVIDER"] = "carrier-pigeon" },
			wantSub: `MAIL_PROVIDER must be "console" or "smtp"`,
		},
		{
			// A real transport with no sender and no credentials has to fail at startup, not
			// on the first message nobody receives.
			name:    "real provider without credentials",
			mutate:  func(e map[string]string) { e["MAIL_PROVIDER"] = "smtp" },
			wantSub: "MAIL_SMTP_PASSWORD is required when MAIL_PROVIDER is smtp",
		},
		{
			name: "real provider without a sender",
			mutate: func(e map[string]string) {
				e["MAIL_PROVIDER"] = "smtp"
				e["MAIL_SMTP_HOST"] = "smtp.example"
				e["MAIL_SMTP_USERNAME"] = "coti"
				e["MAIL_SMTP_PASSWORD"] = "secret"
			},
			wantSub: "MAIL_FROM_ADDRESS is required when MAIL_PROVIDER is smtp",
		},
		{
			name:    "backoffice url with no scheme",
			mutate:  func(e map[string]string) { e["WEB_BACKOFFICE_URL"] = "backoffice.example" },
			wantSub: "WEB_BACKOFFICE_URL must be an absolute URL",
		},
		{
			// Demanding a confirmed address while the only transport writes to a log would
			// lock every user out of an environment nobody can receive mail in.
			name:    "verification required with the console transport",
			mutate:  func(e map[string]string) { e["AUTH_REQUIRE_VERIFIED_EMAIL"] = "true" },
			wantSub: "AUTH_REQUIRE_VERIFIED_EMAIL needs a mail provider that delivers",
		},
		{
			// A per-route allowance above the global one can never bite, so it reads as
			// protection that is not there.
			name:    "route allowance above the global one",
			mutate:  func(e map[string]string) { e["RATE_LIMIT_CREDENTIALS_MAX"] = "9999" },
			wantSub: "RATE_LIMIT_CREDENTIALS_MAX (9999) exceeds RATE_LIMIT_GLOBAL_MAX",
		},
		{
			// It is counted across callers, so unlike the per-route allowances it is not
			// compared against the global one — only refused when it cannot bite at all.
			name:    "per-address mail allowance of zero",
			mutate:  func(e map[string]string) { e["RATE_LIMIT_MAIL_PER_ADDRESS_MAX"] = "0" },
			wantSub: "RATE_LIMIT_MAIL_PER_ADDRESS_MAX must be at least 1",
		},
		{
			name:    "negative proxy hops",
			mutate:  func(e map[string]string) { e["RATE_LIMIT_TRUSTED_PROXY_HOPS"] = "-1" },
			wantSub: "RATE_LIMIT_TRUSTED_PROXY_HOPS cannot be negative",
		},
		{
			name:    "non-boolean flag",
			mutate:  func(e map[string]string) { e["AUTH_REQUIRE_VERIFIED_EMAIL"] = "yes-please" },
			wantSub: `AUTH_REQUIRE_VERIFIED_EMAIL must be true or false, got "yes-please"`,
		},
		{
			name:    "password reset ttl of zero",
			mutate:  func(e map[string]string) { e["AUTH_PASSWORD_RESET_TTL_MINUTES"] = "0" },
			wantSub: "AUTH_PASSWORD_RESET_TTL_MINUTES must be greater than zero",
		},
		{
			name:    "invite ttl of zero",
			mutate:  func(e map[string]string) { e["AUTH_INVITE_TTL_HOURS"] = "0" },
			wantSub: "AUTH_INVITE_TTL_HOURS must be greater than zero",
		},
		{
			// A run bounded at nothing holds its lock until the process is killed, and every
			// later firing then does nothing while it waits.
			name:    "a scheduled run bounded at nothing",
			mutate:  func(e map[string]string) { e["JOB_TIMEOUT_MINUTES"] = "0" },
			wantSub: "JOB_TIMEOUT_MINUTES must be greater than zero",
		},
		{
			name:    "channel health counted over no time at all",
			mutate:  func(e map[string]string) { e["CHANNEL_HEALTH_WINDOW_DAYS"] = "0" },
			wantSub: "CHANNEL_HEALTH_WINDOW_DAYS must be greater than zero",
		},
		{
			name:    "a quote archived the moment it stops moving",
			mutate:  func(e map[string]string) { e["QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS"] = "0" },
			wantSub: "QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS must be greater than zero",
		},
		{
			name:    "negative expired offer archive days",
			mutate:  func(e map[string]string) { e["QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS"] = "-1" },
			wantSub: "QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS must be zero or greater",
		},
		{
			name:    "a closed sale archived the moment it closes",
			mutate:  func(e map[string]string) { e["QUOTE_AUTO_ARCHIVE_CLOSED_DAYS"] = "0" },
			wantSub: "QUOTE_AUTO_ARCHIVE_CLOSED_DAYS must be greater than zero",
		},
		{
			name:    "an archive sweep that takes nothing per batch",
			mutate:  func(e map[string]string) { e["QUOTE_AUTO_ARCHIVE_BATCH_SIZE"] = "0" },
			wantSub: "QUOTE_AUTO_ARCHIVE_BATCH_SIZE must be greater than zero",
		},
		{
			name:    "a quote flagged the moment the seller stops moving it",
			mutate:  func(e map[string]string) { e["QUOTE_FOLLOWUP_SELLER_IDLE_DAYS"] = "0" },
			wantSub: "QUOTE_FOLLOWUP_SELLER_IDLE_DAYS must be greater than zero",
		},
		{
			name:    "a sent quote flagged the moment it is sent",
			mutate:  func(e map[string]string) { e["QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS"] = "0" },
			wantSub: "QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS must be greater than zero",
		},
		{
			// The archive sweep would put the quote away before anyone was asked to chase it.
			name: "a seller's stall flagged no earlier than it is archived",
			mutate: func(e map[string]string) {
				e["QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS"] = "10"
				e["QUOTE_FOLLOWUP_SELLER_IDLE_DAYS"] = "10"
			},
			wantSub: "QUOTE_FOLLOWUP_SELLER_IDLE_DAYS must be less than QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS",
		},
		{
			name: "a client's silence flagged no earlier than it is archived",
			mutate: func(e map[string]string) {
				e["QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS"] = "10"
				e["QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS"] = "10"
			},
			wantSub: "QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS must be less than QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS",
		},
		{
			name:    "a follow-up sweep that takes nothing per batch",
			mutate:  func(e map[string]string) { e["QUOTE_FOLLOWUP_BATCH_SIZE"] = "0" },
			wantSub: "QUOTE_FOLLOWUP_BATCH_SIZE must be greater than zero",
		},
		{
			// An allowance above the global one can never bite, so it reads as a cost bound that
			// is not there.
			name:    "an AI allowance wider than the global one",
			mutate:  func(e map[string]string) { e["RATE_LIMIT_AI_MAX"] = "301" },
			wantSub: "RATE_LIMIT_AI_MAX (301) exceeds RATE_LIMIT_GLOBAL_MAX",
		},
		{
			name:    "a contact verification allowance of nothing",
			mutate:  func(e map[string]string) { e["RATE_LIMIT_CONTACT_VERIFICATION_MAX"] = "0" },
			wantSub: "RATE_LIMIT_CONTACT_VERIFICATION_MAX must be at least 1",
		},
		{
			name:    "a profile allowance wider than the global one",
			mutate:  func(e map[string]string) { e["RATE_LIMIT_PROFILE_MAX"] = "301" },
			wantSub: "RATE_LIMIT_PROFILE_MAX (301) exceeds RATE_LIMIT_GLOBAL_MAX",
		},
		{
			name:    "an order bounded at nothing",
			mutate:  func(e map[string]string) { e["RFQ_MAX_TEXT_CHARACTERS"] = "0" },
			wantSub: "RFQ_MAX_TEXT_CHARACTERS must be greater than zero",
		},
		{
			name:    "no line allowed per order",
			mutate:  func(e map[string]string) { e["RFQ_MAX_ITEMS"] = "0" },
			wantSub: "RFQ_MAX_ITEMS must be greater than zero",
		},
		{
			name:    "a pipeline bounded at nothing",
			mutate:  func(e map[string]string) { e["RFQ_PIPELINE_TIMEOUT_SECONDS"] = "0" },
			wantSub: "RFQ_PIPELINE_TIMEOUT_SECONDS must be greater than zero",
		},
		{
			name:    "a report period bounded at nothing",
			mutate:  func(e map[string]string) { e["REPORTS_MAX_RANGE_DAYS"] = "0" },
			wantSub: "REPORTS_MAX_RANGE_DAYS must be greater than zero",
		},
		{
			name:    "a report period past the configured ceiling",
			mutate:  func(e map[string]string) { e["REPORTS_MAX_RANGE_DAYS"] = "3661" },
			wantSub: "REPORTS_MAX_RANGE_DAYS must not exceed 3660",
		},
		{
			// Allowed to outlast the response budget, the pipeline's answer is cut off while it
			// is being written, which reaches the client as a broken connection.
			name: "a pipeline allowed to outlast the response budget",
			mutate: func(e map[string]string) {
				e["RFQ_PIPELINE_TIMEOUT_SECONDS"] = "30"
				e["SERVER_WRITE_TIMEOUT_SECONDS"] = "30"
			},
			wantSub: "must be below SERVER_WRITE_TIMEOUT_SECONDS",
		},
		{
			name:    "catalog import size of zero",
			mutate:  func(e map[string]string) { e["CATALOG_IMPORT_MAX_BYTES"] = "0" },
			wantSub: "CATALOG_IMPORT_MAX_BYTES must be greater than zero",
		},
		{
			name:    "no search results asked for",
			mutate:  func(e map[string]string) { e["CATALOG_SEARCH_TOP_K"] = "0" },
			wantSub: "CATALOG_SEARCH_TOP_K must be at least 2",
		},
		{
			// One candidate never has a runner-up, so matching could never call a line
			// ambiguous and every line above the floor would read as decided.
			name:    "a single search result, leaving matching no runner-up",
			mutate:  func(e map[string]string) { e["CATALOG_SEARCH_TOP_K"] = "1" },
			wantSub: "CATALOG_SEARCH_TOP_K must be at least 2",
		},
		{
			// Below one the search would ask the database for fewer rows than the caller wants.
			name:    "an over-fetch factor that shrinks the fetch",
			mutate:  func(e map[string]string) { e["CATALOG_SEARCH_OVER_FETCH_FACTOR"] = "0" },
			wantSub: "CATALOG_SEARCH_OVER_FETCH_FACTOR must be at least 1",
		},
		{
			name:    "a fetch ceiling of nothing",
			mutate:  func(e map[string]string) { e["CATALOG_SEARCH_MAX_FETCH"] = "0" },
			wantSub: "CATALOG_SEARCH_MAX_FETCH must be at least 1",
		},
		{
			name:    "no index partitions visited",
			mutate:  func(e map[string]string) { e["CATALOG_SEARCH_IVFFLAT_PROBES"] = "0" },
			wantSub: "CATALOG_SEARCH_IVFFLAT_PROBES must be at least 1",
		},
		{
			name:    "an embedding batch of nothing",
			mutate:  func(e map[string]string) { e["CATALOG_EMBEDDING_BATCH_SIZE"] = "0" },
			wantSub: "CATALOG_EMBEDDING_BATCH_SIZE must be at least 1",
		},
		{
			// The similarity these are compared against never exceeds 1, so a threshold past
			// 100 would flag every line NO_MATCH with nothing in the logs to say why.
			name:    "a confidence floor no candidate could reach",
			mutate:  func(e map[string]string) { e["CATALOG_MATCH_MIN_CONFIDENCE_PERCENT"] = "101" },
			wantSub: "CATALOG_MATCH_MIN_CONFIDENCE_PERCENT must be between 0 and 100",
		},
		{
			name:    "a negative ambiguity margin",
			mutate:  func(e map[string]string) { e["CATALOG_MATCH_AMBIGUITY_MARGIN_PERCENT"] = "-1" },
			wantSub: "CATALOG_MATCH_AMBIGUITY_MARGIN_PERCENT must be between 0 and 100",
		},
		{
			name: "a coverage weight off the scale",
			mutate: func(e map[string]string) {
				e["CATALOG_MATCH_COVERAGE_WEIGHT_PERCENT"] = "140"
			},
			wantSub: "CATALOG_MATCH_COVERAGE_WEIGHT_PERCENT must be between 0 and 100",
		},
		{
			// Calibration divides by the band's width, so an empty or inverted band has no scale.
			name: "a similarity band with no width",
			mutate: func(e map[string]string) {
				e["CATALOG_MATCH_SIMILARITY_FLOOR_PERCENT"] = "90"
				e["CATALOG_MATCH_SIMILARITY_CEILING_PERCENT"] = "90"
			},
			wantSub: "CATALOG_MATCH_SIMILARITY_FLOOR_PERCENT (90) must be below " +
				"CATALOG_MATCH_SIMILARITY_CEILING_PERCENT (90)",
		},
		{
			// A MATCHED line always clears the floor, so a high mark under it would call every
			// match high.
			name: "a high-confidence mark under the match floor",
			mutate: func(e map[string]string) {
				e["CATALOG_MATCH_HIGH_CONFIDENCE_PERCENT"] = "50"
			},
			wantSub: "CATALOG_MATCH_HIGH_CONFIDENCE_PERCENT (50) must not be below " +
				"CATALOG_MATCH_MIN_CONFIDENCE_PERCENT (55)",
		},
		{
			name:    "a review floor off the scale",
			mutate:  func(e map[string]string) { e["CATALOG_MATCH_REVIEW_FLOOR_PERCENT"] = "-5" },
			wantSub: "CATALOG_MATCH_REVIEW_FLOOR_PERCENT must be between 0 and 100",
		},
		{
			// The review settles lines the match floor refused; above it, near misses never reach it.
			name: "a review floor over the match floor",
			mutate: func(e map[string]string) {
				e["CATALOG_MATCH_REVIEW_FLOOR_PERCENT"] = "60"
			},
			wantSub: "CATALOG_MATCH_REVIEW_FLOOR_PERCENT (60) must not exceed " +
				"CATALOG_MATCH_MIN_CONFIDENCE_PERCENT (55)",
		},
		{
			name:    "a learned synonym from a single correction",
			mutate:  func(e map[string]string) { e["QUOTE_CORRECTION_SYNONYM_MIN_SUPPORT"] = "1" },
			wantSub: "QUOTE_CORRECTION_SYNONYM_MIN_SUPPORT must be at least 2",
		},
		{
			name:    "a negative suggestion batch",
			mutate:  func(e map[string]string) { e["CATALOG_ALTERNATIVE_SUGGESTION_BATCH"] = "-1" },
			wantSub: "CATALOG_ALTERNATIVE_SUGGESTION_BATCH must be between 0 and 100, got -1",
		},
		{
			name:    "a suggestion run longer than one response can wait for",
			mutate:  func(e map[string]string) { e["CATALOG_ALTERNATIVE_SUGGESTION_BATCH"] = "101" },
			wantSub: "CATALOG_ALTERNATIVE_SUGGESTION_BATCH must be between 0 and 100, got 101",
		},
		{
			name:    "suggestions with no candidates to review",
			mutate:  func(e map[string]string) { e["CATALOG_ALTERNATIVE_SUGGESTION_CANDIDATES"] = "0" },
			wantSub: "CATALOG_ALTERNATIVE_SUGGESTION_CANDIDATES must be greater than zero",
		},
		{
			name:    "a negative review cap",
			mutate:  func(e map[string]string) { e["CATALOG_MATCH_REVIEW_MAX_LINES"] = "-1" },
			wantSub: "CATALOG_MATCH_REVIEW_MAX_LINES must be zero or more, got -1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := minimalEnv()
			tc.mutate(env)
			setEnv(t, env)

			_, err := Load()
			if err == nil {
				t.Fatal("Load() = nil error, want an error")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("Load() error = %q, want it to contain %q", err.Error(), tc.wantSub)
			}
		})
	}
}

// The per-address allowance is counted across callers, so unlike a per-route one it is not
// unreachable above the global limit and must not be rejected for exceeding it.
func TestLoad_PerAddressMailAllowanceMayExceedTheGlobalOne(t *testing.T) {
	env := minimalEnv()
	env["RATE_LIMIT_GLOBAL_MAX"] = "10"
	env["RATE_LIMIT_MAIL_PER_ADDRESS_MAX"] = "50"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.RateLimit.MailPerAddress != 50 {
		t.Errorf("RateLimit.MailPerAddress = %d, want 50", cfg.RateLimit.MailPerAddress)
	}
}

func smtpEnv() map[string]string {
	env := minimalEnv()
	env["MAIL_PROVIDER"] = "smtp"
	env["MAIL_FROM_ADDRESS"] = "no-reply@coti.test"
	env["MAIL_SMTP_HOST"] = "smtp.coti.test"
	env["MAIL_SMTP_USERNAME"] = "coti"
	env["MAIL_SMTP_PASSWORD"] = "s3cret"
	return env
}

func TestLoad_SMTPProviderLoadsWithEveryCredentialPresent(t *testing.T) {
	setEnv(t, smtpEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Mail.Provider != MailProviderSMTP {
		t.Errorf("Mail.Provider = %q, want %q", cfg.Mail.Provider, MailProviderSMTP)
	}
	if cfg.Mail.SMTPPort != 587 {
		t.Errorf("Mail.SMTPPort = %d, want 587", cfg.Mail.SMTPPort)
	}
	// Encryption defaults on: an operator who says nothing gets the safe transport, and
	// reaching a sandbox that speaks no TLS is the case that has to be asked for.
	if !cfg.Mail.SMTPStartTLS {
		t.Error("Mail.SMTPStartTLS = false by default, want true")
	}
	if cfg.Mail.SMTPTimeout != 10*time.Second {
		t.Errorf("Mail.SMTPTimeout = %v, want 10s", cfg.Mail.SMTPTimeout)
	}
}

// The address a verification link is demanded of has to be reachable, which is exactly what the
// console transport cannot do — and what landing this adapter is for.
func TestLoad_SMTPProviderMayRequireVerifiedEmail(t *testing.T) {
	env := smtpEnv()
	env["AUTH_REQUIRE_VERIFIED_EMAIL"] = "true"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if !cfg.Auth.RequireVerifiedEmail {
		t.Error("Auth.RequireVerifiedEmail = false, want true")
	}
}

// One pass names every missing credential, so an operator fixes the environment once instead of
// discovering the next blank key on the next restart.
func TestLoad_SMTPProviderReportsEveryMissingKeyTogether(t *testing.T) {
	env := smtpEnv()
	for _, key := range []string{"MAIL_FROM_ADDRESS", "MAIL_SMTP_HOST", "MAIL_SMTP_USERNAME", "MAIL_SMTP_PASSWORD"} {
		delete(env, key)
	}
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	for _, want := range []string{"MAIL_FROM_ADDRESS", "MAIL_SMTP_HOST", "MAIL_SMTP_USERNAME", "MAIL_SMTP_PASSWORD"} {
		if !strings.Contains(err.Error(), want+" is required when MAIL_PROVIDER is smtp") {
			t.Errorf("Load() error is missing %q; got:\n%s", want, err.Error())
		}
	}
}

func TestLoad_SMTPProviderRejectsAnUnusableConnection(t *testing.T) {
	env := smtpEnv()
	env["MAIL_SMTP_PORT"] = "0"
	env["MAIL_SMTP_TIMEOUT_SECONDS"] = "0"
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	for _, want := range []string{"MAIL_SMTP_PORT", "MAIL_SMTP_TIMEOUT_SECONDS"} {
		if !strings.Contains(err.Error(), want+" must be greater than zero") {
			t.Errorf("Load() error is missing %q; got:\n%s", want, err.Error())
		}
	}
}

// No AI provider needs to exist for the API to boot: a fresh checkout has no keys, and the engine
// refuses the calls that needed a model rather than the process refusing to start.
func TestLoad_AIProvidersArriveDisabled(t *testing.T) {
	setEnv(t, minimalEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	for _, provider := range []struct {
		name  string
		value AIProvider
	}{
		{"AI.LLMProvider", cfg.AI.LLMProvider},
		{"AI.EmbeddingsProvider", cfg.AI.EmbeddingsProvider},
		{"AI.TranscriptionProvider", cfg.AI.TranscriptionProvider},
	} {
		if provider.value != AIProviderDisabled {
			t.Errorf("%s = %q, want %q", provider.name, provider.value, AIProviderDisabled)
		}
	}
	// Mapping work rather than open-ended writing, so the reasoning default sits at the low end.
	if cfg.AI.LLMEffort != "low" {
		t.Errorf("AI.LLMEffort = %q, want low", cfg.AI.LLMEffort)
	}
	// One attempt has to be able to finish an extraction: the answer runs ~70 tokens per line
	// item, so a full order takes minutes, and a cap under that retries a call nothing was
	// wrong with. It also has to leave room inside RFQ_PIPELINE_TIMEOUT_SECONDS.
	if cfg.AI.LLMTimeout != 150*time.Second {
		t.Errorf("AI.LLMTimeout = %v, want 150s", cfg.AI.LLMTimeout)
	}
	if cfg.AI.Retry.MaxAttempts != 3 || cfg.AI.Retry.Backoff != time.Second {
		t.Errorf("AI.Retry = %+v, want 3 attempts from 1s", cfg.AI.Retry)
	}
	// Without a ceiling the doubling is unbounded, so raising the attempt count alone would
	// produce waits measured in minutes.
	if cfg.AI.Retry.MaxBackoff != 8*time.Second {
		t.Errorf("AI.Retry.MaxBackoff = %v, want 8s", cfg.AI.Retry.MaxBackoff)
	}
	if cfg.AI.EmbeddingsBatchSize != 100 {
		t.Errorf("AI.EmbeddingsBatchSize = %d, want 100", cfg.AI.EmbeddingsBatchSize)
	}
	if cfg.AI.UsageWriteTimeout != 5*time.Second {
		t.Errorf("AI.UsageWriteTimeout = %v, want 5s", cfg.AI.UsageWriteTimeout)
	}
}

// A capability left disabled must not demand the credentials it would never use.
func TestLoad_DisabledAICapabilitiesNeedNoCredentials(t *testing.T) {
	env := minimalEnv()
	env["AI_LLM_PROVIDER"] = "anthropic"
	env["AI_ANTHROPIC_API_KEY"] = "sk-ant-test"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error: embeddings and transcription are off", err)
	}
	if cfg.AI.LLMProvider != AIProviderAnthropic {
		t.Errorf("AI.LLMProvider = %q, want %q", cfg.AI.LLMProvider, AIProviderAnthropic)
	}
}

// A missing key fails the boot with a message naming it, rather than at the first call. Both are
// reported in the same pass, so enabling two capabilities at once is diagnosed once.
func TestLoad_AIProviderReportsEveryMissingKeyByName(t *testing.T) {
	env := minimalEnv()
	env["AI_LLM_PROVIDER"] = "anthropic"
	env["AI_EMBEDDINGS_PROVIDER"] = "openai"
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	for _, want := range []string{
		"AI_ANTHROPIC_API_KEY is required",
		"AI_OPENAI_API_KEY is required",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Load() error is missing %q; got:\n%s", want, err.Error())
		}
	}
}

// One key backs two capabilities, so it is named once and not once per capability.
func TestLoad_TheOpenAIKeyIsReportedOnce(t *testing.T) {
	env := minimalEnv()
	env["AI_EMBEDDINGS_PROVIDER"] = "openai"
	env["AI_TRANSCRIPTION_PROVIDER"] = "openai"
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	if got := strings.Count(err.Error(), "AI_OPENAI_API_KEY is required"); got != 1 {
		t.Errorf("AI_OPENAI_API_KEY named %d times, want 1:\n%s", got, err.Error())
	}
}

func TestLoad_AIRejectsUnusableSettings(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "unknown language model provider",
			env:  map[string]string{"AI_LLM_PROVIDER": "unsupported"},
			want: "AI_LLM_PROVIDER must be",
		},
		{
			name: "unknown embeddings provider",
			env:  map[string]string{"AI_EMBEDDINGS_PROVIDER": "anthropic"},
			want: "AI_EMBEDDINGS_PROVIDER must be",
		},
		{
			name: "unknown transcription provider",
			env:  map[string]string{"AI_TRANSCRIPTION_PROVIDER": "anthropic"},
			want: "AI_TRANSCRIPTION_PROVIDER must be",
		},
		{
			name: "effort outside the accepted levels",
			env: map[string]string{
				"AI_LLM_PROVIDER":      "anthropic",
				"AI_ANTHROPIC_API_KEY": "sk-ant-test",
				"AI_LLM_EFFORT":        "medium-high",
			},
			want: "AI_LLM_EFFORT must be one of",
		},
		{
			name: "no token budget",
			env: map[string]string{
				"AI_LLM_PROVIDER":      "anthropic",
				"AI_ANTHROPIC_API_KEY": "sk-ant-test",
				"AI_LLM_MAX_TOKENS":    "0",
			},
			want: "AI_LLM_MAX_TOKENS must be greater than zero",
		},
		{
			name: "base URL without a scheme",
			env: map[string]string{
				"AI_EMBEDDINGS_PROVIDER": "openai",
				"AI_OPENAI_API_KEY":      "sk-test",
				"AI_OPENAI_BASE_URL":     "api.openai.com/v1",
			},
			want: "AI_OPENAI_BASE_URL must be an absolute URL",
		},
		{
			name: "gateway address without a scheme",
			env: map[string]string{
				"AI_LLM_PROVIDER":       "anthropic",
				"AI_ANTHROPIC_API_KEY":  "sk-ant-test",
				"AI_ANTHROPIC_BASE_URL": "gateway.internal",
			},
			want: "AI_ANTHROPIC_BASE_URL must be an absolute URL",
		},
		{
			name: "no attempts",
			env:  map[string]string{"AI_MAX_ATTEMPTS": "0"},
			want: "AI_MAX_ATTEMPTS must be at least 1",
		},
		{
			name: "no wait between attempts",
			env:  map[string]string{"AI_RETRY_BACKOFF_SECONDS": "0"},
			want: "AI_RETRY_BACKOFF_SECONDS must be greater than zero",
		},
		{
			name: "no ceiling on the wait",
			env:  map[string]string{"AI_MAX_BACKOFF_SECONDS": "0"},
			want: "AI_MAX_BACKOFF_SECONDS must be greater than zero",
		},
		{
			// A ceiling below the first wait would make the ladder shrink instead of grow.
			name: "ceiling below the first wait",
			env: map[string]string{
				"AI_RETRY_BACKOFF_SECONDS": "10",
				"AI_MAX_BACKOFF_SECONDS":   "5",
			},
			want: "AI_MAX_BACKOFF_SECONDS (5s) is below AI_RETRY_BACKOFF_SECONDS (10s)",
		},
		{
			name: "no bound on recording usage",
			env:  map[string]string{"AI_USAGE_WRITE_TIMEOUT_SECONDS": "0"},
			want: "AI_USAGE_WRITE_TIMEOUT_SECONDS must be greater than zero",
		},
		{
			name: "no batch size",
			env: map[string]string{
				"AI_EMBEDDINGS_PROVIDER":   "openai",
				"AI_OPENAI_API_KEY":        "sk-test",
				"AI_EMBEDDINGS_BATCH_SIZE": "0",
			},
			want: "AI_EMBEDDINGS_BATCH_SIZE must be at least 1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := minimalEnv()
			for k, v := range tc.env {
				env[k] = v
			}
			setEnv(t, env)

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() = nil error, want %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load() error is missing %q; got:\n%s", tc.want, err.Error())
			}
		})
	}
}

// Every problem is reported in one pass so a bad deploy is diagnosed once.
func TestLoad_ReportsEveryProblemAtOnce(t *testing.T) {
	setEnv(t, map[string]string{"AUTH_JWT_SECRET": "short"})

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	for _, want := range []string{"DATABASE_URL is required", "DATABASE_ADMIN_URL is required", "AUTH_JWT_SECRET"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Load() error is missing %q; got:\n%s", want, err.Error())
		}
	}
}

// Each adapter is handed only its own settings, so no package holds a key it must not use — and a
// stray %+v of one cannot print another provider's credential.
func TestAIConfig_NarrowsWhatEachAdapterSees(t *testing.T) {
	t.Parallel()

	cfg := AIConfig{
		AnthropicAPIKey:      "sk-ant-secret",
		AnthropicBaseURL:     "https://gateway.internal",
		OpenAIAPIKey:         "sk-openai-secret",
		OpenAIBaseURL:        "https://api.openai.com/v1",
		LLMModel:             "claude-opus-5",
		LLMEffort:            "low",
		LLMMaxTokens:         16000,
		LLMTimeout:           time.Minute,
		EmbeddingsModel:      "text-embedding-3-small",
		EmbeddingsBatchSize:  100,
		EmbeddingsTimeout:    30 * time.Second,
		TranscriptionModel:   "whisper-1",
		TranscriptionTimeout: 2 * time.Minute,
		Retry:                AIRetryPolicy{MaxAttempts: 3, Backoff: time.Second, MaxBackoff: 8 * time.Second},
	}

	llm := cfg.Anthropic()
	if llm.APIKey != "sk-ant-secret" || llm.Model != "claude-opus-5" || llm.MaxTokens != 16000 {
		t.Fatalf("Anthropic() = %+v, want the language-model settings", llm)
	}
	if strings.Contains(fmt.Sprintf("%+v", llm), "sk-openai-secret") {
		t.Fatal("Anthropic() carries the OpenAI key, which that adapter must not hold")
	}

	embeddings := cfg.Embeddings()
	if embeddings.APIKey != "sk-openai-secret" || embeddings.BatchSize != 100 {
		t.Fatalf("Embeddings() = %+v, want the embedding settings", embeddings)
	}
	if strings.Contains(fmt.Sprintf("%+v", embeddings), "sk-ant-secret") {
		t.Fatal("Embeddings() carries the Anthropic key, which that adapter must not hold")
	}

	transcription := cfg.Transcription()
	if transcription.APIKey != "sk-openai-secret" || transcription.Model != "whisper-1" {
		t.Fatalf("Transcription() = %+v, want the transcription settings", transcription)
	}
	if strings.Contains(fmt.Sprintf("%+v", transcription), "sk-ant-secret") {
		t.Fatal("Transcription() carries the Anthropic key, which that adapter must not hold")
	}

	// The retry policy is shared on purpose: it is one operational decision, not three.
	for name, got := range map[string]AIRetryPolicy{
		"Anthropic":     llm.Retry,
		"Embeddings":    embeddings.Retry,
		"Transcription": transcription.Retry,
	} {
		if got != cfg.Retry {
			t.Errorf("%s().Retry = %+v, want the shared policy %+v", name, got, cfg.Retry)
		}
	}
}

func spacesEnv() map[string]string {
	env := minimalEnv()
	env["STORAGE_PROVIDER"] = "spaces"
	env["STORAGE_ENDPOINT"] = "https://nyc3.digitaloceanspaces.com"
	env["STORAGE_REGION"] = "us-east-1"
	env["STORAGE_BUCKET"] = "coti-attachments"
	env["STORAGE_ACCESS_KEY"] = "spaces-access-key"
	env["STORAGE_SECRET_KEY"] = "spaces-secret-key"
	return env
}

// The default provider keeps files on the filesystem, so a checkout with no bucket — which is
// every checkout today — has to boot.
func TestLoad_StorageArrivesLocalAndNeedsNoBucket(t *testing.T) {
	setEnv(t, minimalEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Storage.Provider != StorageProviderLocal {
		t.Errorf("Storage.Provider = %q, want %q", cfg.Storage.Provider, StorageProviderLocal)
	}
	if cfg.Storage.Bucket != "" || cfg.Storage.AccessKey != "" || cfg.Storage.SecretKey != "" {
		t.Errorf("Storage = %+v, want no bucket credentials", cfg.Storage)
	}
	// Pinned exactly rather than as a relationship: .env.example and docs/technical quote these.
	if cfg.Storage.MaxFileSize != 10*1024*1024 {
		t.Errorf("Storage.MaxFileSize = %d, want %d", cfg.Storage.MaxFileSize, 10*1024*1024)
	}
	if cfg.Storage.SignedURLExpiry != 15*time.Minute {
		t.Errorf("Storage.SignedURLExpiry = %v, want 15m", cfg.Storage.SignedURLExpiry)
	}
	if cfg.Storage.Dir != "./.storage" {
		t.Errorf("Storage.Dir = %q, want %q", cfg.Storage.Dir, "./.storage")
	}
	if cfg.Storage.APIBaseURL != "http://localhost:8000" {
		t.Errorf("Storage.APIBaseURL = %q, want %q", cfg.Storage.APIBaseURL, "http://localhost:8000")
	}
}

// Every key set to a value only it could produce: with the defaults in place both halves of a
// swapped pair still read correctly, so a defaults test cannot see the mistake at all.
func TestLoad_StorageKeysLandOnTheirOwnFields(t *testing.T) {
	env := spacesEnv()
	env["STORAGE_LOCAL_DIR"] = "/var/lib/coti-objects"
	env["STORAGE_LOCAL_API_BASE_URL"] = "https://api.example.test"
	env["STORAGE_LOCAL_SIGNING_SECRET"] = "0123456789abcdef0123456789abcdefX"
	env["STORAGE_MAX_FILE_SIZE_BYTES"] = "4242"
	env["STORAGE_SIGNED_URL_EXPIRY_MINUTES"] = "7"
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"Provider", string(cfg.Storage.Provider), "spaces"},
		{"Dir", cfg.Storage.Dir, "/var/lib/coti-objects"},
		{"APIBaseURL", cfg.Storage.APIBaseURL, "https://api.example.test"},
		{"SigningSecret", cfg.Storage.SigningSecret, "0123456789abcdef0123456789abcdefX"},
		{"Endpoint", cfg.Storage.Endpoint, "https://nyc3.digitaloceanspaces.com"},
		{"Region", cfg.Storage.Region, "us-east-1"},
		{"Bucket", cfg.Storage.Bucket, "coti-attachments"},
		{"AccessKey", cfg.Storage.AccessKey, "spaces-access-key"},
		{"SecretKey", cfg.Storage.SecretKey, "spaces-secret-key"},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("Storage.%s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if cfg.Storage.MaxFileSize != 4242 {
		t.Errorf("Storage.MaxFileSize = %d, want 4242", cfg.Storage.MaxFileSize)
	}
	if cfg.Storage.SignedURLExpiry != 7*time.Minute {
		t.Errorf("Storage.SignedURLExpiry = %v, want 7m", cfg.Storage.SignedURLExpiry)
	}
}

func TestLoad_SpacesProviderLoadsWithEveryCredentialPresent(t *testing.T) {
	setEnv(t, spacesEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Storage.Provider != StorageProviderSpaces {
		t.Errorf("Storage.Provider = %q, want %q", cfg.Storage.Provider, StorageProviderSpaces)
	}
}

func TestLoad_NeonProviderUsesRemoteSettingsWithoutALocalSigningSecret(t *testing.T) {
	env := spacesEnv()
	env["STORAGE_PROVIDER"] = "neon"
	env["STORAGE_ENDPOINT"] = "https://branch.storage.us-east-1.aws.neon.tech"
	delete(env, "STORAGE_LOCAL_SIGNING_SECRET")
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Storage.Provider != StorageProviderNeon || cfg.Storage.S3().Endpoint != env["STORAGE_ENDPOINT"] {
		t.Fatal("Neon provider did not load its bucket settings")
	}
}

func TestLoad_NeonProviderReportsEveryMissingCredential(t *testing.T) {
	env := spacesEnv()
	env["STORAGE_PROVIDER"] = "neon"
	missing := []string{"STORAGE_ENDPOINT", "STORAGE_REGION", "STORAGE_BUCKET", "STORAGE_ACCESS_KEY", "STORAGE_SECRET_KEY"}
	for _, key := range missing {
		delete(env, key)
	}
	setEnv(t, env)
	_, err := Load()
	if err == nil {
		t.Fatal("Load() accepted missing Neon settings")
	}
	for _, key := range missing {
		if !strings.Contains(err.Error(), key+" is required when STORAGE_PROVIDER is neon") {
			t.Errorf("missing validation error for %s", key)
		}
	}
}

// The mirror of the local case: a bucket signs its own links, so the key that signs the API's
// own must not be demanded from a deployment that never uses it.
func TestLoad_SpacesProviderNeedsNoLinkSigningSecret(t *testing.T) {
	env := spacesEnv()
	delete(env, "STORAGE_LOCAL_SIGNING_SECRET")
	setEnv(t, env)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Storage.SigningSecret != "" {
		t.Errorf("Storage.SigningSecret = %q, want empty", cfg.Storage.SigningSecret)
	}
}

func TestLoad_SpacesProviderReportsEveryMissingKeyTogether(t *testing.T) {
	missing := []string{"STORAGE_ENDPOINT", "STORAGE_REGION", "STORAGE_BUCKET",
		"STORAGE_ACCESS_KEY", "STORAGE_SECRET_KEY"}
	env := spacesEnv()
	for _, key := range missing {
		delete(env, key)
	}
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	for _, want := range missing {
		if !strings.Contains(err.Error(), want+" is required when STORAGE_PROVIDER is spaces") {
			t.Errorf("Load() error is missing %q; got:\n%s", want, err.Error())
		}
	}
}

func TestLoad_LocalProviderDemandsASigningSecretLongEnoughToSign(t *testing.T) {
	env := minimalEnv()
	env["STORAGE_LOCAL_SIGNING_SECRET"] = "short"
	setEnv(t, env)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil error, want an error")
	}
	if !strings.Contains(err.Error(), "STORAGE_LOCAL_SIGNING_SECRET must be at least 32 characters") {
		t.Errorf("Load() error does not name STORAGE_LOCAL_SIGNING_SECRET; got:\n%s", err.Error())
	}
}

func TestLoad_StorageRejectsUnusableSettings(t *testing.T) {
	cases := []struct {
		name string
		env  func() map[string]string
		want string
	}{
		{"unknown provider", func() map[string]string {
			env := minimalEnv()
			env["STORAGE_PROVIDER"] = "gcs"
			return env
		}, `STORAGE_PROVIDER must be "local", "neon" or "spaces", got "gcs"`},
		{"local base url with no host", func() map[string]string {
			env := minimalEnv()
			env["STORAGE_LOCAL_API_BASE_URL"] = "localhost:8000"
			return env
		}, "STORAGE_LOCAL_API_BASE_URL must be an absolute URL"},
		{"spaces endpoint with no scheme", func() map[string]string {
			env := spacesEnv()
			env["STORAGE_ENDPOINT"] = "nyc3.digitaloceanspaces.com"
			return env
		}, "STORAGE_ENDPOINT must be an absolute URL"},
		{"no maximum file size", func() map[string]string {
			env := minimalEnv()
			env["STORAGE_MAX_FILE_SIZE_BYTES"] = "0"
			return env
		}, "STORAGE_MAX_FILE_SIZE_BYTES must be greater than zero"},
		{"no link lifetime", func() map[string]string {
			env := minimalEnv()
			env["STORAGE_SIGNED_URL_EXPIRY_MINUTES"] = "0"
			return env
		}, "STORAGE_SIGNED_URL_EXPIRY_MINUTES must be greater than zero"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setEnv(t, tc.env())

			_, err := Load()
			if err == nil {
				t.Fatal("Load() = nil error, want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load() error is missing %q; got:\n%s", tc.want, err.Error())
			}
		})
	}
}

func TestStorageConfig_NarrowsWhatEachAdapterSees(t *testing.T) {
	t.Parallel()

	cfg := StorageConfig{
		Provider:      StorageProviderSpaces,
		Dir:           "/var/lib/coti-objects",
		APIBaseURL:    "https://api.example.test",
		SigningSecret: "storage-signing-secret",
		Endpoint:      "https://nyc3.digitaloceanspaces.com",
		Region:        "us-east-1",
		Bucket:        "coti-attachments",
		AccessKey:     "spaces-access-key",
		SecretKey:     "spaces-secret-key",
	}

	local := cfg.Local()
	if local.Dir != cfg.Dir || local.APIBaseURL != cfg.APIBaseURL || local.SigningSecret != cfg.SigningSecret {
		t.Fatalf("Local() = %+v, want the filesystem settings", local)
	}
	if strings.Contains(fmt.Sprintf("%+v", local), "spaces-secret-key") {
		t.Fatal("Local() carries the bucket credentials, which that adapter must not hold")
	}

	spaces := cfg.S3()
	if spaces.Bucket != cfg.Bucket || spaces.Region != cfg.Region || spaces.SecretKey != cfg.SecretKey {
		t.Fatalf("S3() = %+v, want the bucket settings", spaces)
	}
	if strings.Contains(fmt.Sprintf("%+v", spaces), "storage-signing-secret") {
		t.Fatal("S3() carries the link signing secret, which that adapter must not hold")
	}
}

func TestLoad_ChannelEncryptionKeyIsOptionalAndDecoded(t *testing.T) {
	setEnv(t, minimalEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if cfg.Channel.EncryptionKey != nil {
		t.Errorf("Channel.EncryptionKey = %v, want nil: a checkout with no key has to boot",
			cfg.Channel.EncryptionKey)
	}

	env := minimalEnv()
	// 32 bytes, base64 of "0123456789abcdef0123456789abcdef".
	env["CHANNEL_CONFIG_ENCRYPTION_KEY"] = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	setEnv(t, env)

	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	if string(cfg.Channel.EncryptionKey) != validSecret {
		t.Errorf("Channel.EncryptionKey = %q, want %q decoded", cfg.Channel.EncryptionKey,
			validSecret)
	}
	if len(cfg.Channel.EncryptionKey) != channelKeyLength {
		t.Errorf("Channel.EncryptionKey is %d bytes, want %d", len(cfg.Channel.EncryptionKey),
			channelKeyLength)
	}
}

// A malformed key is a startup problem rather than a silent fallback to no encryption, and the
// message never quotes the value: it is the key.
func TestLoad_ChannelEncryptionKeyRejectsAnUnusableValue(t *testing.T) {
	for _, test := range []struct {
		name  string
		value string
		want  string
	}{
		{name: "not base64", value: "not base64 at all!",
			want: "CHANNEL_CONFIG_ENCRYPTION_KEY must be base64-encoded"},
		{name: "too short", value: "c2hvcnQ=",
			want: "CHANNEL_CONFIG_ENCRYPTION_KEY must decode to 32 bytes, got 5"},
		{name: "too long", value: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWZmZg==",
			want: "CHANNEL_CONFIG_ENCRYPTION_KEY must decode to 32 bytes, got 34"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := minimalEnv()
			env["CHANNEL_CONFIG_ENCRYPTION_KEY"] = test.value
			setEnv(t, env)

			_, err := Load()
			if err == nil {
				t.Fatal("Load() = nil, want an error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("Load() = %q, want it to mention %q", err, test.want)
			}
			if strings.Contains(err.Error(), test.value) {
				t.Errorf("Load() = %q, want the key value left out of the message", err)
			}
		})
	}
}

// Only a transport that reaches a mailbox delivers; an unset provider is not one.
func TestMailConfig_DeliversOnlyOverSMTP(t *testing.T) {
	for provider, want := range map[MailProvider]bool{
		MailProviderSMTP: true, MailProviderConsole: false, "": false,
	} {
		if got := (MailConfig{Provider: provider}).Delivers(); got != want {
			t.Errorf("Delivers() for %q = %v, want %v", provider, got, want)
		}
	}
}

func TestLoad_ConversationDefaults(t *testing.T) {
	setEnv(t, minimalEnv())
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	want := ConversationConfig{OrderChoiceIdle: 6 * time.Hour, OrderChoiceExpiry: 24 * time.Hour, WindowReset: 120 * time.Second, WindowMax: 600 * time.Second,
		ContextMessages: 10, TickerInterval: 30 * time.Second, MaxAttempts: 3,
		ProcessingTimeout: 600 * time.Second, SweepBatchSize: 100,
		AutoAcceptMinConfidencePercent: 85, AcceptReviewMinConfidencePercent: 60, AutoAcceptMaxWords: 8}
	if cfg.Conversation != want {
		t.Errorf("Conversation = %+v, want %+v", cfg.Conversation, want)
	}
}

func TestLoad_OrderChoiceIdleMustBePositive(t *testing.T) {
	for _, value := range []string{"0", "-1", "six"} {
		t.Run(value, func(t *testing.T) {
			env := minimalEnv()
			env["WHATSAPP_ORDER_CHOICE_IDLE_HOURS"] = value
			setEnv(t, env)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "WHATSAPP_ORDER_CHOICE_IDLE_HOURS") {
				t.Fatalf("Load() = %v", err)
			}
		})
	}
}

func TestLoad_ConversationKeysLandOnTheirOwnFields(t *testing.T) {
	env := minimalEnv()
	env["CONVERSATION_WINDOW_RESET_SECONDS"] = "45"
	env["WHATSAPP_ORDER_CHOICE_IDLE_HOURS"] = "12"
	env["WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS"] = "36"
	env["CONVERSATION_WINDOW_MAX_SECONDS"] = "300"
	env["CONVERSATION_CONTEXT_MESSAGES"] = "7"
	env["CONVERSATION_TICKER_SECONDS"] = "11"
	env["CONVERSATION_MAX_ATTEMPTS"] = "5"
	env["CONVERSATION_PROCESSING_TIMEOUT_SECONDS"] = "13"
	env["CONVERSATION_SWEEP_BATCH_SIZE"] = "17"
	env["CONVERSATION_AUTO_ACCEPT_MIN_CONFIDENCE_PERCENT"] = "93"
	env["CONVERSATION_ACCEPT_REVIEW_MIN_CONFIDENCE_PERCENT"] = "71"
	env["CONVERSATION_AUTO_ACCEPT_MAX_WORDS"] = "6"
	setEnv(t, env)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() = %v, want no error", err)
	}
	want := ConversationConfig{OrderChoiceIdle: 12 * time.Hour, OrderChoiceExpiry: 36 * time.Hour, WindowReset: 45 * time.Second, WindowMax: 300 * time.Second,
		ContextMessages: 7, TickerInterval: 11 * time.Second, MaxAttempts: 5,
		ProcessingTimeout: 13 * time.Second, SweepBatchSize: 17,
		AutoAcceptMinConfidencePercent: 93, AcceptReviewMinConfidencePercent: 71, AutoAcceptMaxWords: 6}
	if cfg.Conversation != want {
		t.Errorf("Conversation = %+v, want %+v", cfg.Conversation, want)
	}
}

// A cap at or below the reset would close a window before a second message could extend it.
func TestLoad_ConversationMaxMustExceedReset(t *testing.T) {
	env := minimalEnv()
	env["CONVERSATION_WINDOW_RESET_SECONDS"] = "300"
	env["CONVERSATION_WINDOW_MAX_SECONDS"] = "300"
	setEnv(t, env)
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "CONVERSATION_WINDOW_MAX_SECONDS must be greater") {
		t.Fatalf("Load() = %v, want the cap refused at the reset", err)
	}
}

// Every queue setting is refused at zero, and all of them in one pass.
func TestLoad_ConversationQueueSettingsMustBePositive(t *testing.T) {
	env := minimalEnv()
	for _, key := range []string{"CONVERSATION_TICKER_SECONDS", "CONVERSATION_MAX_ATTEMPTS",
		"CONVERSATION_PROCESSING_TIMEOUT_SECONDS", "CONVERSATION_SWEEP_BATCH_SIZE"} {
		env[key] = "0"
	}
	setEnv(t, env)
	_, err := Load()
	if err == nil {
		t.Fatal("Load() = nil, want the zero queue settings refused")
	}
	for _, key := range []string{"CONVERSATION_TICKER_SECONDS", "CONVERSATION_MAX_ATTEMPTS",
		"CONVERSATION_PROCESSING_TIMEOUT_SECONDS", "CONVERSATION_SWEEP_BATCH_SIZE"} {
		if !strings.Contains(err.Error(), key+" must be greater than zero") {
			t.Errorf("Load() = %v, want %s refused", err, key)
		}
	}
}

func TestLoad_ConversationProcessingTimeoutBounds(t *testing.T) {
	for name, test := range map[string]struct {
		key, value, want string
	}{
		"at the ticker": {"CONVERSATION_TICKER_SECONDS", "600",
			"CONVERSATION_PROCESSING_TIMEOUT_SECONDS must be greater than CONVERSATION_TICKER_SECONDS"},
		"at the job timeout": {"JOB_TIMEOUT_MINUTES", "10",
			"CONVERSATION_PROCESSING_TIMEOUT_SECONDS must be below JOB_TIMEOUT_MINUTES"},
	} {
		t.Run(name, func(t *testing.T) {
			env := minimalEnv()
			env["CONVERSATION_PROCESSING_TIMEOUT_SECONDS"] = "600"
			env[test.key] = test.value
			setEnv(t, env)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Load() = %v, want %q", err, test.want)
			}
		})
	}
}

func TestLoad_OpenAILanguageModelRequiresItsOwnKey(t *testing.T) {
	env := minimalEnv()
	env["AI_LLM_PROVIDER"] = "openai"
	env["AI_LLM_MODEL"] = "gpt-4.1-mini"
	setEnv(t, env)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AI_OPENAI_API_KEY") {
		t.Fatalf("missing key = %v", err)
	}
	t.Setenv("AI_OPENAI_API_KEY", "test-openai-key")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	adapter := cfg.AI.OpenAIGeneration()
	if adapter.APIKey != "test-openai-key" || adapter.Model != "gpt-4.1-mini" {
		t.Fatalf("OpenAI config = %+v", adapter)
	}
}

func TestLoad_OrderChoiceExpiryMustBePositive(t *testing.T) {
	for _, value := range []string{"0", "-1", "twenty-four"} {
		t.Run(value, func(t *testing.T) {
			env := minimalEnv()
			env["WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS"] = value
			setEnv(t, env)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS") {
				t.Fatalf("Load() = %v", err)
			}
		})
	}
}
