// Package config loads every runtime setting from the environment and is the one
// place operational thresholds live. Business logic reads them from here, never
// from a literal.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// minJWTSecretLength is the floor for AUTH_JWT_SECRET. HMAC-SHA256 keys shorter
// than the digest add no security.
const minJWTSecretLength = 32

// minSigningSecretLength is the floor for STORAGE_LOCAL_SIGNING_SECRET, which signs storage links
// with the same construction and so needs the same key width.
const minSigningSecretLength = 32

// channelKeyLength is the width of CHANNEL_CONFIG_ENCRYPTION_KEY once decoded. AES-256 takes
// exactly this many bytes.
const channelKeyLength = 32
const defaultCatalogImportMaxBytes = 5 * 1024 * 1024
const defaultPriceImportMaxBytes = 5 * 1024 * 1024
const maxBranchExpiryDays = 365
const maxReportRangeDays = 3660

// maxAlternativeSuggestionBatch keeps one suggestion run, ten products per model call side by side,
// inside a single response.
const maxAlternativeSuggestionBatch = 100

// Environment is the deployment environment the process runs in.
type Environment string

const (
	EnvironmentDevelopment Environment = "development"
	EnvironmentProduction  Environment = "production"
)

// MailProvider selects the transport behind the domain.Mailer port.
type MailProvider string

const (
	MailProviderConsole MailProvider = "console"
	MailProviderSMTP    MailProvider = "smtp"
)

// StorageProvider selects the adapter behind the domain.ObjectStorage port.
type StorageProvider string

const (
	StorageProviderLocal  StorageProvider = "local"
	StorageProviderNeon   StorageProvider = "neon"
	StorageProviderSpaces StorageProvider = "spaces"
)

// AIProvider selects the adapter behind one of the domain AI ports.
type AIProvider string

const (
	AIProviderDisabled  AIProvider = "disabled"
	AIProviderAnthropic AIProvider = "anthropic"
	AIProviderOpenAI    AIProvider = "openai"
)

// aiEfforts are the reasoning-depth levels the language model accepts.
var aiEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// Config is the fully resolved runtime configuration.
type Config struct {
	Environment     Environment
	LogLevel        string
	Server          ServerConfig
	Database        DatabaseConfig
	Auth            AuthConfig
	Signup          SignupConfig
	CustomerAuth    CustomerAuthConfig
	CustomerPortal  CustomerPortalConfig
	ClientTagRules  [2]domain.ClientTagRule
	Mail            MailConfig
	AI              AIConfig
	Web             WebConfig
	Catalog         CatalogConfig
	Reports         ReportsConfig
	RFQ             RFQConfig
	QuoteCorrection QuoteCorrectionConfig
	QuoteQuality    QuoteQualityConfig
	QuoteArchive    QuoteArchiveConfig
	QuoteFollowup   QuoteFollowupConfig
	Conversation    ConversationConfig
	Attachment      AttachmentConfig
	QuoteLogo       QuoteLogoConfig
	RateLimit       RateLimitConfig
	Branch          BranchConfig
	Job             JobConfig
	CatalogImport   SpreadsheetImportConfig
	PriceImport     SpreadsheetImportConfig
	Storage         StorageConfig
	Channel         ChannelConfig
	WhatsApp        WhatsAppConfig
	Gmail           GmailConfig
	ARCA            ARCASetupConfig
}

// GmailConfig holds the OAuth settings and limits for branch mailbox synchronization.
type GmailConfig struct {
	ClientID       string
	ClientSecret   string
	RedirectURL    string
	RequestTimeout time.Duration
	PollInterval   time.Duration
	StateTTL       time.Duration
	MaxRawBytes    int64
	MaxJSONBytes   int64
	MaxParts       int
	// SignatureImageMaxBytes bounds the inline images, together, a mail may carry and still continue a
	// quote's conversation, which keeps no files: a logo passes, a photographed list opens an order.
	SignatureImageMaxBytes int64
}

// Enabled reports whether an OAuth client has been configured.
func (g GmailConfig) Enabled() bool {
	return g.ClientID != "" && g.ClientSecret != "" && g.RedirectURL != ""
}

func (g GmailConfig) problems() []string {
	var problems []string
	if g.ClientID != "" || g.ClientSecret != "" || g.RedirectURL != "" {
		if g.ClientID == "" {
			problems = append(problems, "GMAIL_OAUTH_CLIENT_ID is required")
		}
		if g.ClientSecret == "" {
			problems = append(problems, "GMAIL_OAUTH_CLIENT_SECRET is required")
		}
		if g.RedirectURL == "" {
			problems = append(problems, "GMAIL_OAUTH_REDIRECT_URL is required")
		}
		if g.RedirectURL != "" {
			u, err := url.Parse(g.RedirectURL)
			if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" &&
				(u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) ||
				u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				problems = append(problems, "GMAIL_OAUTH_REDIRECT_URL must be an HTTPS URL or a local HTTP URL")
			}
		}
	}
	if g.RequestTimeout <= 0 {
		problems = append(problems, "GMAIL_REQUEST_TIMEOUT_SECONDS must be greater than zero")
	}
	if g.PollInterval <= 0 {
		problems = append(problems, "GMAIL_POLL_INTERVAL_SECONDS must be greater than zero")
	}
	if g.StateTTL <= 0 {
		problems = append(problems, "GMAIL_OAUTH_STATE_TTL_MINUTES must be greater than zero")
	}
	if g.MaxRawBytes <= 0 {
		problems = append(problems, "GMAIL_MAX_RAW_BYTES must be greater than zero")
	}
	if g.MaxJSONBytes <= g.MaxRawBytes {
		problems = append(problems, "GMAIL_MAX_JSON_BYTES must exceed GMAIL_MAX_RAW_BYTES")
	}
	if g.MaxParts <= 0 {
		problems = append(problems, "GMAIL_MAX_MIME_PARTS must be greater than zero")
	}
	if g.SignatureImageMaxBytes < 0 {
		problems = append(problems, "GMAIL_SIGNATURE_IMAGE_MAX_BYTES must not be negative")
	}
	return problems
}

// ARCASetupConfig protects homologation credentials and bounds external calls.
type ARCASetupConfig struct {
	EncryptionKey  []byte
	Timeout        time.Duration
	IssueTimeout   time.Duration
	ReconcileAfter time.Duration
	// Environment is the ARCA deployment invoices are authorized in: ARCAEnvironmentHomologation or
	// ARCAEnvironmentProduction.
	Environment string
	// ReceiverIDThreshold is the invoice total from which ARCA requires the buyer's CUIT or DNI.
	ReceiverIDThreshold decimal.Decimal
}

// The ARCA deployments a server can authorize invoices in.
const (
	ARCAEnvironmentHomologation = "homologation"
	ARCAEnvironmentProduction   = "production"
)

// defaultReceiverIDThreshold is ARCA's identification threshold for a final consumer, in pesos.
const defaultReceiverIDThreshold = "10000000"

// QuoteLogoConfig bounds retrieval of untrusted branding images.
type QuoteLogoConfig struct {
	FetchTimeout time.Duration
	MaxSizeBytes int64
	MaxPixels    int64
	MaxRedirects int
}

func (c QuoteLogoConfig) problems() []string {
	var problems []string
	if c.FetchTimeout <= 0 {
		problems = append(problems, "QUOTE_LOGO_FETCH_TIMEOUT_SECONDS must be greater than zero")
	}
	if c.MaxSizeBytes <= 0 {
		problems = append(problems, "QUOTE_LOGO_MAX_SIZE_BYTES must be greater than zero")
	}
	if c.MaxPixels <= 0 {
		problems = append(problems, "QUOTE_LOGO_MAX_PIXELS must be greater than zero")
	}
	if c.MaxRedirects < 0 {
		problems = append(problems, "QUOTE_LOGO_MAX_REDIRECTS must not be negative")
	}
	return problems
}

// ChannelConfig holds what protects an intake channel's stored credentials.
type ChannelConfig struct {
	// EncryptionKey seals the credential fields of channel.config. Absent, the API still boots
	// and still serves channels — storing a credential is the one thing refused, so a deployment
	// that never set a key cannot end up keeping a provider token in the clear.
	EncryptionKey []byte
	// HealthWindow is how far back a channel card counts failed sends.
	HealthWindow time.Duration
}

// WhatsAppConfig holds app-wide WhatsApp Cloud API settings.
type WhatsAppConfig struct {
	AppSecret         string
	SignupAppID       string
	SignupConfigID    string
	SignupVerifyToken string
	GraphAPIVersion   string
	RequestTimeout    time.Duration
	WebhookMaxBytes   int64
	// QuoteTemplate and FollowupTemplate are approved utility templates sent outside the
	// customer-service window; empty refuses those sends instead.
	QuoteTemplate    string
	FollowupTemplate string
	TemplateLanguage string
}

// SignupEnabled reports whether the app-wide Embedded Signup configuration is present.
func (w WhatsAppConfig) SignupEnabled() bool {
	return w.SignupAppID != "" && w.SignupConfigID != "" && w.SignupVerifyToken != "" && w.AppSecret != ""
}

func (w WhatsAppConfig) problems() []string {
	var problems []string
	if (w.SignupAppID != "" || w.SignupConfigID != "" || w.SignupVerifyToken != "") && !w.SignupEnabled() {
		problems = append(problems, "WhatsApp Embedded Signup requires WHATSAPP_SIGNUP_APP_ID, WHATSAPP_SIGNUP_CONFIG_ID, WHATSAPP_SIGNUP_VERIFY_TOKEN and WHATSAPP_APP_SECRET")
	}
	if !isGraphAPIVersion(w.GraphAPIVersion) {
		problems = append(problems, "WHATSAPP_GRAPH_API_VERSION must look like v25.0")
	}
	if w.RequestTimeout <= 0 {
		problems = append(problems, "WHATSAPP_REQUEST_TIMEOUT_SECONDS must be greater than zero")
	}
	if w.WebhookMaxBytes <= 0 {
		problems = append(problems, "WHATSAPP_WEBHOOK_MAX_BYTES must be greater than zero")
	}
	return problems
}

// RateLimitConfig holds the request allowances, all of them settings rather than literals.
type RateLimitConfig struct {
	Enabled bool
	Window  time.Duration
	// Global is the allowance for all of /v1. The rest are tighter, per surface.
	Global      int
	Credentials int
	Signup      int
	Mail        int
	// AI bounds the routes billed per call by a provider, the way Mail bounds the ones whose
	// effect is a message. The global allowance is far too wide for a route that costs money.
	AI int
	// ContactVerification bounds requesting and confirming a customer contact proof, per customer and per address.
	ContactVerification int
	// Profile bounds a customer's profile saves, per customer and per address.
	Profile int
	// MailPerAddress is counted by target address instead of by caller, so it bounds what one
	// mailbox receives however many callers ask for it.
	MailPerAddress int
	// TrustedProxyHops is how many intermediaries sit in front of the API.
	TrustedProxyHops int
	// TrustedProxies are the peers whose forwarding header is believed at all.
	TrustedProxies []*net.IPNet
}

// ServerConfig holds the HTTP listener settings.
type ServerConfig struct {
	Port        string
	ReadTimeout time.Duration
	// WriteTimeout bounds one handler. It has to stay under EdgeTimeout: whichever deadline
	// fires first decides what the caller sees, and ours produces an answer where the platform's
	// produces a severed connection.
	WriteTimeout time.Duration
	/*
	 * EdgeTimeout is how long the platform in front of the API waits for a response before it
	 * gives up on us. It is not ours to enforce — nothing here can extend it — and it is here so
	 * the settings that ARE ours can be checked against it at startup.
	 *
	 * Zero means nothing is in front (a bare container, a local run) and the checks are skipped.
	 */
	EdgeTimeout     time.Duration
	ShutdownTimeout time.Duration
}

// DatabaseConfig holds both connection strings and the pool sizing shared by them. URL is
// the restricted, RLS-subject role; AdminURL is the owner role, for migrations, the
// follow-up cron, and the pre-auth lookups that cannot know the account yet.
type DatabaseConfig struct {
	URL             string
	AdminURL        string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	ConnectTimeout  time.Duration
}

// AuthConfig holds the token settings. The access token is short-lived; the
// refresh token is single-use and rotates within a family.
type AuthConfig struct {
	JWTSecret            string
	AccessTTL            time.Duration
	RefreshTTL           time.Duration
	RefreshRememberTTL   time.Duration
	RefreshReuseGrace    time.Duration
	MaxFailedAttempts    int
	LockoutDuration      time.Duration
	PasswordMinLength    int
	PasswordResetTTL     time.Duration
	RequireVerifiedEmail bool
	VerificationTTL      time.Duration
	InviteTTL            time.Duration
}

// SignupConfig holds who may register a corralón. Closed, a registration needs a single-use invite the
// team mints with cmd/invite.
type SignupConfig struct {
	Enabled   bool
	InviteTTL time.Duration
}

// MailConfig holds the outbound-mail transport settings. One account per environment: the SMTP
// credentials are the whole installation's, not an individual corralón's.
type MailConfig struct {
	Provider     MailProvider
	FromAddress  string
	FromName     string
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	// SMTPStartTLS is declared rather than negotiated, so a server that stops advertising
	// STARTTLS fails the send instead of quietly downgrading it to plaintext.
	SMTPStartTLS bool
	SMTPTimeout  time.Duration
}

// Delivers reports whether outbound mail reaches a mailbox. The console transport only writes
// to the log, so a link sent through it can never be redeemed.
func (m MailConfig) Delivers() bool {
	return m.Provider == MailProviderSMTP
}

// AIConfig holds the provider selection, credentials and limits for the three external AI
// capabilities, each enabled independently for the environment.
type AIConfig struct {
	AnthropicAPIKey string
	// AnthropicBaseURL is empty in normal use: the SDK carries the provider's own address, and
	// duplicating it here would be a second copy to keep current. Set it to reach a gateway.
	AnthropicBaseURL string
	OpenAIAPIKey     string
	OpenAIBaseURL    string

	LLMProvider AIProvider
	LLMModel    string
	// LLMEffort is how much reasoning the model spends. Extraction and classification are
	// mapping work rather than open-ended writing, so the default sits at the low end.
	LLMEffort string
	// LLMMaxTokens caps one answer, the model's own reasoning included.
	LLMMaxTokens int
	LLMTimeout   time.Duration

	EmbeddingsProvider AIProvider
	EmbeddingsModel    string
	// EmbeddingsBatchSize caps how many texts go in one request, so a catalog-sized list is
	// chunked instead of rejected wholesale for exceeding the provider's per-request limits.
	EmbeddingsBatchSize int
	EmbeddingsTimeout   time.Duration

	TranscriptionProvider AIProvider
	TranscriptionModel    string
	TranscriptionTimeout  time.Duration

	Retry AIRetryPolicy
	// UsageWriteTimeout bounds recording one call in the usage ledger, which runs detached from
	// the request so a cancelled caller still records what it spent.
	UsageWriteTimeout time.Duration
}

// AIRetryPolicy is how many times one provider call is attempted, and how long the wait between
// attempts starts at. The wait doubles from there, up to MaxBackoff.
type AIRetryPolicy struct {
	MaxAttempts int
	Backoff     time.Duration
	// MaxBackoff is the ceiling on one wait. Without it the doubling is unbounded, and it is also
	// the longest window a provider may ask us to sit out before we give up instead.
	MaxBackoff time.Duration
}

// AnthropicConfig is the slice of the AI settings the language-model adapter reads.
type AnthropicConfig struct {
	APIKey    string
	BaseURL   string
	Model     string
	Effort    string
	MaxTokens int
	Timeout   time.Duration
	Retry     AIRetryPolicy
}

// OpenAIGenerationConfig contains only the settings needed by OpenAI generation.
type OpenAIGenerationConfig struct {
	APIKey    string
	BaseURL   string
	Model     string
	MaxTokens int
	Timeout   time.Duration
	Retry     AIRetryPolicy
}

// EmbeddingsConfig is the slice of the AI settings the embedding adapter reads.
type EmbeddingsConfig struct {
	APIKey    string
	BaseURL   string
	Model     string
	BatchSize int
	Timeout   time.Duration
	Retry     AIRetryPolicy
}

// TranscriptionConfig is the slice of the AI settings the transcription adapter reads.
type TranscriptionConfig struct {
	APIKey  string
	BaseURL string
	Model   string
	Timeout time.Duration
	Retry   AIRetryPolicy
}

// Anthropic returns what the language-model adapter needs and nothing else, so no adapter is
// handed another provider's key.
func (a AIConfig) Anthropic() AnthropicConfig {
	return AnthropicConfig{
		APIKey:    a.AnthropicAPIKey,
		BaseURL:   a.AnthropicBaseURL,
		Model:     a.LLMModel,
		Effort:    a.LLMEffort,
		MaxTokens: a.LLMMaxTokens,
		Timeout:   a.LLMTimeout,
		Retry:     a.Retry,
	}
}

// OpenAIGeneration returns the explicit OpenAI credentials and language-model limits.
func (a AIConfig) OpenAIGeneration() OpenAIGenerationConfig {
	return OpenAIGenerationConfig{APIKey: a.OpenAIAPIKey, BaseURL: a.OpenAIBaseURL,
		Model: a.LLMModel, MaxTokens: a.LLMMaxTokens, Timeout: a.LLMTimeout, Retry: a.Retry}
}

// Embeddings returns what the embedding adapter needs and nothing else.
func (a AIConfig) Embeddings() EmbeddingsConfig {
	return EmbeddingsConfig{
		APIKey:    a.OpenAIAPIKey,
		BaseURL:   a.OpenAIBaseURL,
		Model:     a.EmbeddingsModel,
		BatchSize: a.EmbeddingsBatchSize,
		Timeout:   a.EmbeddingsTimeout,
		Retry:     a.Retry,
	}
}

// Transcription returns what the transcription adapter needs and nothing else.
func (a AIConfig) Transcription() TranscriptionConfig {
	return TranscriptionConfig{
		APIKey:  a.OpenAIAPIKey,
		BaseURL: a.OpenAIBaseURL,
		Model:   a.TranscriptionModel,
		Timeout: a.TranscriptionTimeout,
		Retry:   a.Retry,
	}
}

// problems reports everything wrong with the AI settings, naming the key at fault. A capability
// left disabled needs no credentials, so the requirements are collected per capability.
func (a AIConfig) problems() []string {
	var problems []string
	needsAnthropic, needsOpenAI := false, false

	switch a.LLMProvider {
	case AIProviderDisabled:
	case AIProviderAnthropic, AIProviderOpenAI:
		needsAnthropic = a.LLMProvider == AIProviderAnthropic
		needsOpenAI = a.LLMProvider == AIProviderOpenAI
		if a.LLMProvider == AIProviderAnthropic && !slices.Contains(aiEfforts, a.LLMEffort) {
			problems = append(problems, fmt.Sprintf("AI_LLM_EFFORT must be one of %s, got %q",
				strings.Join(aiEfforts, ", "), a.LLMEffort))
		}
		if a.LLMMaxTokens <= 0 {
			problems = append(problems, "AI_LLM_MAX_TOKENS must be greater than zero")
		}
		if a.LLMTimeout <= 0 {
			problems = append(problems, "AI_LLM_TIMEOUT_SECONDS must be greater than zero")
		}
	default:
		problems = append(problems, fmt.Sprintf("AI_LLM_PROVIDER must be %q, %q or %q, got %q",
			AIProviderDisabled, AIProviderAnthropic, AIProviderOpenAI, a.LLMProvider))
	}

	switch a.EmbeddingsProvider {
	case AIProviderDisabled:
	case AIProviderOpenAI:
		needsOpenAI = true
		if a.EmbeddingsTimeout <= 0 {
			problems = append(problems, "AI_EMBEDDINGS_TIMEOUT_SECONDS must be greater than zero")
		}
		if a.EmbeddingsBatchSize < 1 {
			problems = append(problems, "AI_EMBEDDINGS_BATCH_SIZE must be at least 1")
		}
	default:
		problems = append(problems, fmt.Sprintf("AI_EMBEDDINGS_PROVIDER must be %q or %q, got %q",
			AIProviderDisabled, AIProviderOpenAI, a.EmbeddingsProvider))
	}

	switch a.TranscriptionProvider {
	case AIProviderDisabled:
	case AIProviderOpenAI:
		needsOpenAI = true
		if a.TranscriptionTimeout <= 0 {
			problems = append(problems, "AI_TRANSCRIPTION_TIMEOUT_SECONDS must be greater than zero")
		}
	default:
		problems = append(problems, fmt.Sprintf("AI_TRANSCRIPTION_PROVIDER must be %q or %q, got %q",
			AIProviderDisabled, AIProviderOpenAI, a.TranscriptionProvider))
	}

	// One key per provider, reported once however many capabilities it backs.
	if needsAnthropic && a.AnthropicAPIKey == "" {
		problems = append(problems, "AI_ANTHROPIC_API_KEY is required when AI_LLM_PROVIDER is "+
			string(AIProviderAnthropic))
	}
	if needsOpenAI && a.OpenAIAPIKey == "" {
		problems = append(problems, "AI_OPENAI_API_KEY is required when AI_LLM_PROVIDER, AI_EMBEDDINGS_PROVIDER "+
			"or AI_TRANSCRIPTION_PROVIDER is "+string(AIProviderOpenAI))
	}
	if needsOpenAI {
		if u, err := url.Parse(a.OpenAIBaseURL); err != nil || u.Scheme == "" || u.Host == "" {
			problems = append(problems, fmt.Sprintf("AI_OPENAI_BASE_URL must be an absolute URL "+
				"with a scheme and host, got %q", a.OpenAIBaseURL))
		}
	}
	if a.AnthropicBaseURL != "" {
		if u, err := url.Parse(a.AnthropicBaseURL); err != nil || u.Scheme == "" || u.Host == "" {
			problems = append(problems, fmt.Sprintf("AI_ANTHROPIC_BASE_URL must be an absolute URL "+
				"with a scheme and host, got %q", a.AnthropicBaseURL))
		}
	}

	if a.Retry.MaxAttempts < 1 {
		problems = append(problems, "AI_MAX_ATTEMPTS must be at least 1")
	}
	if a.Retry.Backoff <= 0 {
		problems = append(problems, "AI_RETRY_BACKOFF_SECONDS must be greater than zero")
	}
	if a.Retry.MaxBackoff <= 0 {
		problems = append(problems, "AI_MAX_BACKOFF_SECONDS must be greater than zero")
	}
	// A ceiling below the first wait would make the ladder shrink instead of grow.
	if a.Retry.MaxBackoff > 0 && a.Retry.MaxBackoff < a.Retry.Backoff {
		problems = append(problems, fmt.Sprintf("AI_MAX_BACKOFF_SECONDS (%s) is below "+
			"AI_RETRY_BACKOFF_SECONDS (%s)", a.Retry.MaxBackoff, a.Retry.Backoff))
	}
	if a.UsageWriteTimeout <= 0 {
		problems = append(problems, "AI_USAGE_WRITE_TIMEOUT_SECONDS must be greater than zero")
	}
	return problems
}

// WebConfig holds the frontend base URLs an emailed link points at. The API never serves
// those routes, so it cannot derive them from its own address.
type WebConfig struct {
	BackofficeURL string
	WebAppURL     string
}

// SpreadsheetImportConfig holds operational limits for spreadsheet imports.
type SpreadsheetImportConfig struct {
	MaxBytes int64
}

// BranchConfig holds the defaults a newly opened branch starts with.
type BranchConfig struct {
	DefaultExpiryDays int
}

// JobConfig holds the settings for the scheduled-job runner. How often a job runs is not here: it
// is the deployment platform's schedule, one component per job.
type JobConfig struct {
	// Timeout bounds one run. Without it a job wedged on a slow query holds its lock until the
	// process is killed, and every later firing does nothing while it waits.
	Timeout time.Duration
}

// RFQConfig bounds RFQ intake and the queue's inactivity interval.
type RFQConfig struct {
	QueueStaleAfter time.Duration
	// MaxTextCharacters caps the order the extractor is asked to read. rfq.raw_text is unbounded,
	// so without this a pasted document would be sent to the model whole.
	MaxTextCharacters int
	// MaxItems caps the lines one order may produce. Matching runs a query per line, so a
	// spreadsheet pasted as text would turn one request into hundreds of them.
	MaxItems int
	// MaxSpreadsheetRows caps the rows read out of an uploaded spreadsheet. MaxItems bounds
	// what the model may answer; this bounds what it is asked to read, so a price list
	// uploaded by mistake is refused before it is paid for.
	MaxSpreadsheetRows int
	// PipelineTimeout bounds the whole read-extract-and-match pass where nothing is waiting on an
	// HTTP response — the scheduled sweep. Its ceiling is the job's own budget, which is minutes.
	PipelineTimeout time.Duration
	/*
	 * InlinePipelineTimeout is the same pass with a seller's request still open, and it is a
	 * separate, shorter budget because it answers to a deadline the sweep does not have: the
	 * platform's edge. The AI timeouts are per attempt, so a retrying chain outruns any of these;
	 * this is what makes the route answer rather than have its response cut off mid-write.
	 *
	 * Splitting the two is the point. One value would either let a request outlive the edge or
	 * cut the sweep short for a limit that does not apply to it.
	 */
	InlinePipelineTimeout time.Duration
	// SplitOrderWindow is how close two orders from one sender must be for each to show the other,
	// and how recent an unquoted order must be for a later WhatsApp message to join it.
	SplitOrderWindow time.Duration
	// IntakeWindowIdle is how long a WhatsApp order waits for its sender's next message before it is read.
	IntakeWindowIdle time.Duration
	// IntakeWindowMax caps how long one WhatsApp order keeps taking messages from its first.
	IntakeWindowMax time.Duration
	// AutoQuoteEnabled lets an order whose every line matched with a price reach Cotizado without the seller.
	AutoQuoteEnabled bool
}

// QuoteCorrectionConfig bounds account-local correction learning.
type QuoteCorrectionConfig struct {
	SimilarityPercent         int
	MaxPatternsPerAccount     int
	MaxInterpretationExamples int
	ProcessingBatchSize       int
	// SynonymMinSupport is how many times sellers must make the same catalog correction before
	// «Coti aprendió» proposes it as a synonym.
	SynonymMinSupport int
}

// QuoteQualityConfig bounds the durable post-send evaluation retry.
type QuoteQualityConfig struct {
	ProcessingBatchSize int
}

// QuoteArchiveConfig drives the sweep that archives quotes nobody has moved.
type QuoteArchiveConfig struct {
	// InactiveAfter is how long a quote may go without a change before it is archived. Follow-up
	// flags on the same measure, so this belongs above its thresholds.
	InactiveAfter time.Duration
	// ExpiredSentAfter is how long an expired offer remains in the queue. Zero disables the sweep.
	ExpiredSentAfter time.Duration
	// ClosedAfter is how long a closed outcome — a complete sale or a rejected quote — stays in the
	// queue without a change before it is archived.
	ClosedAfter time.Duration
	BatchSize   int
}

// QuoteFollowupConfig drives the sweep that flags the quotes a seller has to chase.
type QuoteFollowupConfig struct {
	// SellerIdleAfter is how long a DRAFT or QUOTED quote may go without a change before it is flagged.
	SellerIdleAfter time.Duration
	// CustomerSilentAfter is how long a SENT quote may go without a change before it is flagged.
	CustomerSilentAfter time.Duration
	BatchSize           int
}

// ConversationConfig calibrates the windows that group a client's messages after a quote is sent.
type ConversationConfig struct {
	// OrderChoiceIdle is the silence after which a material request needs an order selection.
	OrderChoiceIdle time.Duration
	// OrderChoiceExpiry ends an unanswered order selection; the material then goes on as a new order.
	OrderChoiceExpiry time.Duration
	// WindowReset is how long a window stays open after the client's latest message.
	WindowReset time.Duration
	// WindowMax caps a window from its first message, however long the client keeps writing.
	WindowMax time.Duration
	// ContextMessages is how many earlier messages travel with a batch as context.
	ContextMessages int
	// TickerInterval is how often the API process closes due windows and works the queue.
	TickerInterval time.Duration
	// MaxAttempts is how many failed attempts leave a batch FAILED.
	MaxAttempts int
	// ProcessingTimeout bounds one handler attempt; a claim older than it is reclaimed.
	ProcessingTimeout time.Duration
	// SweepBatchSize bounds each close and reclaim statement, and the claims one pass makes.
	SweepBatchSize int
	// AutoAcceptMinConfidencePercent is how sure the model must be for an acceptance to go
	// through without the seller; below it, down to AcceptReviewMinConfidencePercent, the quote is
	// accepted pending confirmation, and lower still it stays SENT with a signal.
	AutoAcceptMinConfidencePercent   int
	AcceptReviewMinConfidencePercent int
	// AutoAcceptMaxWords caps how long a reply accepted without the seller may be.
	AutoAcceptMaxWords int
}

// AttachmentConfig bounds the sweep that reads the files an order arrived with. The reclaim
// window is how long a claim stands: past it the row is taken again, so a run killed mid-work
// releases its attachments instead of parking them at PROCESSING forever.
type AttachmentConfig struct {
	// ExtractionRFQBatchSize counts orders, not files: an order with several attachments is
	// extracted once over all of them, so the model call — not the file read — is what a batch
	// costs. Startup keeps the batch short enough to finish inside the reclaim window.
	ExtractionRFQBatchSize int
	ExtractionReclaimAfter time.Duration
}

// CatalogConfig holds the catalog listing limits and the knobs behind the hybrid search. The
// listing cap is what stops a client from asking for the whole catalog in one response.
type CatalogConfig struct {
	DefaultPageSize int
	MaxPageSize     int
	// SearchTopK is how many candidates a search returns when the caller names no limit.
	SearchTopK int
	// SearchOverFetchFactor multiplies the rows each half of the search asks the database for.
	// An approximate vector scan filters by branch after ordering, so asking for exactly K
	// leaves fewer than K once what the branch does not carry is dropped.
	SearchOverFetchFactor int
	// SearchMaxFetch is the widest one round may ask the database for. Without it a branch that
	// yields one more row per round drives the doubling up to the size of the catalog.
	SearchMaxFetch int
	// SearchProbes is how many index partitions an approximate scan visits. One is the
	// database's default and recalls too little to survive the branch filter.
	SearchProbes int
	// SearchRRFK is the constant in the reciprocal rank fusion that merges the lexical and
	// semantic halves. Higher flattens the ranking, so the tail counts for more.
	SearchRRFK int
	// EmbeddingBatchSize is how many products the backfill loads and writes back per round.
	EmbeddingBatchSize int
	// MatchMinConfidencePercent is the similarity a line's leading candidate clears to be a
	// match at all. Below it the line is flagged NO_MATCH and keeps no product.
	MatchMinConfidencePercent int
	// MatchAmbiguityMarginPercent is how far the leading candidate sits above the runner-up
	// before the line counts as decided. Two cements a point apart are a choice, not a match.
	MatchAmbiguityMarginPercent int
	// MatchCoverageWeightPercent is the share of a candidate's confidence that comes from how
	// much of the line its name accounts for; the rest comes from the calibrated similarity.
	MatchCoverageWeightPercent int
	// MatchSimilarityFloorPercent and MatchSimilarityCeilingPercent are the cosine similarities
	// that read as no resemblance and as a near-verbatim one. They belong to the embedding model.
	MatchSimilarityFloorPercent   int
	MatchSimilarityCeilingPercent int
	// MatchHighConfidencePercent is what a MATCHED line clears to be shown as high confidence.
	MatchHighConfidencePercent int
	// MatchReviewFloorPercent is the confidence a flagged line's candidate needs for the language
	// model's review to settle the line on it. Below it the catalog text does not back the pick.
	MatchReviewFloorPercent int
	// MatchReviewMaxLines caps the flagged lines one order sends to review. Zero turns it off.
	MatchReviewMaxLines int
	// AlternativeSuggestionBatch is how many products one suggestion review covers. Zero turns
	// the suggestions off.
	AlternativeSuggestionBatch int
	// AlternativeSuggestionCandidates is how many of the nearest candidates per slot the review sees.
	AlternativeSuggestionCandidates int
	// CorrectionSimilarityPercent is the fixed semantic floor for seller-taught product choices.
	CorrectionSimilarityPercent int
}

// ReportsConfig bounds the period one seller report may cover.
type ReportsConfig struct {
	// MaxRangeDays is the widest inclusive calendar-day range a report query accepts.
	MaxRangeDays int
}

func (r ReportsConfig) problems() []string {
	if r.MaxRangeDays <= 0 {
		return []string{"REPORTS_MAX_RANGE_DAYS must be greater than zero"}
	}
	if r.MaxRangeDays > maxReportRangeDays {
		return []string{"REPORTS_MAX_RANGE_DAYS must not exceed 3660"}
	}
	return nil
}

// StorageConfig holds the storage settings, credentials, and file limits.
type StorageConfig struct {
	Provider        StorageProvider
	Dir             string
	APIBaseURL      string
	SigningSecret   string
	Endpoint        string
	Region          string
	Bucket          string
	AccessKey       string
	SecretKey       string
	MaxFileSize     int64
	SignedURLExpiry time.Duration
}

// LocalSettings is what the local adapter is handed: where the objects live and what signs the
// links to them, and none of the bucket credentials.
type LocalSettings struct {
	Dir           string
	APIBaseURL    string
	SigningSecret string
}

// S3Settings holds one remote bucket's coordinates and credentials.
type S3Settings struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

// Local returns the settings the local adapter needs.
func (s StorageConfig) Local() LocalSettings {
	return LocalSettings{Dir: s.Dir, APIBaseURL: s.APIBaseURL, SigningSecret: s.SigningSecret}
}

// S3 returns only the settings a remote object storage adapter needs.
func (s StorageConfig) S3() S3Settings {
	return S3Settings{
		Endpoint:  s.Endpoint,
		Region:    s.Region,
		Bucket:    s.Bucket,
		AccessKey: s.AccessKey,
		SecretKey: s.SecretKey,
	}
}

// problems reports everything wrong with the storage settings, naming the key at fault. The
// requirements are collected per provider: the bucket a deployment does not use cannot hold
// back the one it does.
func (s StorageConfig) problems() []string {
	var problems []string
	if s.MaxFileSize <= 0 {
		problems = append(problems, "STORAGE_MAX_FILE_SIZE_BYTES must be greater than zero")
	}
	if s.SignedURLExpiry <= 0 {
		problems = append(problems, "STORAGE_SIGNED_URL_EXPIRY_MINUTES must be greater than zero")
	}

	switch s.Provider {
	case StorageProviderLocal:
		if s.Dir == "" {
			problems = append(problems, "STORAGE_LOCAL_DIR is required when STORAGE_PROVIDER is "+
				string(StorageProviderLocal))
		}
		// The secret is what stops a link being forged, so a short one is worse than a missing
		// provider: it makes every object reachable by anyone who can guess a key.
		if len(s.SigningSecret) < minSigningSecretLength {
			problems = append(problems, fmt.Sprintf(
				"STORAGE_LOCAL_SIGNING_SECRET must be at least %d characters when STORAGE_PROVIDER is %s",
				minSigningSecretLength, StorageProviderLocal))
		}
		if u, err := url.Parse(s.APIBaseURL); err != nil || u.Scheme == "" || u.Host == "" {
			problems = append(problems, fmt.Sprintf("STORAGE_LOCAL_API_BASE_URL must be an "+
				"absolute URL with a scheme and host, got %q", s.APIBaseURL))
		}
	case StorageProviderNeon, StorageProviderSpaces:
		required := []struct{ key, value string }{
			{"STORAGE_ENDPOINT", s.Endpoint},
			{"STORAGE_REGION", s.Region},
			{"STORAGE_BUCKET", s.Bucket},
			{"STORAGE_ACCESS_KEY", s.AccessKey},
			{"STORAGE_SECRET_KEY", s.SecretKey},
		}
		for _, r := range required {
			if r.value == "" {
				problems = append(problems, r.key+" is required when STORAGE_PROVIDER is "+
					string(s.Provider))
			}
		}
		if s.Endpoint != "" {
			if u, err := url.Parse(s.Endpoint); err != nil || u.Scheme == "" || u.Host == "" {
				problems = append(problems, fmt.Sprintf("STORAGE_ENDPOINT must be an absolute "+
					"URL with a scheme and host, got %q", s.Endpoint))
			}
		}
	default:
		problems = append(problems, fmt.Sprintf("STORAGE_PROVIDER must be %q, %q or %q, got %q",
			StorageProviderLocal, StorageProviderNeon, StorageProviderSpaces, s.Provider))
	}
	return problems
}

// Load resolves the configuration from the environment, applying defaults for everything
// optional. It reports every validation problem at once, not the first.
func Load() (*Config, error) {
	var problems []string

	env := Environment(getString("ENV", string(EnvironmentDevelopment)))
	if env != EnvironmentDevelopment && env != EnvironmentProduction {
		problems = append(problems, fmt.Sprintf("ENV must be %q or %q, got %q",
			EnvironmentDevelopment, EnvironmentProduction, env))
	}

	cfg := &Config{
		Environment: env,
		LogLevel:    getString("LOG_LEVEL", "info"),
		Server: ServerConfig{
			Port:            getString("API_PORT", "8000"),
			ReadTimeout:     getDuration("SERVER_READ_TIMEOUT_SECONDS", 15*time.Second, &problems),
			WriteTimeout:    getDuration("SERVER_WRITE_TIMEOUT_SECONDS", 90*time.Second, &problems),
			EdgeTimeout:     getDuration("SERVER_EDGE_TIMEOUT_SECONDS", 100*time.Second, &problems),
			ShutdownTimeout: getDuration("SERVER_SHUTDOWN_TIMEOUT_SECONDS", 10*time.Second, &problems),
		},
		Database: DatabaseConfig{
			URL:             os.Getenv("DATABASE_URL"),
			AdminURL:        os.Getenv("DATABASE_ADMIN_URL"),
			MaxConns:        int32(getInt("DB_MAX_CONNS", 10, &problems)),
			MinConns:        int32(getInt("DB_MIN_CONNS", 2, &problems)),
			MaxConnLifetime: getDuration("DB_MAX_CONN_LIFETIME_MINUTES", 60*time.Minute, &problems),
			MaxConnIdleTime: getDuration("DB_MAX_CONN_IDLE_MINUTES", 30*time.Minute, &problems),
			ConnectTimeout:  getDuration("DB_CONNECT_TIMEOUT_SECONDS", 10*time.Second, &problems),
		},
		CustomerAuth:   loadCustomerAuth(&problems),
		CustomerPortal: loadCustomerPortal(env, &problems),
		ClientTagRules: loadClientTagRules(&problems),
		Auth: AuthConfig{
			JWTSecret:            os.Getenv("AUTH_JWT_SECRET"),
			AccessTTL:            getDuration("AUTH_ACCESS_TTL_MINUTES", 15*time.Minute, &problems),
			RefreshTTL:           getDuration("AUTH_REFRESH_TTL_HOURS", 12*time.Hour, &problems),
			RefreshRememberTTL:   getDuration("AUTH_REFRESH_REMEMBER_DAYS", 30*24*time.Hour, &problems),
			RefreshReuseGrace:    getDuration("AUTH_REFRESH_REUSE_GRACE_SECONDS", 30*time.Second, &problems),
			MaxFailedAttempts:    getInt("AUTH_MAX_FAILED_ATTEMPTS", 5, &problems),
			LockoutDuration:      getDuration("AUTH_LOCKOUT_MINUTES", 15*time.Minute, &problems),
			PasswordMinLength:    getInt("AUTH_PASSWORD_MIN_LENGTH", 12, &problems),
			PasswordResetTTL:     getDuration("AUTH_PASSWORD_RESET_TTL_MINUTES", 60*time.Minute, &problems),
			RequireVerifiedEmail: getBool("AUTH_REQUIRE_VERIFIED_EMAIL", false, &problems),
			VerificationTTL:      getDuration("AUTH_EMAIL_VERIFICATION_TTL_HOURS", 48*time.Hour, &problems),
			InviteTTL:            getDuration("AUTH_INVITE_TTL_HOURS", 7*24*time.Hour, &problems),
		},
		Signup: SignupConfig{
			Enabled:   getBool("SIGNUP_ENABLED", true, &problems),
			InviteTTL: getDuration("SIGNUP_INVITE_TTL_DAYS", 14*24*time.Hour, &problems),
		},
		Mail: MailConfig{
			Provider:     MailProvider(getString("MAIL_PROVIDER", string(MailProviderConsole))),
			FromAddress:  getString("MAIL_FROM_ADDRESS", ""),
			FromName:     getString("MAIL_FROM_NAME", "Coti"),
			SMTPHost:     getString("MAIL_SMTP_HOST", ""),
			SMTPPort:     getInt("MAIL_SMTP_PORT", 587, &problems),
			SMTPUsername: getString("MAIL_SMTP_USERNAME", ""),
			SMTPPassword: getString("MAIL_SMTP_PASSWORD", ""),
			SMTPStartTLS: getBool("MAIL_SMTP_STARTTLS", true, &problems),
			SMTPTimeout:  getDuration("MAIL_SMTP_TIMEOUT_SECONDS", 10*time.Second, &problems),
		},
		AI: AIConfig{
			AnthropicAPIKey:  getString("AI_ANTHROPIC_API_KEY", ""),
			AnthropicBaseURL: getString("AI_ANTHROPIC_BASE_URL", ""),
			OpenAIAPIKey:     getString("AI_OPENAI_API_KEY", ""),
			OpenAIBaseURL:    getString("AI_OPENAI_BASE_URL", "https://api.openai.com/v1"),

			LLMProvider:  AIProvider(getString("AI_LLM_PROVIDER", string(AIProviderDisabled))),
			LLMModel:     getString("AI_LLM_MODEL", "claude-opus-5"),
			LLMEffort:    getString("AI_LLM_EFFORT", "low"),
			LLMMaxTokens: getInt("AI_LLM_MAX_TOKENS", 16000, &problems),
			LLMTimeout:   getDuration("AI_LLM_TIMEOUT_SECONDS", 150*time.Second, &problems),

			EmbeddingsProvider: AIProvider(getString("AI_EMBEDDINGS_PROVIDER",
				string(AIProviderDisabled))),
			EmbeddingsModel:     getString("AI_EMBEDDINGS_MODEL", "text-embedding-3-small"),
			EmbeddingsBatchSize: getInt("AI_EMBEDDINGS_BATCH_SIZE", 100, &problems),
			EmbeddingsTimeout:   getDuration("AI_EMBEDDINGS_TIMEOUT_SECONDS", 30*time.Second, &problems),

			TranscriptionProvider: AIProvider(getString("AI_TRANSCRIPTION_PROVIDER",
				string(AIProviderDisabled))),
			TranscriptionModel: getString("AI_TRANSCRIPTION_MODEL", "whisper-1"),
			TranscriptionTimeout: getDuration("AI_TRANSCRIPTION_TIMEOUT_SECONDS",
				120*time.Second, &problems),

			Retry: AIRetryPolicy{
				MaxAttempts: getInt("AI_MAX_ATTEMPTS", 3, &problems),
				Backoff:     getDuration("AI_RETRY_BACKOFF_SECONDS", time.Second, &problems),
				MaxBackoff:  getDuration("AI_MAX_BACKOFF_SECONDS", 8*time.Second, &problems),
			},
			UsageWriteTimeout: getDuration("AI_USAGE_WRITE_TIMEOUT_SECONDS", 5*time.Second,
				&problems),
		},
		Web: WebConfig{
			BackofficeURL: getString("WEB_BACKOFFICE_URL", "http://localhost:3000"),
			WebAppURL:     getString("WEB_WEBAPP_URL", "http://localhost:3001"),
		},
		Catalog: CatalogConfig{
			DefaultPageSize:                 getInt("CATALOG_DEFAULT_PAGE_SIZE", 50, &problems),
			MaxPageSize:                     getInt("CATALOG_MAX_PAGE_SIZE", 200, &problems),
			SearchTopK:                      getInt("CATALOG_SEARCH_TOP_K", 10, &problems),
			SearchOverFetchFactor:           getInt("CATALOG_SEARCH_OVER_FETCH_FACTOR", 4, &problems),
			SearchMaxFetch:                  getInt("CATALOG_SEARCH_MAX_FETCH", 2000, &problems),
			SearchProbes:                    getInt("CATALOG_SEARCH_IVFFLAT_PROBES", 10, &problems),
			SearchRRFK:                      getInt("CATALOG_SEARCH_RRF_K", 60, &problems),
			EmbeddingBatchSize:              getInt("CATALOG_EMBEDDING_BATCH_SIZE", 200, &problems),
			MatchMinConfidencePercent:       getInt("CATALOG_MATCH_MIN_CONFIDENCE_PERCENT", 55, &problems),
			MatchAmbiguityMarginPercent:     getInt("CATALOG_MATCH_AMBIGUITY_MARGIN_PERCENT", 5, &problems),
			MatchCoverageWeightPercent:      getInt("CATALOG_MATCH_COVERAGE_WEIGHT_PERCENT", 75, &problems),
			MatchSimilarityFloorPercent:     getInt("CATALOG_MATCH_SIMILARITY_FLOOR_PERCENT", 25, &problems),
			MatchSimilarityCeilingPercent:   getInt("CATALOG_MATCH_SIMILARITY_CEILING_PERCENT", 90, &problems),
			MatchHighConfidencePercent:      getInt("CATALOG_MATCH_HIGH_CONFIDENCE_PERCENT", 80, &problems),
			MatchReviewFloorPercent:         getInt("CATALOG_MATCH_REVIEW_FLOOR_PERCENT", 40, &problems),
			MatchReviewMaxLines:             getInt("CATALOG_MATCH_REVIEW_MAX_LINES", 0, &problems),
			AlternativeSuggestionBatch:      getInt("CATALOG_ALTERNATIVE_SUGGESTION_BATCH", 0, &problems),
			AlternativeSuggestionCandidates: getInt("CATALOG_ALTERNATIVE_SUGGESTION_CANDIDATES", 3, &problems),
			CorrectionSimilarityPercent:     getInt("QUOTE_CORRECTION_SIMILARITY_PERCENT", 80, &problems),
		},
		Reports: ReportsConfig{
			MaxRangeDays: getInt("REPORTS_MAX_RANGE_DAYS", 366, &problems),
		},
		Storage: StorageConfig{
			Provider:        StorageProvider(getString("STORAGE_PROVIDER", string(StorageProviderLocal))),
			Dir:             getString("STORAGE_LOCAL_DIR", "./.storage"),
			APIBaseURL:      getString("STORAGE_LOCAL_API_BASE_URL", "http://localhost:8000"),
			SigningSecret:   getString("STORAGE_LOCAL_SIGNING_SECRET", ""),
			Endpoint:        getString("STORAGE_ENDPOINT", ""),
			Region:          getString("STORAGE_REGION", ""),
			Bucket:          getString("STORAGE_BUCKET", ""),
			AccessKey:       getString("STORAGE_ACCESS_KEY", ""),
			SecretKey:       getString("STORAGE_SECRET_KEY", ""),
			MaxFileSize:     int64(getInt("STORAGE_MAX_FILE_SIZE_BYTES", 10*1024*1024, &problems)),
			SignedURLExpiry: getDuration("STORAGE_SIGNED_URL_EXPIRY_MINUTES", 15*time.Minute, &problems),
		},
		RateLimit: RateLimitConfig{
			Enabled:             getBool("RATE_LIMIT_ENABLED", true, &problems),
			Window:              getDuration("RATE_LIMIT_WINDOW_SECONDS", time.Minute, &problems),
			Global:              getInt("RATE_LIMIT_GLOBAL_MAX", 300, &problems),
			Credentials:         getInt("RATE_LIMIT_CREDENTIALS_MAX", 10, &problems),
			Signup:              getInt("RATE_LIMIT_SIGNUP_MAX", 5, &problems),
			Mail:                getInt("RATE_LIMIT_MAIL_MAX", 5, &problems),
			AI:                  getInt("RATE_LIMIT_AI_MAX", 10, &problems),
			ContactVerification: getInt("RATE_LIMIT_CONTACT_VERIFICATION_MAX", 5, &problems),
			Profile:             getInt("RATE_LIMIT_PROFILE_MAX", 10, &problems),
			MailPerAddress:      getInt("RATE_LIMIT_MAIL_PER_ADDRESS_MAX", 3, &problems),
			TrustedProxyHops:    getInt("RATE_LIMIT_TRUSTED_PROXY_HOPS", 0, &problems),
			TrustedProxies:      getCIDRs("RATE_LIMIT_TRUSTED_PROXY_CIDRS", &problems),
		},
		RFQ: RFQConfig{
			QueueStaleAfter:    getDuration("QUEUE_STALE_AFTER_DAYS", 7*24*time.Hour, &problems),
			MaxTextCharacters:  getInt("RFQ_MAX_TEXT_CHARACTERS", 20000, &problems),
			MaxItems:           getInt("RFQ_MAX_ITEMS", 200, &problems),
			MaxSpreadsheetRows: getInt("RFQ_MAX_SPREADSHEET_ROWS", 500, &problems),
			PipelineTimeout:    getDuration("RFQ_PIPELINE_TIMEOUT_SECONDS", 165*time.Second, &problems),
			InlinePipelineTimeout: getDuration("RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS",
				75*time.Second, &problems),
			SplitOrderWindow: getDuration("RFQ_SPLIT_ORDER_WINDOW_MINUTES", 60*time.Minute, &problems),
			IntakeWindowIdle: getDuration("RFQ_INTAKE_WINDOW_IDLE_SECONDS", 90*time.Second, &problems),
			IntakeWindowMax:  getDuration("RFQ_INTAKE_WINDOW_MAX_SECONDS", 300*time.Second, &problems),
			AutoQuoteEnabled: getBool("RFQ_AUTO_QUOTE_ENABLED", false, &problems),
		},
		QuoteCorrection: QuoteCorrectionConfig{
			SimilarityPercent:         getInt("QUOTE_CORRECTION_SIMILARITY_PERCENT", 80, &problems),
			MaxPatternsPerAccount:     getInt("QUOTE_CORRECTION_MAX_PATTERNS_PER_ACCOUNT", 1000, &problems),
			MaxInterpretationExamples: getInt("QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES", 3, &problems),
			ProcessingBatchSize:       getInt("QUOTE_CORRECTION_PROCESSING_BATCH_SIZE", 100, &problems),
			SynonymMinSupport:         getInt("QUOTE_CORRECTION_SYNONYM_MIN_SUPPORT", 3, &problems),
		},
		QuoteLogo: QuoteLogoConfig{
			FetchTimeout: getDuration("QUOTE_LOGO_FETCH_TIMEOUT_SECONDS", 3*time.Second, &problems),
			MaxSizeBytes: int64(getInt("QUOTE_LOGO_MAX_SIZE_BYTES", 2*1024*1024, &problems)),
			MaxPixels:    int64(getInt("QUOTE_LOGO_MAX_PIXELS", 12_000_000, &problems)),
			MaxRedirects: getInt("QUOTE_LOGO_MAX_REDIRECTS", 3, &problems),
		},
		QuoteQuality: QuoteQualityConfig{
			ProcessingBatchSize: getInt("QUOTE_QUALITY_PROCESSING_BATCH_SIZE", 100, &problems),
		},
		QuoteArchive: QuoteArchiveConfig{
			InactiveAfter: getDuration("QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS", 30*24*time.Hour,
				&problems),
			ExpiredSentAfter: getDuration("QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS", 7*24*time.Hour, &problems),
			ClosedAfter: getDuration("QUOTE_AUTO_ARCHIVE_CLOSED_DAYS", 30*24*time.Hour,
				&problems),
			BatchSize: getInt("QUOTE_AUTO_ARCHIVE_BATCH_SIZE", 100, &problems),
		},
		QuoteFollowup: QuoteFollowupConfig{
			SellerIdleAfter: getDuration("QUOTE_FOLLOWUP_SELLER_IDLE_DAYS", 3*24*time.Hour,
				&problems),
			CustomerSilentAfter: getDuration("QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS", 3*24*time.Hour,
				&problems),
			BatchSize: getInt("QUOTE_FOLLOWUP_BATCH_SIZE", 100, &problems),
		},
		Conversation: ConversationConfig{
			OrderChoiceIdle:   getDuration("WHATSAPP_ORDER_CHOICE_IDLE_HOURS", 6*time.Hour, &problems),
			OrderChoiceExpiry: getDuration("WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS", 24*time.Hour, &problems),
			WindowReset:       getDuration("CONVERSATION_WINDOW_RESET_SECONDS", 120*time.Second, &problems),
			WindowMax:         getDuration("CONVERSATION_WINDOW_MAX_SECONDS", 600*time.Second, &problems),
			ContextMessages:   getInt("CONVERSATION_CONTEXT_MESSAGES", 10, &problems),
			TickerInterval:    getDuration("CONVERSATION_TICKER_SECONDS", 30*time.Second, &problems),
			MaxAttempts:       getInt("CONVERSATION_MAX_ATTEMPTS", 3, &problems),
			ProcessingTimeout: getDuration("CONVERSATION_PROCESSING_TIMEOUT_SECONDS", 600*time.Second,
				&problems),
			SweepBatchSize: getInt("CONVERSATION_SWEEP_BATCH_SIZE", 100, &problems),
			AutoAcceptMinConfidencePercent: getInt("CONVERSATION_AUTO_ACCEPT_MIN_CONFIDENCE_PERCENT",
				85, &problems),
			AcceptReviewMinConfidencePercent: getInt("CONVERSATION_ACCEPT_REVIEW_MIN_CONFIDENCE_PERCENT",
				60, &problems),
			AutoAcceptMaxWords: getInt("CONVERSATION_AUTO_ACCEPT_MAX_WORDS", 8, &problems),
		},
		Attachment: AttachmentConfig{
			ExtractionRFQBatchSize: getInt("ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE", 5, &problems),
			ExtractionReclaimAfter: getDuration("ATTACHMENT_EXTRACTION_RECLAIM_MINUTES",
				15*time.Minute, &problems),
		},
		Job: JobConfig{
			Timeout: getDuration("JOB_TIMEOUT_MINUTES", 30*time.Minute, &problems),
		},
		Branch: BranchConfig{
			DefaultExpiryDays: getInt("BRANCH_DEFAULT_EXPIRY_DAYS", 7, &problems),
		},
		CatalogImport: SpreadsheetImportConfig{
			MaxBytes: int64(getInt("CATALOG_IMPORT_MAX_BYTES", defaultCatalogImportMaxBytes, &problems)),
		},
		PriceImport: SpreadsheetImportConfig{
			MaxBytes: int64(getInt("PRICE_IMPORT_MAX_BYTES", defaultPriceImportMaxBytes, &problems)),
		},
		Channel: ChannelConfig{
			EncryptionKey: getBase64Key("CHANNEL_CONFIG_ENCRYPTION_KEY", channelKeyLength, &problems),
			HealthWindow:  getDuration("CHANNEL_HEALTH_WINDOW_DAYS", 7*24*time.Hour, &problems),
		},
		WhatsApp: WhatsAppConfig{
			AppSecret:         getString("WHATSAPP_APP_SECRET", ""),
			SignupAppID:       getString("WHATSAPP_SIGNUP_APP_ID", ""),
			SignupConfigID:    getString("WHATSAPP_SIGNUP_CONFIG_ID", ""),
			SignupVerifyToken: getString("WHATSAPP_SIGNUP_VERIFY_TOKEN", ""),
			GraphAPIVersion:   getString("WHATSAPP_GRAPH_API_VERSION", "v25.0"),
			RequestTimeout:    getDuration("WHATSAPP_REQUEST_TIMEOUT_SECONDS", 10*time.Second, &problems),
			WebhookMaxBytes:   int64(getInt("WHATSAPP_WEBHOOK_MAX_BYTES", 1*1024*1024, &problems)),
			QuoteTemplate:     getString("WHATSAPP_QUOTE_TEMPLATE", ""),
			FollowupTemplate:  getString("WHATSAPP_FOLLOWUP_TEMPLATE", ""),
			TemplateLanguage:  getString("WHATSAPP_QUOTE_TEMPLATE_LANGUAGE", "es_AR"),
		},
		Gmail: GmailConfig{
			ClientID:       getString("GMAIL_OAUTH_CLIENT_ID", ""),
			ClientSecret:   getString("GMAIL_OAUTH_CLIENT_SECRET", ""),
			RedirectURL:    getString("GMAIL_OAUTH_REDIRECT_URL", ""),
			RequestTimeout: getDuration("GMAIL_REQUEST_TIMEOUT_SECONDS", 30*time.Second, &problems),
			PollInterval:   getDuration("GMAIL_POLL_INTERVAL_SECONDS", 30*time.Second, &problems),
			StateTTL:       getDuration("GMAIL_OAUTH_STATE_TTL_MINUTES", 10*time.Minute, &problems),
			MaxRawBytes:    int64(getInt("GMAIL_MAX_RAW_BYTES", 50*1024*1024, &problems)),
			MaxJSONBytes:   int64(getInt("GMAIL_MAX_JSON_BYTES", 72*1024*1024, &problems)),
			MaxParts:       getInt("GMAIL_MAX_MIME_PARTS", 200, &problems),
			SignatureImageMaxBytes: int64(getInt("GMAIL_SIGNATURE_IMAGE_MAX_BYTES", 64*1024,
				&problems)),
		},
		ARCA: ARCASetupConfig{
			EncryptionKey:  getBase64Key("ARCA_SETUP_ENCRYPTION_KEY", channelKeyLength, &problems),
			Timeout:        getDuration("ARCA_SETUP_TIMEOUT_SECONDS", 10*time.Second, &problems),
			IssueTimeout:   getDuration("ARCA_ISSUE_TIMEOUT_SECONDS", 25*time.Second, &problems),
			ReconcileAfter: getDuration("INVOICE_PENDING_RECONCILE_SECONDS", 300*time.Second, &problems),
			Environment:    getString("ARCA_ENVIRONMENT", ARCAEnvironmentHomologation),
			ReceiverIDThreshold: getPositiveDecimal("INVOICE_RECEIVER_ID_THRESHOLD_AMOUNT",
				defaultReceiverIDThreshold, &problems),
		},
	}

	if cfg.ARCA.IssueTimeout <= cfg.ARCA.Timeout || cfg.ARCA.IssueTimeout >= cfg.Server.WriteTimeout {
		problems = append(problems, "ARCA_ISSUE_TIMEOUT_SECONDS must exceed ARCA_SETUP_TIMEOUT_SECONDS and stay below SERVER_WRITE_TIMEOUT_SECONDS")
	}
	if cfg.ARCA.Environment != ARCAEnvironmentHomologation && cfg.ARCA.Environment != ARCAEnvironmentProduction {
		problems = append(problems, fmt.Sprintf("ARCA_ENVIRONMENT must be %q or %q, got %q",
			ARCAEnvironmentHomologation, ARCAEnvironmentProduction, cfg.ARCA.Environment))
	}
	if cfg.ARCA.ReconcileAfter <= cfg.ARCA.IssueTimeout {
		problems = append(problems, "INVOICE_PENDING_RECONCILE_SECONDS must exceed ARCA_ISSUE_TIMEOUT_SECONDS")
	}
	if cfg.Database.URL == "" {
		problems = append(problems, "DATABASE_URL is required")
	}
	if cfg.ARCA.Timeout <= 0 || cfg.ARCA.Timeout > 15*time.Second {
		problems = append(problems, "ARCA_SETUP_TIMEOUT_SECONDS must be between 1 and 15")
	}
	if cfg.Database.AdminURL == "" {
		problems = append(problems, "DATABASE_ADMIN_URL is required")
	}
	if cfg.Database.MinConns > cfg.Database.MaxConns {
		problems = append(problems, fmt.Sprintf("DB_MIN_CONNS (%d) exceeds DB_MAX_CONNS (%d)",
			cfg.Database.MinConns, cfg.Database.MaxConns))
	}
	if len(cfg.Auth.JWTSecret) < minJWTSecretLength {
		problems = append(problems, fmt.Sprintf("AUTH_JWT_SECRET must be at least %d characters, got %d",
			minJWTSecretLength, len(cfg.Auth.JWTSecret)))
	}
	if cfg.Branch.DefaultExpiryDays <= 0 {
		problems = append(problems, "BRANCH_DEFAULT_EXPIRY_DAYS must be greater than zero")
	} else if cfg.Branch.DefaultExpiryDays > maxBranchExpiryDays {
		problems = append(problems, "BRANCH_DEFAULT_EXPIRY_DAYS must not exceed 365")
	}
	if cfg.CatalogImport.MaxBytes <= 0 {
		problems = append(problems, "CATALOG_IMPORT_MAX_BYTES must be greater than zero")
	}
	if cfg.PriceImport.MaxBytes <= 0 {
		problems = append(problems, "PRICE_IMPORT_MAX_BYTES must be greater than zero")
	}

	if cfg.Auth.PasswordMinLength < 8 {
		problems = append(problems, fmt.Sprintf("AUTH_PASSWORD_MIN_LENGTH must be at least 8, got %d",
			cfg.Auth.PasswordMinLength))
	}
	if cfg.Auth.PasswordResetTTL <= 0 {
		problems = append(problems, "AUTH_PASSWORD_RESET_TTL_MINUTES must be greater than zero")
	}
	if cfg.Auth.VerificationTTL <= 0 {
		problems = append(problems, "AUTH_EMAIL_VERIFICATION_TTL_HOURS must be greater than zero")
	}
	if cfg.Auth.InviteTTL <= 0 {
		problems = append(problems, "AUTH_INVITE_TTL_HOURS must be greater than zero")
	}
	if cfg.Signup.InviteTTL <= 0 {
		problems = append(problems, "SIGNUP_INVITE_TTL_DAYS must be greater than zero")
	}
	// Demanding a confirmed address while the only transport writes to a log would lock
	// every user out of an environment nobody can receive mail in.
	if cfg.Auth.RequireVerifiedEmail && cfg.Mail.Provider == MailProviderConsole {
		problems = append(problems, "AUTH_REQUIRE_VERIFIED_EMAIL needs a mail provider that "+
			"delivers: the console transport only writes to the log")
	}
	// The console transport reaches nothing, so it needs no sender of its own; a real one
	// cannot start without the address and credentials it authenticates with.
	switch cfg.Mail.Provider {
	case MailProviderConsole:
		if cfg.Mail.FromAddress == "" {
			cfg.Mail.FromAddress = "no-reply@coti.local"
		}
	case MailProviderSMTP:
		required := []struct{ key, value string }{
			{"MAIL_FROM_ADDRESS", cfg.Mail.FromAddress},
			{"MAIL_SMTP_HOST", cfg.Mail.SMTPHost},
			{"MAIL_SMTP_USERNAME", cfg.Mail.SMTPUsername},
			{"MAIL_SMTP_PASSWORD", cfg.Mail.SMTPPassword},
		}
		for _, r := range required {
			if r.value == "" {
				problems = append(problems, r.key+" is required when MAIL_PROVIDER is "+
					string(MailProviderSMTP))
			}
		}
		if cfg.Mail.SMTPPort <= 0 {
			problems = append(problems, fmt.Sprintf("MAIL_SMTP_PORT must be greater than zero, got %d",
				cfg.Mail.SMTPPort))
		}
		if cfg.Mail.SMTPTimeout <= 0 {
			problems = append(problems, "MAIL_SMTP_TIMEOUT_SECONDS must be greater than zero")
		}
	default:
		problems = append(problems, fmt.Sprintf("MAIL_PROVIDER must be %q or %q, got %q",
			MailProviderConsole, MailProviderSMTP, cfg.Mail.Provider))
	}

	problems = append(problems, cfg.AI.problems()...)
	problems = append(problems, cfg.QuoteLogo.problems()...)
	problems = append(problems, cfg.Reports.problems()...)
	problems = append(problems, cfg.Storage.problems()...)
	problems = append(problems, cfg.WhatsApp.problems()...)
	if cfg.WhatsApp.SignupEnabled() && len(cfg.Channel.EncryptionKey) == 0 {
		problems = append(problems, "CHANNEL_CONFIG_ENCRYPTION_KEY is required when WhatsApp Embedded Signup is configured")
	}
	problems = append(problems, cfg.Gmail.problems()...)
	if cfg.Gmail.Enabled() && len(cfg.Channel.EncryptionKey) == 0 {
		problems = append(problems, "CHANNEL_CONFIG_ENCRYPTION_KEY is required when Gmail is configured")
	}

	// A base URL missing its scheme or host yields recovery links that go nowhere, and the
	// only symptom is a user reporting that the mail does not work.
	if u, err := url.Parse(cfg.Web.BackofficeURL); err != nil || u.Scheme == "" || u.Host == "" {
		problems = append(problems, fmt.Sprintf(
			"WEB_BACKOFFICE_URL must be an absolute URL with a scheme and host, got %q",
			cfg.Web.BackofficeURL))
	}
	if u, err := url.Parse(cfg.Web.WebAppURL); err != nil || u.Scheme == "" || u.Host == "" {
		problems = append(problems, fmt.Sprintf(
			"WEB_WEBAPP_URL must be an absolute URL with a scheme and host, got %q",
			cfg.Web.WebAppURL))
	}

	if cfg.Catalog.DefaultPageSize < 1 {
		problems = append(problems, fmt.Sprintf("CATALOG_DEFAULT_PAGE_SIZE must be at least 1, got %d",
			cfg.Catalog.DefaultPageSize))
	}
	if cfg.Catalog.DefaultPageSize > cfg.Catalog.MaxPageSize {
		problems = append(problems, fmt.Sprintf("CATALOG_DEFAULT_PAGE_SIZE (%d) exceeds CATALOG_MAX_PAGE_SIZE (%d)",
			cfg.Catalog.DefaultPageSize, cfg.Catalog.MaxPageSize))
	}
	catalogFloors := []struct {
		key   string
		value int
		floor int
	}{
		// Two, not one: a single candidate leaves matching with no runner-up, so every line
		// above the confidence floor would read as decided and AMBIGUOUS could never happen.
		{"CATALOG_SEARCH_TOP_K", cfg.Catalog.SearchTopK, 2},
		// Below 1 the search would ask for fewer rows than the caller wants, which is the
		// shortfall the factor exists to prevent.
		{"CATALOG_SEARCH_OVER_FETCH_FACTOR", cfg.Catalog.SearchOverFetchFactor, 1},
		{"CATALOG_SEARCH_MAX_FETCH", cfg.Catalog.SearchMaxFetch, 1},
		{"CATALOG_SEARCH_IVFFLAT_PROBES", cfg.Catalog.SearchProbes, 1},
		{"CATALOG_SEARCH_RRF_K", cfg.Catalog.SearchRRFK, 1},
		{"CATALOG_EMBEDDING_BATCH_SIZE", cfg.Catalog.EmbeddingBatchSize, 1},
	}
	for _, f := range catalogFloors {
		if f.value < f.floor {
			problems = append(problems, fmt.Sprintf("%s must be at least %d, got %d",
				f.key, f.floor, f.value))
		}
	}
	// A run bounded at nothing would hold its lock until the process is killed, and every later
	// firing would do nothing while it waited.
	if cfg.Job.Timeout <= 0 {
		problems = append(problems, "JOB_TIMEOUT_MINUTES must be greater than zero")
	}
	if cfg.RFQ.MaxTextCharacters <= 0 {
		problems = append(problems, "RFQ_MAX_TEXT_CHARACTERS must be greater than zero")
	}
	if cfg.RFQ.MaxItems <= 0 {
		problems = append(problems, "RFQ_MAX_ITEMS must be greater than zero")
	}
	if cfg.RFQ.MaxSpreadsheetRows <= 0 {
		problems = append(problems, "RFQ_MAX_SPREADSHEET_ROWS must be greater than zero")
	}
	if cfg.RFQ.PipelineTimeout <= 0 {
		problems = append(problems, "RFQ_PIPELINE_TIMEOUT_SECONDS must be greater than zero")
	}
	if cfg.RFQ.SplitOrderWindow <= 0 {
		problems = append(problems, "RFQ_SPLIT_ORDER_WINDOW_MINUTES must be greater than zero")
	}
	if cfg.Channel.HealthWindow <= 0 {
		problems = append(problems, "CHANNEL_HEALTH_WINDOW_DAYS must be greater than zero")
	}
	if cfg.RFQ.IntakeWindowIdle <= 0 {
		problems = append(problems, "RFQ_INTAKE_WINDOW_IDLE_SECONDS must be greater than zero")
	}
	if cfg.RFQ.IntakeWindowMax < cfg.RFQ.IntakeWindowIdle {
		problems = append(problems, "RFQ_INTAKE_WINDOW_MAX_SECONDS must be at least RFQ_INTAKE_WINDOW_IDLE_SECONDS")
	}
	if cfg.RFQ.InlinePipelineTimeout <= 0 {
		problems = append(problems, "RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS must be greater than zero")
	} else if cfg.RFQ.InlinePipelineTimeout >= cfg.Server.WriteTimeout {
		// A pipeline allowed to outlast the response budget has its answer cut off mid-write,
		// which the client reads as a broken connection rather than as a model that timed out.
		problems = append(problems, fmt.Sprintf(
			"RFQ_INLINE_PIPELINE_TIMEOUT_SECONDS (%s) must be below SERVER_WRITE_TIMEOUT_SECONDS (%s)",
			cfg.RFQ.InlinePipelineTimeout, cfg.Server.WriteTimeout))
	}
	/*
	 * The platform in front gives up on us at EdgeTimeout, and nothing here can extend it. If our
	 * own budget is the larger one it never fires: the caller gets a severed connection instead of
	 * an answer, and — worse — the handler is cancelled mid-flight, so the code that records the
	 * failure cannot run either. An order is then left looking like it is still being worked.
	 *
	 * Zero means nothing is in front of us, which is the local case.
	 */
	if cfg.Server.EdgeTimeout > 0 && cfg.Server.WriteTimeout >= cfg.Server.EdgeTimeout {
		problems = append(problems, fmt.Sprintf(
			"SERVER_WRITE_TIMEOUT_SECONDS (%s) must be below SERVER_EDGE_TIMEOUT_SECONDS (%s), "+
				"or the platform cuts the connection before this server can answer",
			cfg.Server.WriteTimeout, cfg.Server.EdgeTimeout))
	}
	if cfg.QuoteCorrection.MaxPatternsPerAccount < 1 {
		problems = append(problems, "QUOTE_CORRECTION_MAX_PATTERNS_PER_ACCOUNT must be greater than zero")
	}
	if cfg.QuoteCorrection.MaxInterpretationExamples < 0 {
		problems = append(problems, "QUOTE_CORRECTION_MAX_INTERPRETATION_EXAMPLES must be zero or more")
	}
	if cfg.QuoteCorrection.ProcessingBatchSize < 1 {
		problems = append(problems, "QUOTE_CORRECTION_PROCESSING_BATCH_SIZE must be greater than zero")
	}
	if cfg.QuoteCorrection.SynonymMinSupport < 2 {
		problems = append(problems, "QUOTE_CORRECTION_SYNONYM_MIN_SUPPORT must be at least 2: one correction is not a repetition")
	}
	if cfg.QuoteQuality.ProcessingBatchSize < 1 {
		problems = append(problems, "QUOTE_QUALITY_PROCESSING_BATCH_SIZE must be greater than zero")
	}
	if cfg.QuoteArchive.InactiveAfter <= 0 {
		problems = append(problems, "QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS must be greater than zero")
	}
	if cfg.QuoteArchive.ExpiredSentAfter < 0 {
		problems = append(problems, "QUOTE_AUTO_ARCHIVE_EXPIRED_SENT_DAYS must be zero or greater")
	}
	if cfg.QuoteArchive.ClosedAfter <= 0 {
		problems = append(problems, "QUOTE_AUTO_ARCHIVE_CLOSED_DAYS must be greater than zero")
	}
	if cfg.QuoteArchive.BatchSize < 1 {
		problems = append(problems, "QUOTE_AUTO_ARCHIVE_BATCH_SIZE must be greater than zero")
	}
	if cfg.RFQ.QueueStaleAfter <= 0 {
		problems = append(problems, "QUEUE_STALE_AFTER_DAYS must be greater than zero")
	}
	// A quote has to be flagged before the archive sweep can put it away.
	if cfg.QuoteFollowup.SellerIdleAfter <= 0 {
		problems = append(problems, "QUOTE_FOLLOWUP_SELLER_IDLE_DAYS must be greater than zero")
	} else if cfg.QuoteArchive.InactiveAfter > 0 &&
		cfg.QuoteFollowup.SellerIdleAfter >= cfg.QuoteArchive.InactiveAfter {
		problems = append(problems,
			"QUOTE_FOLLOWUP_SELLER_IDLE_DAYS must be less than QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS")
	}
	if cfg.QuoteFollowup.CustomerSilentAfter <= 0 {
		problems = append(problems, "QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS must be greater than zero")
	} else if cfg.QuoteArchive.InactiveAfter > 0 &&
		cfg.QuoteFollowup.CustomerSilentAfter >= cfg.QuoteArchive.InactiveAfter {
		problems = append(problems,
			"QUOTE_FOLLOWUP_CUSTOMER_SILENT_DAYS must be less than QUOTE_AUTO_ARCHIVE_INACTIVE_DAYS")
	}
	if cfg.QuoteFollowup.BatchSize < 1 {
		problems = append(problems, "QUOTE_FOLLOWUP_BATCH_SIZE must be greater than zero")
	}
	if cfg.Conversation.WindowReset <= 0 {
		problems = append(problems, "CONVERSATION_WINDOW_RESET_SECONDS must be greater than zero")
	}
	if cfg.Conversation.OrderChoiceIdle <= 0 {
		problems = append(problems, "WHATSAPP_ORDER_CHOICE_IDLE_HOURS must be greater than zero")
	}
	if cfg.Conversation.OrderChoiceExpiry <= 0 {
		problems = append(problems, "WHATSAPP_ORDER_CHOICE_EXPIRY_HOURS must be greater than zero")
	}
	if cfg.Conversation.WindowMax <= cfg.Conversation.WindowReset {
		problems = append(problems,
			"CONVERSATION_WINDOW_MAX_SECONDS must be greater than CONVERSATION_WINDOW_RESET_SECONDS")
	}
	if cfg.Conversation.ContextMessages < 0 {
		problems = append(problems, "CONVERSATION_CONTEXT_MESSAGES must be zero or more")
	}
	if cfg.Conversation.TickerInterval <= 0 {
		problems = append(problems, "CONVERSATION_TICKER_SECONDS must be greater than zero")
	}
	if cfg.Conversation.MaxAttempts < 1 {
		problems = append(problems, "CONVERSATION_MAX_ATTEMPTS must be greater than zero")
	}
	if cfg.Conversation.ProcessingTimeout <= 0 {
		problems = append(problems, "CONVERSATION_PROCESSING_TIMEOUT_SECONDS must be greater than zero")
	}
	if cfg.Conversation.ProcessingTimeout > 0 &&
		cfg.Conversation.ProcessingTimeout <= cfg.Conversation.TickerInterval {
		problems = append(problems,
			"CONVERSATION_PROCESSING_TIMEOUT_SECONDS must be greater than CONVERSATION_TICKER_SECONDS")
	}
	// The scheduled backstop runs a batch inside one job run.
	if cfg.Job.Timeout > 0 && cfg.Conversation.ProcessingTimeout >= cfg.Job.Timeout {
		problems = append(problems,
			"CONVERSATION_PROCESSING_TIMEOUT_SECONDS must be below JOB_TIMEOUT_MINUTES")
	}
	if cfg.Conversation.SweepBatchSize < 1 {
		problems = append(problems, "CONVERSATION_SWEEP_BATCH_SIZE must be greater than zero")
	}
	if auto := cfg.Conversation.AutoAcceptMinConfidencePercent; auto < 0 || auto > 100 {
		problems = append(problems,
			"CONVERSATION_AUTO_ACCEPT_MIN_CONFIDENCE_PERCENT must be between 0 and 100")
	}
	if review := cfg.Conversation.AcceptReviewMinConfidencePercent; review < 0 ||
		review > cfg.Conversation.AutoAcceptMinConfidencePercent {
		problems = append(problems, "CONVERSATION_ACCEPT_REVIEW_MIN_CONFIDENCE_PERCENT must be "+
			"between 0 and CONVERSATION_AUTO_ACCEPT_MIN_CONFIDENCE_PERCENT")
	}
	if cfg.Conversation.AutoAcceptMaxWords < 1 {
		problems = append(problems, "CONVERSATION_AUTO_ACCEPT_MAX_WORDS must be greater than zero")
	}
	if cfg.Attachment.ExtractionRFQBatchSize < 1 {
		problems = append(problems, "ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE must be greater than zero")
	}
	if cfg.Attachment.ExtractionReclaimAfter <= 0 {
		problems = append(problems, "ATTACHMENT_EXTRACTION_RECLAIM_MINUTES must be greater than zero")
	}
	// Every order in a batch costs a model call, so a full batch can run for the batch size times
	// the pipeline budget. Past the reclaim window the run's own claims expire while it still
	// holds them, and the next firing extracts the same orders again — paying twice and writing
	// two drafts. The batch is what gives way, because the other two are bounded elsewhere.
	if cfg.Attachment.ExtractionRFQBatchSize > 0 && cfg.RFQ.PipelineTimeout > 0 &&
		cfg.Attachment.ExtractionReclaimAfter > 0 {
		worst := time.Duration(cfg.Attachment.ExtractionRFQBatchSize) * cfg.RFQ.PipelineTimeout
		if worst > cfg.Attachment.ExtractionReclaimAfter {
			problems = append(problems, fmt.Sprintf(
				"ATTACHMENT_EXTRACTION_RFQ_BATCH_SIZE (%d) times RFQ_PIPELINE_TIMEOUT_SECONDS (%s) "+
					"is %s, which must not exceed ATTACHMENT_EXTRACTION_RECLAIM_MINUTES (%s)",
				cfg.Attachment.ExtractionRFQBatchSize, cfg.RFQ.PipelineTimeout, worst,
				cfg.Attachment.ExtractionReclaimAfter))
		}
	}

	catalogPercents := []struct {
		key   string
		value int
	}{
		{"CATALOG_MATCH_MIN_CONFIDENCE_PERCENT", cfg.Catalog.MatchMinConfidencePercent},
		{"CATALOG_MATCH_AMBIGUITY_MARGIN_PERCENT", cfg.Catalog.MatchAmbiguityMarginPercent},
		{"CATALOG_MATCH_COVERAGE_WEIGHT_PERCENT", cfg.Catalog.MatchCoverageWeightPercent},
		{"CATALOG_MATCH_SIMILARITY_FLOOR_PERCENT", cfg.Catalog.MatchSimilarityFloorPercent},
		{"CATALOG_MATCH_SIMILARITY_CEILING_PERCENT", cfg.Catalog.MatchSimilarityCeilingPercent},
		{"CATALOG_MATCH_HIGH_CONFIDENCE_PERCENT", cfg.Catalog.MatchHighConfidencePercent},
		{"CATALOG_MATCH_REVIEW_FLOOR_PERCENT", cfg.Catalog.MatchReviewFloorPercent},
		{"QUOTE_CORRECTION_SIMILARITY_PERCENT", cfg.QuoteCorrection.SimilarityPercent},
	}
	for _, p := range catalogPercents {
		if p.value < 0 || p.value > 100 {
			problems = append(problems, fmt.Sprintf("%s must be between 0 and 100, got %d",
				p.key, p.value))
		}
	}
	if cfg.Catalog.MatchSimilarityFloorPercent >= cfg.Catalog.MatchSimilarityCeilingPercent {
		problems = append(problems, fmt.Sprintf(
			"CATALOG_MATCH_SIMILARITY_FLOOR_PERCENT (%d) must be below "+
				"CATALOG_MATCH_SIMILARITY_CEILING_PERCENT (%d)",
			cfg.Catalog.MatchSimilarityFloorPercent, cfg.Catalog.MatchSimilarityCeilingPercent))
	}
	if cfg.Catalog.MatchHighConfidencePercent < cfg.Catalog.MatchMinConfidencePercent {
		problems = append(problems, fmt.Sprintf(
			"CATALOG_MATCH_HIGH_CONFIDENCE_PERCENT (%d) must not be below "+
				"CATALOG_MATCH_MIN_CONFIDENCE_PERCENT (%d)",
			cfg.Catalog.MatchHighConfidencePercent, cfg.Catalog.MatchMinConfidencePercent))
	}
	if cfg.Catalog.MatchReviewFloorPercent > cfg.Catalog.MatchMinConfidencePercent {
		problems = append(problems, fmt.Sprintf(
			"CATALOG_MATCH_REVIEW_FLOOR_PERCENT (%d) must not exceed "+
				"CATALOG_MATCH_MIN_CONFIDENCE_PERCENT (%d): the review settles lines under that floor",
			cfg.Catalog.MatchReviewFloorPercent, cfg.Catalog.MatchMinConfidencePercent))
	}
	if cfg.Catalog.MatchReviewMaxLines < 0 {
		problems = append(problems, fmt.Sprintf(
			"CATALOG_MATCH_REVIEW_MAX_LINES must be zero or more, got %d", cfg.Catalog.MatchReviewMaxLines))
	}
	if cfg.Catalog.AlternativeSuggestionBatch < 0 || cfg.Catalog.AlternativeSuggestionBatch > maxAlternativeSuggestionBatch {
		problems = append(problems, fmt.Sprintf("CATALOG_ALTERNATIVE_SUGGESTION_BATCH must be between 0 and %d, got %d",
			maxAlternativeSuggestionBatch, cfg.Catalog.AlternativeSuggestionBatch))
	}
	if cfg.Catalog.AlternativeSuggestionCandidates <= 0 {
		problems = append(problems, "CATALOG_ALTERNATIVE_SUGGESTION_CANDIDATES must be greater than zero")
	}
	if cfg.QuoteCorrection.SimilarityPercent == 0 {
		problems = append(problems, "QUOTE_CORRECTION_SIMILARITY_PERCENT must be greater than zero")
	}

	if cfg.RateLimit.Enabled {
		if cfg.RateLimit.Window <= 0 {
			problems = append(problems, "RATE_LIMIT_WINDOW_SECONDS must be greater than zero")
		}
		tighter := []struct {
			key   string
			value int
		}{
			{"RATE_LIMIT_CREDENTIALS_MAX", cfg.RateLimit.Credentials},
			{"RATE_LIMIT_SIGNUP_MAX", cfg.RateLimit.Signup},
			{"RATE_LIMIT_MAIL_MAX", cfg.RateLimit.Mail},
			{"RATE_LIMIT_AI_MAX", cfg.RateLimit.AI},
			{"RATE_LIMIT_CONTACT_VERIFICATION_MAX", cfg.RateLimit.ContactVerification},
			{"RATE_LIMIT_PROFILE_MAX", cfg.RateLimit.Profile},
		}
		if cfg.RateLimit.Global < 1 {
			problems = append(problems, "RATE_LIMIT_GLOBAL_MAX must be at least 1")
		}
		for _, t := range tighter {
			if t.value < 1 {
				problems = append(problems, t.key+" must be at least 1")
				continue
			}
			// A per-route allowance above the global one can never bite, so it reads as
			// protection that is not there.
			if t.value > cfg.RateLimit.Global {
				problems = append(problems, fmt.Sprintf("%s (%d) exceeds RATE_LIMIT_GLOBAL_MAX (%d), "+
					"so it can never be reached", t.key, t.value, cfg.RateLimit.Global))
			}
		}
		// Left out of the comparison above on purpose: this one is counted across callers, so
		// the per-caller global says nothing about whether it can be reached.
		if cfg.RateLimit.MailPerAddress < 1 {
			problems = append(problems, "RATE_LIMIT_MAIL_PER_ADDRESS_MAX must be at least 1")
		}
		if cfg.RateLimit.TrustedProxyHops < 0 {
			problems = append(problems, "RATE_LIMIT_TRUSTED_PROXY_HOPS cannot be negative")
		}
		// Counting hops in a header any caller could have written lets them pick their own
		// bucket, so the two settings only mean something together.
		if cfg.RateLimit.TrustedProxyHops > 0 && len(cfg.RateLimit.TrustedProxies) == 0 {
			problems = append(problems, "RATE_LIMIT_TRUSTED_PROXY_HOPS is set without "+
				"RATE_LIMIT_TRUSTED_PROXY_CIDRS: a forwarding header is only believed from a "+
				"declared proxy")
		}
		if len(cfg.RateLimit.TrustedProxies) > 0 && cfg.RateLimit.TrustedProxyHops == 0 {
			problems = append(problems, "RATE_LIMIT_TRUSTED_PROXY_CIDRS is set with "+
				"RATE_LIMIT_TRUSTED_PROXY_HOPS at 0, so the header is never read")
		}
	}

	// A production deploy pointing the request pool at the owner role would silently
	// bypass every row level security policy.
	if cfg.Environment == EnvironmentProduction && cfg.Database.URL == cfg.Database.AdminURL {
		problems = append(problems, "DATABASE_URL must differ from DATABASE_ADMIN_URL in production: "+
			"the request pool has to use the restricted role or RLS is bypassed")
	}

	if len(problems) > 0 {
		return nil, fmt.Errorf("invalid configuration:\n  - %s", strings.Join(problems, "\n  - "))
	}
	if local, err := url.Parse(cfg.CustomerPortal.BaseURL); err == nil && local.Hostname() != "" {
		cfg.CustomerAuth.PortalLocalOrigin = cfg.CustomerPortal.BaseURL
	}
	return cfg, nil
}

// IsProduction reports whether the process runs with production settings.
func (c *Config) IsProduction() bool {
	return c.Environment == EnvironmentProduction
}

func getString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func isGraphAPIVersion(value string) bool {
	major, minor, found := strings.Cut(strings.TrimSpace(value), ".")
	if !found || !strings.HasPrefix(major, "v") || len(major) == 1 || minor == "" {
		return false
	}
	if _, err := strconv.Atoi(strings.TrimPrefix(major, "v")); err != nil {
		return false
	}
	_, err := strconv.Atoi(minor)
	return err == nil
}

// getBase64Key decodes a base64 key of an exact byte width. An unset key yields nil, which the
// capability behind it reads as "not configured"; a malformed one is a startup problem, so a typo
// cannot quietly turn encryption off. The value is never echoed back — it is the key.
func getBase64Key(key string, length int, problems *[]string) []byte {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		*problems = append(*problems, key+" must be base64-encoded")
		return nil
	}
	if len(decoded) != length {
		*problems = append(*problems, fmt.Sprintf("%s must decode to %d bytes, got %d",
			key, length, len(decoded)))
		return nil
	}
	return decoded
}

// getCIDRs reads a comma-separated list of networks. Single addresses are accepted and
// widened to a /32 or /128, because "the proxy is at 10.0.0.4" is how an operator thinks.
func getCIDRs(key string, problems *[]string) []*net.IPNet {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	var networks []*net.IPNet
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			if address := net.ParseIP(entry); address != nil {
				bits := 32
				if address.To4() == nil {
					bits = 128
				}
				entry = fmt.Sprintf("%s/%d", entry, bits)
			}
		}
		_, network, err := net.ParseCIDR(entry)
		if err != nil {
			*problems = append(*problems, fmt.Sprintf("%s has an entry that is not an address "+
				"or a network: %q", key, entry))
			continue
		}
		networks = append(networks, network)
	}
	return networks
}

func getBool(key string, fallback bool, problems *[]string) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		*problems = append(*problems, fmt.Sprintf("%s must be true or false, got %q", key, raw))
		return fallback
	}
	return v
}

func getInt(key string, fallback int, problems *[]string) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		*problems = append(*problems, fmt.Sprintf("%s must be an integer, got %q", key, raw))
		return fallback
	}
	return v
}

// getPositiveDecimal reads an amount as an exact decimal; money never passes through a float.
func getPositiveDecimal(key, fallback string, problems *[]string) decimal.Decimal {
	raw := getString(key, fallback)
	v, err := decimal.NewFromString(raw)
	if err != nil || !v.IsPositive() {
		*problems = append(*problems, fmt.Sprintf("%s must be a positive amount, got %q", key, raw))
		return decimal.RequireFromString(fallback)
	}
	return v
}

// getDuration reads a plain number whose unit comes from the key's suffix, so the
// env file reads as SECONDS/MINUTES/HOURS/DAYS instead of a Go duration string.
func getDuration(key string, fallback time.Duration, problems *[]string) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		*problems = append(*problems, fmt.Sprintf("%s must be an integer, got %q", key, raw))
		return fallback
	}
	unit, err := unitFor(key)
	if err != nil {
		*problems = append(*problems, err.Error())
		return fallback
	}
	return time.Duration(n) * unit
}

func unitFor(key string) (time.Duration, error) {
	switch {
	case strings.HasSuffix(key, "_SECONDS"):
		return time.Second, nil
	case strings.HasSuffix(key, "_MINUTES"):
		return time.Minute, nil
	case strings.HasSuffix(key, "_HOURS"):
		return time.Hour, nil
	case strings.HasSuffix(key, "_DAYS"):
		return 24 * time.Hour, nil
	default:
		return 0, errors.New(key + " needs a _SECONDS, _MINUTES, _HOURS or _DAYS suffix to carry its unit")
	}
}
