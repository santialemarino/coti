//go:build integration

// Package integration drives the real router against a real PostgreSQL, so the wiring
// between middleware, handler, service and SQL is exercised the way a request exercises it.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/ai"
	"github.com/santialemarino/coti/apps/api/internal/config"
	deliveryhttp "github.com/santialemarino/coti/apps/api/internal/delivery/http"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/handler"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	invoicepdf "github.com/santialemarino/coti/apps/api/internal/pdf"
	"github.com/santialemarino/coti/apps/api/internal/ratelimit"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/secrets"
	"github.com/santialemarino/coti/apps/api/internal/services"
	storageprovider "github.com/santialemarino/coti/apps/api/internal/storage/provider"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef"

// testChannelKey is 32 bytes, so the channel sealer is enabled for the suite; the one test that
// needs a deployment with no key clears it through newEnv's mutator.
var testChannelKey = []byte(testJWTSecret)

type env struct {
	router *gin.Engine
	db     *repository.DB
	tokens *services.TokenService
	mail   *captureMailer
	// contacts holds the recovery and verification codes the API sent to customer contacts.
	contacts *captureContactMessenger
}

type rfqTestProviders struct {
	extractor domain.RFQExtractor
	embedder  domain.Embedder
	google    domain.CustomerGoogleProvider
}

// captureMailer stands in for the transport so a test can read the link that was mailed.
type captureMailer struct {
	mu   sync.Mutex
	sent []domain.EmailMessage
	err  error
}

func (m *captureMailer) Send(_ context.Context, msg domain.EmailMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, msg)
	return nil
}

// count returns how many messages the transport has been handed.
func (m *captureMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

// last returns the most recent message, or false when nothing was sent.
func (m *captureMailer) last() (domain.EmailMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return domain.EmailMessage{}, false
	}
	return m.sent[len(m.sent)-1], true
}

// newEnv builds the real router over a real database with external AI providers disabled.
func newEnv(t *testing.T, mutate ...func(*config.Config)) *env {
	t.Helper()
	return newEnvWithRFQProviders(t, rfqTestProviders{}, mutate...)
}

// newEnvWithRFQProviders lets an RFQ integration stage deterministic provider answers.
func newEnvWithRFQProviders(
	t *testing.T, providers rfqTestProviders, mutate ...func(*config.Config),
) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)

	appURL := os.Getenv("TEST_DATABASE_URL")
	adminURL := os.Getenv("TEST_DATABASE_ADMIN_URL")
	if appURL == "" || adminURL == "" {
		t.Skip("TEST_DATABASE_URL and TEST_DATABASE_ADMIN_URL are required for integration tests")
	}

	cfg := &config.Config{
		Environment:    "test",
		ClientTagRules: config.DefaultClientTagRules(),
		Auth: config.AuthConfig{
			JWTSecret:         testJWTSecret,
			AccessTTL:         15 * time.Minute,
			RefreshTTL:        12 * time.Hour,
			MaxFailedAttempts: 5,
			LockoutDuration:   15 * time.Minute,
			PasswordMinLength: 8,
			PasswordResetTTL:  time.Hour,
			VerificationTTL:   48 * time.Hour,
			InviteTTL:         168 * time.Hour,
		},
		// Open, as in development; the tests of a closed signup turn it off themselves.
		Signup: config.SignupConfig{Enabled: true, InviteTTL: 14 * 24 * time.Hour},
		CustomerAuth: config.CustomerAuthConfig{SessionTTL: 30 * 24 * time.Hour, MaxFailedAttempts: 5, LockoutDuration: 15 * time.Minute, PasswordMinLength: 12, OrderPageSize: 20, SignupTTL: 10 * time.Minute, RecoveryTTL: 15 * time.Minute, ContactVerificationTTL: 10 * time.Minute, ContactVerificationCooldown: time.Minute, ContactVerificationAttempts: 3, ProfileContactsMax: 10,
			ContactDestinationMax: 1000, ContactDestinationWindow: time.Hour, ContactFailureMax: 1000, ContactLockout: time.Hour, ContactSpamMax: 1000, ContactSpamWindow: time.Hour},
		Catalog: config.CatalogConfig{DefaultPageSize: 50, MaxPageSize: 200},
		RFQ: config.RFQConfig{
			MaxTextCharacters: 20000, MaxItems: 200, PipelineTimeout: 25 * time.Second,
			InlinePipelineTimeout: 25 * time.Second,
		},
		Branch:  config.BranchConfig{DefaultExpiryDays: 7},
		Channel: config.ChannelConfig{EncryptionKey: testChannelKey},
		// The local adapter, over a directory this test owns: uploads, links and expiry are
		// exercised for real rather than against a double.
		Storage: config.StorageConfig{
			Provider:        config.StorageProviderLocal,
			Dir:             t.TempDir(),
			APIBaseURL:      "http://api.test",
			SigningSecret:   testJWTSecret,
			MaxFileSize:     10 * 1024 * 1024,
			SignedURLExpiry: 15 * time.Minute,
		},
		Web: config.WebConfig{BackofficeURL: "https://backoffice.test",
			WebAppURL: "https://quotes.test"},
		// Off for the suite at large, so an unrelated test cannot trip an allowance. The two
		// that exercise it build their own env.
		RateLimit: config.RateLimitConfig{Enabled: false},
	}

	for _, apply := range mutate {
		apply(cfg)
	}

	db, err := repository.NewDB(context.Background(), config.DatabaseConfig{
		URL: appURL, AdminURL: adminURL, MaxConns: 4, MinConns: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute, ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewDB() = %v, want no error", err)
	}
	t.Cleanup(db.Close)

	userRepo := repository.NewUserRepository()
	branchRepo := repository.NewBranchRepository()
	userBranchRepo := repository.NewUserBranchRepository()
	channelRepo := repository.NewChannelRepository()
	accountRepo := repository.NewAccountRepository()
	refreshTokenRepo := repository.NewRefreshTokenRepository()
	tokenService := services.NewTokenService(cfg.Auth.JWTSecret, cfg.Auth.AccessTTL, nil)
	authService := services.NewAuthService(db, userRepo, branchRepo,
		refreshTokenRepo, tokenService, cfg.Auth, nil)
	mailer := &captureMailer{}
	mailService := services.NewMailService(db, mailer, repository.NewNotificationRepository(),
		accountRepo, nil)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	customerAuth := services.NewCustomerAuthService(db, repository.NewCustomerAuthRepository(), cfg.CustomerAuth, nil).WithIdentityProviders(repository.NewCustomerAuthRepository(), providers.google)
	authTokenRepo := repository.NewAuthTokenRepository()
	passwordService := services.NewPasswordService(db, userRepo, authTokenRepo,
		refreshTokenRepo, mailService, authService, quiet, cfg.Auth, cfg.Web, nil)
	verificationService := services.NewVerificationService(db, userRepo, authTokenRepo,
		mailService, quiet, cfg.Auth, cfg.Web, nil)
	userService := services.NewUserService(db, userRepo, userBranchRepo, branchRepo, authTokenRepo,
		mailService, verificationService, quiet, cfg.Auth, cfg.Web, cfg.Mail.Delivers(), nil)
	productRepo := repository.NewProductRepository()
	productService := services.NewProductService(db, productRepo,
		repository.NewProductSynonymRepository(), repository.NewProductAlternativeRepository(),
		repository.NewBranchProductRepository(), repository.NewProductPriceRepository(), cfg.Catalog)
	branchCatalogService := services.NewBranchCatalogService(db, productRepo,
		repository.NewBranchProductRepository(), repository.NewProductPriceRepository(), repository.NewQuoteRepository(), nil)
	onboardingRepo := repository.NewOnboardingRepository()
	onboardingService := services.NewOnboardingService(db, onboardingRepo)
	// Providers default to disabled; RFQ tests may inject deterministic doubles into this wiring.
	embedder := providers.embedder
	if embedder == nil {
		embedder = ai.DisabledEmbedder{}
	}
	catalogSearchService := services.NewCatalogSearchService(db, productRepo, embedder, cfg.Catalog)
	quoteRepo := repository.NewQuoteRepository()
	quoteDiscountRepo := repository.NewQuoteDiscountRepository()
	promotionRepo := repository.NewPromotionRepository()
	rfqRepo := repository.NewRFQRepository()
	quoteSendRepo := repository.NewQuoteSendRepository()
	clientRepo := repository.NewClientRepository()
	contactService := services.NewClientContactService(db, clientRepo, repository.NewClientContactRepository()).WithContactLimit(cfg.CustomerAuth.ProfileContactsMax)
	customerAuth.WithClientProfiles(contactService)
	contactMessenger := &captureContactMessenger{}
	contactVerification := services.NewClientContactVerificationService(contactService, repository.NewClientContactRepository(), contactMessenger, cfg.CustomerAuth)
	customerAuth.WithContactRecovery(contactVerification).WithContactProof(contactVerification)
	tagRepo := repository.NewTagRepository(cfg.ClientTagRules)
	extractor := providers.extractor
	if extractor == nil {
		extractor = ai.NewRFQExtractor(ai.DisabledGenerator{}, cfg.RFQ.MaxItems)
	}
	rfqService := services.NewRFQService(db, rfqRepo, quoteRepo,
		quoteSendRepo, repository.NewQuoteAIGenerationRepository(),
		channelRepo, repository.NewUserRepository(),
		extractor,
		services.NewCatalogMatchService(catalogSearchService, cfg.Catalog), quiet, cfg.RFQ).
		WithDetailReader(repository.NewRFQDetailRepository()).
		WithDiscounts(quoteDiscountRepo).
		WithPromotions(promotionRepo).
		WithPrices(repository.NewProductPriceRepository()).
		WithProductAlternatives(repository.NewProductAlternativeRepository()).
		WithHandlerDecisions(repository.NewHandlerDecisionRepository()).
		WithConversation(repository.NewMessageBatchRepository(), repository.NewQuoteMessageRepository(),
			repository.NewHandlerDecisionRepository()).
		WithClientMessages(repository.NewQuoteMessageRepository()).
		WithInvoicingEnvironment(domain.ARCAEnvironmentHomologation)
	quoteService := services.NewQuoteService(db, quoteRepo,
		repository.NewProductPriceRepository(), domain.ARCAEnvironmentHomologation, quiet).
		WithDiscountEngine(quoteDiscountRepo, promotionRepo, quoteRepo).
		WithInvoicingSwitch(repository.NewInvoicingRepository()).
		WithCatalogRecommendations(repository.NewProductAlternativeRepository()).
		WithRecommendationProducts(productRepo)
	clientService := services.NewClientService(db, clientRepo, tagRepo, quoteRepo, rfqRepo,
		quoteSendRepo).WithInvoicingEnvironment(domain.ARCAEnvironmentHomologation)
	channelSealer, err := secrets.NewAESGCM(cfg.Channel.EncryptionKey)
	if err != nil {
		t.Fatalf("NewAESGCM() = %v, want no error", err)
	}
	channelService := services.NewChannelService(db, channelRepo, channelSealer, cfg.Channel.HealthWindow)
	arcaSealer, err := secrets.NewAESGCM(nil)
	if err != nil {
		t.Fatalf("NewAESGCM() = %v, want no error", err)
	}
	invoiceService := services.NewInvoiceService(db, repository.NewInvoicingRepository(), quoteRepo,
		quoteDiscountRepo, nil, arcaSealer, services.InvoiceSettings{Environment: domain.ARCAEnvironmentHomologation,
			UnidentifiedMax: decimal.NewFromInt(10_000_000)},
		nil, nil, invoicepdf.NewInvoiceRenderer()).
		WithCustomerPortal(repository.NewCustomerAuthRepository(), cfg.CustomerAuth.GoogleLocalOrigin)

	objectStorage, err := storageprovider.Bind(cfg.Storage, quiet)
	if err != nil {
		t.Fatalf("storage Bind() = %v, want no error", err)
	}
	rfqAttachmentService := services.NewRFQAttachmentService(db,
		repository.NewRFQAttachmentRepository(), objectStorage.Storage, cfg.Storage, nil)
	publicRFQRepo := repository.NewPublicRFQRepository()
	rfqService.WithPublicContacts(publicRFQRepo, rfqAttachmentService)
	publicRFQService := services.NewPublicRFQService(db, publicRFQRepo,
		repository.NewInboundChannelMessageRepository(), rfqRepo, rfqAttachmentService,
		repository.NewRFQAttachmentRepository(), rfqService, cfg.RFQ, cfg.Storage.MaxFileSize).WithContacts(contactService)

	limiter := ratelimit.NewMemory(nil)
	mailTargetLimiter := handler.NewMailTargetLimiter(limiter, handler.MailTargetLimitOptions{
		Limit:   cfg.RateLimit.MailPerAddress,
		Window:  cfg.RateLimit.Window,
		Enabled: cfg.RateLimit.Enabled,
	})

	highConfidence := decimal.NewFromInt(int64(matchConfig().MatchHighConfidencePercent)).
		Div(decimal.NewFromInt(100))
	rateLimit := deliveryhttp.RateLimit{Limiter: limiter}
	router := deliveryhttp.NewRouter(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)),
		deliveryhttp.Handlers{
			Health:         handler.NewHealthHandler(db),
			Auth:           handler.NewAuthHandler(authService),
			CustomerAuth:   handler.NewCustomerAuthHandler(customerAuth),
			ClientContacts: handler.NewClientContactHandler(contactService).WithVerification(contactVerification),
			CustomerOrders: handler.NewCustomerOrderHandler(services.NewCustomerOrderService(db, repository.NewCustomerOrderRepository(), cfg.CustomerAuth.OrderPageSize)),
			Password:       handler.NewPasswordHandler(passwordService, mailTargetLimiter),
			Verification:   handler.NewVerificationHandler(verificationService, mailTargetLimiter),
			User: handler.NewUserHandler(userService, handler.SessionPolicy{
				RequireVerifiedEmail: cfg.Auth.RequireVerifiedEmail,
				MailDelivers:         cfg.Mail.Delivers(),
			}, deliveryhttp.MailAllowance(cfg, rateLimit)),
			Branch: handler.NewBranchHandler(services.NewBranchService(db, branchRepo, channelRepo,
				repository.NewBranchProductRepository(), cfg.Branch.DefaultExpiryDays)),
			Rfq:     handler.NewRfqHandler(rfqService, highConfidence),
			Channel: handler.NewChannelHandler(channelService),
			Product: handler.NewProductHandler(productService, cfg.Storage.MaxFileSize),
			CatalogImport: handler.NewCatalogImportHandler(services.NewCatalogImportService(db,
				repository.NewCatalogImportRepository(), nil), cfg.CatalogImport.MaxBytes),
			Prices: handler.NewProductPriceHandler(services.NewProductPriceImportService(db,
				repository.NewProductPriceRepository(), nil), cfg.PriceImport.MaxBytes),
			BranchCatalog: handler.NewBranchCatalogHandler(branchCatalogService),
			RFQ:           handler.NewRFQHandler(rfqService, cfg.Storage.MaxFileSize, highConfidence),
			RFQAttachment: handler.NewRFQAttachmentHandler(rfqAttachmentService, cfg.Storage.MaxFileSize),
			PublicRFQ:     handler.NewPublicRFQHandler(publicRFQService, cfg.Storage.MaxFileSize),
			File:          handler.NewFileHandler(objectStorage.Local),
			Quote:         handler.NewQuoteHandler(quoteService, nil, nil, highConfidence),
			Conversation: handler.NewConversationHandler(services.NewConversationReviewService(db,
				quoteRepo, repository.NewProductPriceRepository(), quoteDiscountRepo, promotionRepo,
				repository.NewHandlerDecisionRepository(), repository.NewMessageBatchRepository())),
			Client: handler.NewClientHandler(clientService),
			Account: handler.NewAccountHandler(services.NewAccountService(db, accountRepo,
				repository.NewARCASetupRepository(), repository.NewInvoicingRepository(), branchRepo, channelRepo, userRepo, onboardingRepo, authService, verificationService, quiet,
				cfg.Auth, cfg.Branch).WithDefaultTags(tagRepo).
				WithDefaultPortal(services.NewDefaultPortalService(db, repository.NewCustomerPortalRepository(), cfg.CustomerPortal)).
				WithSignup(cfg.Signup, repository.NewSignupInviteRepository())),
			SignupInvite: handler.NewSignupInviteHandler(services.NewSignupInviteService(db,
				repository.NewSignupInviteRepository(), cfg.Signup, cfg.Web, nil)),
			Invoice:        handler.NewInvoiceHandler(invoiceService, cfg.Storage.MaxFileSize),
			Onboarding:     handler.NewOnboardingHandler(onboardingService),
			CustomerPortal: handler.NewCustomerPortalHandler(services.NewCustomerPortalService(db, repository.NewCustomerPortalRepository(), cfg.CustomerPortal)),
			Promotion:      handler.NewPromotionHandler(services.NewPromotionService(db, promotionRepo)),
		},
		deliveryhttp.Auth{Verifier: tokenService, Resolver: authService, Customer: customerAuth},
		rateLimit)

	return &env{router: router, db: db, tokens: tokenService, mail: mailer, contacts: contactMessenger}
}

// mustCleanup runs a teardown delete on the owner pool and fails the test when it cannot. A
// discarded error leaves rows behind while the suite still passes, and a cleanup belongs in
// t.Cleanup rather than a defer: cleanups run after the body's defers, so a pool one of them closed
// is already gone.
func (e *env) mustCleanup(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := e.db.CrossAccount().Exec(context.Background(), query, args...); err != nil {
		t.Errorf("cleanup %q: %v", query, err)
	}
}

// seedAccount creates an account with one branch through the owner pool, and removes both at
// the end of the test.
func (e *env) seedAccount(t *testing.T, name string) (accountID, branchID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	accountID, branchID = uuid.New(), uuid.New()

	if _, err := e.db.CrossAccount().Exec(ctx,
		`INSERT INTO account (id, name) VALUES ($1, $2)`, accountID, name); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	if _, err := e.db.CrossAccount().Exec(ctx,
		`INSERT INTO branch (id, account_id, name) VALUES ($1, $2, $3)`,
		branchID, accountID, name+" Centro"); err != nil {
		t.Fatalf("seed branch: %v", err)
	}

	t.Cleanup(func() {
		// Children before parents, mirroring the migrations' drop order. quote_item has no
		// quote_id column: lines hang off quote_version. quote.current_version_id keeps a circular
		// link into quote_version, so it is lifted before the versions go.
		for _, stmt := range []string{
			`DELETE FROM customer_contact_history WHERE account_id=$1`,
			`DELETE FROM customer_contact_ownership WHERE account_id=$1`,
			`DELETE FROM client_contact_challenge_failure WHERE account_id=$1`,
			`DELETE FROM client_contact_challenge WHERE account_id=$1`,
			`DELETE FROM client_contact_outbox WHERE account_id=$1`,
			`DELETE FROM client_contact_observation WHERE account_id=$1`,
			`DELETE FROM client_contact WHERE account_id=$1`,
			`DELETE FROM client_merge_rfq WHERE account_id=$1`,
			`DELETE FROM client_merge_audit WHERE account_id=$1`,
			`UPDATE client SET merged_into=NULL WHERE account_id=$1`,
			`DELETE FROM customer_auth_challenge WHERE account_id=$1`,
			`DELETE FROM customer_session WHERE account_id=$1`,
			`DELETE FROM customer_identity WHERE account_id=$1`,
			`DELETE FROM ai_usage WHERE account_id = $1`,
			`DELETE FROM inbound_channel_message WHERE account_id = $1`,
			`DELETE FROM quote_correction_memory_source WHERE account_id = $1`,
			`DELETE FROM quote_correction_memory WHERE account_id = $1`,
			`DELETE FROM quote_quality_difference WHERE account_id = $1`,
			`DELETE FROM quote_quality_evaluation WHERE account_id = $1`,
			`DELETE FROM quote_ai_generation_item WHERE account_id = $1`,
			`DELETE FROM quote_ai_generation WHERE account_id = $1`,
			`DELETE FROM quote_discount_item WHERE account_id = $1`,
			`DELETE FROM quote_discount WHERE account_id = $1`,
			`DELETE FROM handler_decision WHERE account_id = $1`,
			`DELETE FROM quote_message WHERE account_id = $1`,
			`DELETE FROM client_action WHERE account_id = $1`,
			`DELETE FROM message_batch WHERE account_id = $1`,
			`DELETE FROM quote_send WHERE account_id = $1`,
			`DELETE FROM quote_representation WHERE account_id = $1`,
			`DELETE FROM quote_status_change WHERE account_id = $1`,
			`DELETE FROM notification WHERE account_id = $1`,
			`DELETE FROM promotion_tier WHERE account_id = $1`,
			`DELETE FROM promotion_condition_item WHERE account_id = $1`,
			`DELETE FROM promotion WHERE account_id = $1`,
			`DELETE FROM quote_item_alternative WHERE account_id = $1`,
			`DELETE FROM quote_item WHERE version_id IN (SELECT id FROM quote_version WHERE account_id = $1)`,
			`UPDATE quote SET current_version_id = NULL WHERE account_id = $1`,
			`DELETE FROM quote_version WHERE quote_id IN (SELECT id FROM quote WHERE account_id = $1)`,
			`DELETE FROM quote WHERE account_id = $1`,
			`DELETE FROM rfq_status_change WHERE account_id = $1`,
			`DELETE FROM rfq_attachment WHERE account_id = $1`,
			`DELETE FROM rfq WHERE account_id = $1`,
			`DELETE FROM onboarding_step_progress WHERE account_id = $1`,
			`DELETE FROM account_onboarding WHERE account_id = $1`,
			`DELETE FROM branch_combo WHERE account_id = $1`,
			`DELETE FROM combo_item WHERE account_id = $1`,
			`DELETE FROM combo WHERE account_id = $1`,
			`DELETE FROM client_tag_exclusion WHERE account_id = $1`,
			`DELETE FROM client_tag WHERE account_id = $1`,
			`DELETE FROM tag WHERE account_id = $1`,
			`DELETE FROM client WHERE account_id = $1`,
			`DELETE FROM product_price WHERE account_id = $1`,
			`DELETE FROM product_synonym WHERE account_id = $1`,
			`DELETE FROM product_alternative WHERE account_id = $1`,
			`DELETE FROM branch_product WHERE account_id = $1`,
			`DELETE FROM product WHERE account_id = $1`,
			`DELETE FROM refresh_token WHERE account_id = $1`,
			`DELETE FROM auth_token WHERE account_id = $1`,
			`DELETE FROM user_branch WHERE account_id = $1`,
			`DELETE FROM app_user WHERE account_id = $1`,
			`DELETE FROM channel WHERE account_id = $1`,
			`DELETE FROM client WHERE account_id = $1`,
			`DELETE FROM branch WHERE account_id = $1`,
			`DELETE FROM quote_number_counter WHERE account_id = $1`,
			`DELETE FROM account WHERE id = $1`,
		} {
			e.mustCleanup(t, stmt, accountID)
		}
	})
	return accountID, branchID
}

// seedUser creates a user whose address is already confirmed, which is what every test that is
// not about the requirement needs: with it switched on, an unconfirmed seed would answer 403 on
// every closed route in that environment. unverifyAddress is how a test opts into the other state.
func (e *env) seedUser(t *testing.T, accountID uuid.UUID, role domain.UserRole) domain.AppUser {
	t.Helper()
	id := uuid.New()
	verifiedAt := time.Now()
	user := domain.AppUser{
		ID: id, AccountID: accountID, Name: "Seed", Email: id.String() + "@test.local",
		Role: role, IsActive: true, SessionEpoch: 1, EmailVerifiedAt: &verifiedAt,
	}
	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`INSERT INTO app_user (id, account_id, name, email, password_hash, role, session_epoch,
		                       email_verified_at)
		 VALUES ($1, $2, $3, $4, 'x', $5, $6, $7)`,
		user.ID, user.AccountID, user.Name, user.Email, user.Role, user.SessionEpoch,
		user.EmailVerifiedAt); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return user
}

// unverifyAddress drops the confirmation, for the tests whose subject is what an unconfirmed
// caller can and cannot reach.
func (e *env) unverifyAddress(t *testing.T, userID uuid.UUID) {
	t.Helper()
	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`UPDATE app_user SET email_verified_at = NULL WHERE id = $1`, userID); err != nil {
		t.Fatalf("drop the confirmation: %v", err)
	}
}

func (e *env) tokenFor(t *testing.T, user domain.AppUser) string {
	t.Helper()
	raw, _, err := e.tokens.IssueAccessToken(user)
	if err != nil {
		t.Fatalf("IssueAccessToken() = %v, want no error", err)
	}
	return raw
}

type request struct {
	method  string
	path    string
	token   string
	branch  string
	ifMatch string
	body    any
}

func (e *env) do(t *testing.T, r request) *httptest.ResponseRecorder {
	t.Helper()
	var payload io.Reader
	if r.body != nil {
		encoded, err := json.Marshal(r.body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		payload = bytes.NewReader(encoded)
	}

	req := httptest.NewRequest(r.method, r.path, payload)
	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	if r.branch != "" {
		req.Header.Set("X-Branch-Id", r.branch)
	}

	if r.ifMatch != "" {
		req.Header.Set("If-Match", r.ifMatch)
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

// errorCode reads the envelope's stable code, which is what a client branches on when one route
// answers the same status for more than one reason.
func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %s: %v", rec.Body, err)
	}
	return body.Code
}

func createUserBody(email string, role domain.UserRole, branchIDs []uuid.UUID) map[string]any {
	return map[string]any{
		"name": "Nuevo", "email": email, "password": "Una-clave-larga1",
		"role": string(role), "branch_ids": branchIDs,
	}
}

// RequireAdmin guards the whole /v1/users group. Before this it was written and mounted
// nowhere, so "a seller only reaches their role's functions" was undemonstrable.
func TestUsers_SellerIsForbidden(t *testing.T) {
	e := newEnv(t)
	accountID, _ := e.seedAccount(t, "Corralón A")
	seller := e.seedUser(t, accountID, domain.UserRoleSeller)
	token := e.tokenFor(t, seller)

	cases := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/v1/users", nil},
		{http.MethodPost, "/v1/users", createUserBody("x@test.local", domain.UserRoleSeller, nil)},
		{http.MethodGet, "/v1/users/" + seller.ID.String(), nil},
		{http.MethodPut, "/v1/users/" + seller.ID.String(), map[string]any{
			"name": "X", "email": "x@test.local", "role": "SELLER"}},
		{http.MethodDelete, "/v1/users/" + seller.ID.String(), nil},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := e.do(t, request{method: tc.method, path: tc.path, token: token, body: tc.body})
			if rec.Code != http.StatusForbidden {
				t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusForbidden, rec.Body)
			}
		})
	}
}

type sellerRow struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// The sellers picklist is not admin-only: it feeds the manual RFQ screen, where any caller
// who can create an order names who carries it. It narrows to the active branch and to active
// sellers, so nobody is offered a seller their branch cannot use.
func TestUsers_ListSellersNarrowsByActiveBranch(t *testing.T) {
	e := newEnv(t)
	accountID, branchA := e.seedAccount(t, "Corralón A")
	branchB := e.seedBranch(t, accountID, "Sucursal B")
	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)
	sellerA := e.seedUser(t, accountID, domain.UserRoleSeller)
	sellerB := e.seedUser(t, accountID, domain.UserRoleSeller)
	gone := e.seedUser(t, accountID, domain.UserRoleSeller)

	for _, a := range []struct {
		user   uuid.UUID
		branch uuid.UUID
	}{{sellerA.ID, branchA}, {sellerB.ID, branchB}, {gone.ID, branchA}} {
		if _, err := e.db.CrossAccount().Exec(context.Background(),
			`INSERT INTO user_branch (account_id, user_id, branch_id) VALUES ($1, $2, $3)`,
			accountID, a.user, a.branch); err != nil {
			t.Fatalf("assign %s to a branch: %v", a.user, err)
		}
	}
	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`UPDATE app_user SET is_active = FALSE WHERE id = $1`, gone.ID); err != nil {
		t.Fatalf("deactivate seller: %v", err)
	}

	list := func(t *testing.T, token, branch string) []sellerRow {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet, path: "/v1/sellers", token: token, branch: branch})
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /v1/sellers: status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body)
		}
		var body struct {
			Items []sellerRow `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode /v1/sellers: %v", err)
		}
		return body.Items
	}
	ids := func(rows []sellerRow) map[uuid.UUID]bool {
		out := map[uuid.UUID]bool{}
		for _, r := range rows {
			out[r.ID] = true
		}
		return out
	}

	adminToken := e.tokenFor(t, admin)
	if got := ids(list(t, adminToken, "")); !got[sellerA.ID] || !got[sellerB.ID] || got[gone.ID] || got[admin.ID] {
		t.Errorf("admin's whole-account picklist = %v, want sellers A and B only", got)
	}
	if got := ids(list(t, adminToken, branchA.String())); !got[sellerA.ID] || got[sellerB.ID] {
		t.Errorf("admin's branch-A picklist = %v, want only seller A", got)
	}
	if got := ids(list(t, adminToken, branchB.String())); !got[sellerB.ID] || got[sellerA.ID] {
		t.Errorf("admin's branch-B picklist = %v, want only seller B", got)
	}

	sellerAToken := e.tokenFor(t, sellerA)
	if got := ids(list(t, sellerAToken, "")); !got[sellerA.ID] || got[sellerB.ID] || got[admin.ID] {
		t.Errorf("seller A's own picklist = %v, want only seller A", got)
	}
	if got := ids(list(t, sellerAToken, branchA.String())); !got[sellerA.ID] || got[sellerB.ID] {
		t.Errorf("seller A's explicit branch-A picklist = %v, want only seller A", got)
	}
}

// The screen that asks a user to confirm their address needs to know whether it already is,
// or it tells someone who is done that a mail is on its way. The flag also depends on it being
// dropped the moment the address changes — a stamp proves one mailbox, not the next one.
func TestMe_ReportsWhetherTheAddressIsVerified(t *testing.T) {
	e := newEnv(t)
	accountID, _ := e.seedAccount(t, "Corralón")
	admin := e.seedUserWithPassword(t, accountID, domain.UserRoleAdmin, seedPassword)
	token := e.tokenFor(t, admin)

	verified := func(t *testing.T) bool {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet, path: "/v1/me", token: token})
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /v1/me: status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body)
		}
		var me struct {
			EmailVerified bool `json:"email_verified"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
			t.Fatalf("decode /v1/me: %v", err)
		}
		return me.EmailVerified
	}

	if !verified(t) {
		t.Fatal("a confirmed address reports email_verified false, want true")
	}

	e.unverifyAddress(t, admin.ID)
	if verified(t) {
		t.Fatal("an unconfirmed address reports email_verified true, want false")
	}

	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`UPDATE app_user SET email_verified_at = now() WHERE id = $1`, admin.ID); err != nil {
		t.Fatalf("stamp verification: %v", err)
	}

	// Changing the address through the real endpoint has to drop it again.
	rec := e.do(t, request{method: http.MethodPost, path: "/v1/auth/change-email", token: token,
		body: map[string]any{"new_email": "otra+" + uuid.NewString() + "@corralon.test",
			"current_password": seedPassword}})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST /v1/auth/change-email: status = %d, want %d; body = %s", rec.Code,
			http.StatusNoContent, rec.Body)
	}
	if verified(t) {
		t.Error("email_verified stayed true after the address changed")
	}
}

// The account comes from the session. There is no account field on the wire, and this asserts
// the created row lands in the caller's account rather than anywhere a body could name.
func TestUsers_CreatedInTheCallersAccount(t *testing.T) {
	e := newEnv(t)
	accountA, branchA := e.seedAccount(t, "Corralón A")
	accountB, branchB := e.seedAccount(t, "Corralón B")
	admin := e.seedUser(t, accountA, domain.UserRoleAdmin)

	// The body names account B's branch, which the admin of A may not assign.
	rec := e.do(t, request{method: http.MethodPost, path: "/v1/users",
		token: e.tokenFor(t, admin),
		body:  createUserBody("nuevo@test.local", domain.UserRoleSeller, []uuid.UUID{branchB})})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("assigning another account's branch: status = %d, want %d; body = %s",
			rec.Code, http.StatusUnprocessableEntity, rec.Body)
	}

	rec = e.do(t, request{method: http.MethodPost, path: "/v1/users",
		token: e.tokenFor(t, admin),
		body:  createUserBody("nuevo@test.local", domain.UserRoleSeller, []uuid.UUID{branchA})})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body)
	}

	var created struct {
		ID        uuid.UUID   `json:"id"`
		BranchIDs []uuid.UUID `json:"branch_ids"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	var storedAccount uuid.UUID
	var verifiedAt *time.Time
	if err := e.db.CrossAccount().QueryRow(context.Background(),
		`SELECT account_id, email_verified_at FROM app_user WHERE id = $1`,
		created.ID).Scan(&storedAccount, &verifiedAt); err != nil {
		t.Fatalf("read created user: %v", err)
	}
	if storedAccount != accountA {
		t.Errorf("created in account %v, want %v", storedAccount, accountA)
	}
	if storedAccount == accountB {
		t.Error("an admin of one account created a user in another")
	}
	// Nothing mails an admin-created user a confirmation link, so the row has to carry the
	// stamp already or AUTH_REQUIRE_VERIFIED_EMAIL would lock them out permanently.
	if verifiedAt == nil {
		t.Error("email_verified_at is null on an admin-created user")
	}
	if len(created.BranchIDs) != 1 || created.BranchIDs[0] != branchA {
		t.Errorf("branch_ids = %v, want [%v]", created.BranchIDs, branchA)
	}
}

// The response must never carry the password hash, whatever else changes about the shape.
func TestUsers_ResponseNeverCarriesThePasswordHash(t *testing.T) {
	e := newEnv(t)
	accountID, branchID := e.seedAccount(t, "Corralón A")
	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)

	rec := e.do(t, request{method: http.MethodPost, path: "/v1/users",
		token: e.tokenFor(t, admin),
		body:  createUserBody("nuevo@test.local", domain.UserRoleSeller, []uuid.UUID{branchID})})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body)
	}

	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	for _, forbidden := range []string{"password", "password_hash", "PasswordHash"} {
		if _, present := raw[forbidden]; present {
			t.Errorf("response carries %q", forbidden)
		}
	}
}

// Another account's user is not found, never forbidden: a distinct answer would confirm the
// row exists.
func TestUsers_AnotherAccountsUserIsNotFound(t *testing.T) {
	e := newEnv(t)
	accountA, _ := e.seedAccount(t, "Corralón A")
	accountB, _ := e.seedAccount(t, "Corralón B")
	admin := e.seedUser(t, accountA, domain.UserRoleAdmin)
	victim := e.seedUser(t, accountB, domain.UserRoleSeller)
	token := e.tokenFor(t, admin)

	cases := []struct {
		method string
		body   any
	}{
		{http.MethodGet, nil},
		{http.MethodPut, map[string]any{"name": "Secuestrado", "email": "h@test.local", "role": "ADMIN"}},
		{http.MethodDelete, nil},
	}

	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			rec := e.do(t, request{method: tc.method, path: "/v1/users/" + victim.ID.String(),
				token: token, body: tc.body})
			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusNotFound, rec.Body)
			}
		})
	}

	// Nothing above may have touched the row.
	var name string
	var active bool
	if err := e.db.CrossAccount().QueryRow(context.Background(),
		`SELECT name, is_active FROM app_user WHERE id = $1`, victim.ID).Scan(&name, &active); err != nil {
		t.Fatalf("read victim: %v", err)
	}
	if name != "Seed" || !active {
		t.Errorf("victim is now name=%q active=%v; another account modified it", name, active)
	}
}

// An address identifies exactly one user everywhere, because login resolves by email alone.
func TestUsers_DuplicateEmailIsAConflictAcrossAccounts(t *testing.T) {
	e := newEnv(t)
	accountA, branchA := e.seedAccount(t, "Corralón A")
	accountB, branchB := e.seedAccount(t, "Corralón B")
	adminA := e.seedUser(t, accountA, domain.UserRoleAdmin)
	adminB := e.seedUser(t, accountB, domain.UserRoleAdmin)
	// Unique per run: the address has to be shared inside this test and nowhere else, because
	// the index is global and `go test ./internal/...` runs this package beside the repository
	// one, which exercises the same rule against the same table.
	shared := "compras+" + uuid.NewString() + "@corralon.test"

	first := e.do(t, request{method: http.MethodPost, path: "/v1/users", token: e.tokenFor(t, adminA),
		body: createUserBody(shared, domain.UserRoleSeller, []uuid.UUID{branchA})})
	if first.Code != http.StatusCreated {
		t.Fatalf("first create: status = %d, want %d; body = %s", first.Code, http.StatusCreated, first.Body)
	}

	dup := e.do(t, request{method: http.MethodPost, path: "/v1/users", token: e.tokenFor(t, adminA),
		body: createUserBody(shared, domain.UserRoleSeller, []uuid.UUID{branchA})})
	if dup.Code != http.StatusConflict {
		t.Errorf("duplicate in the same account: status = %d, want %d; body = %s",
			dup.Code, http.StatusConflict, dup.Body)
	}
	if got := errorCode(t, dup); got != string(domain.CodeEmailTaken) {
		t.Errorf("duplicate in the same account: code = %q, want %q", got, domain.CodeEmailTaken)
	}

	other := e.do(t, request{method: http.MethodPost, path: "/v1/users", token: e.tokenFor(t, adminB),
		body: createUserBody(shared, domain.UserRoleSeller, []uuid.UUID{branchB})})
	if other.Code != http.StatusConflict {
		t.Errorf("same email in another account: status = %d, want %d; body = %s",
			other.Code, http.StatusConflict, other.Body)
	}
}

// Deactivating bumps the session epoch, so the tokens the user already holds stop working now
// rather than whenever they happen to expire.
func TestUsers_DeactivationKillsOutstandingTokens(t *testing.T) {
	e := newEnv(t)
	accountID, branchID := e.seedAccount(t, "Corralón A")
	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)
	seller := e.seedUser(t, accountID, domain.UserRoleSeller)
	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`INSERT INTO user_branch (account_id, user_id, branch_id) VALUES ($1, $2, $3)`,
		accountID, seller.ID, branchID); err != nil {
		t.Fatalf("assign seller: %v", err)
	}
	sellerToken := e.tokenFor(t, seller)

	// The token works while the user is active.
	if rec := e.do(t, request{method: http.MethodGet, path: "/v1/branches",
		token: sellerToken, branch: branchID.String()}); rec.Code != http.StatusOK {
		t.Fatalf("before deactivation: status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body)
	}

	if rec := e.do(t, request{method: http.MethodDelete, path: "/v1/users/" + seller.ID.String(),
		token: e.tokenFor(t, admin)}); rec.Code != http.StatusNoContent {
		t.Fatalf("deactivate: status = %d, want %d; body = %s", rec.Code, http.StatusNoContent, rec.Body)
	}

	// Same token, unchanged and unexpired.
	rec := e.do(t, request{method: http.MethodGet, path: "/v1/branches",
		token: sellerToken, branch: branchID.String()})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("after deactivation: status = %d, want %d; body = %s",
			rec.Code, http.StatusUnauthorized, rec.Body)
	}

	var epoch int
	var active bool
	if err := e.db.CrossAccount().QueryRow(context.Background(),
		`SELECT session_epoch, is_active FROM app_user WHERE id = $1`, seller.ID).Scan(&epoch, &active); err != nil {
		t.Fatalf("read seller: %v", err)
	}
	if active {
		t.Error("is_active = true after deactivation")
	}
	if epoch != seller.SessionEpoch+1 {
		t.Errorf("session_epoch = %d, want %d", epoch, seller.SessionEpoch+1)
	}
}

// An admin who deactivates themselves has no way back: there is no account-level recovery and
// no invitation flow.
func TestUsers_AdminCannotDeactivateThemselves(t *testing.T) {
	e := newEnv(t)
	accountID, _ := e.seedAccount(t, "Corralón A")
	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)
	token := e.tokenFor(t, admin)

	rec := e.do(t, request{method: http.MethodDelete, path: "/v1/users/" + admin.ID.String(), token: token})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("DELETE self: status = %d, want %d; body = %s",
			rec.Code, http.StatusUnprocessableEntity, rec.Body)
	}
	if got := errorCode(t, rec); got != string(domain.CodeSelfDeactivation) {
		t.Errorf("DELETE self: code = %q, want %q", got, domain.CodeSelfDeactivation)
	}

	rec = e.do(t, request{method: http.MethodPut, path: "/v1/users/" + admin.ID.String(), token: token,
		body: map[string]any{"name": "Admin", "email": admin.Email, "role": "ADMIN", "is_active": false}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("PUT self is_active=false: status = %d, want %d; body = %s",
			rec.Code, http.StatusUnprocessableEntity, rec.Body)
	}

	rec = e.do(t, request{method: http.MethodPut, path: "/v1/users/" + admin.ID.String(), token: token,
		body: map[string]any{"name": "Admin", "email": admin.Email, "role": "SELLER"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("PUT self role=SELLER: status = %d, want %d; body = %s",
			rec.Code, http.StatusUnprocessableEntity, rec.Body)
	}
	// Two refusals, one status, two codes: the screen removes the role control for the caller's
	// own row and keeps a message for the deactivation, and it can only tell them apart by code.
	if got := errorCode(t, rec); got != string(domain.CodeSelfRoleChange) {
		t.Errorf("PUT self role=SELLER: code = %q, want %q", got, domain.CodeSelfRoleChange)
	}

	// The admin must still be an active admin after all three refusals.
	var role string
	var active bool
	if err := e.db.CrossAccount().QueryRow(context.Background(),
		`SELECT role, is_active FROM app_user WHERE id = $1`, admin.ID).Scan(&role, &active); err != nil {
		t.Fatalf("read admin: %v", err)
	}
	if role != string(domain.UserRoleAdmin) || !active {
		t.Errorf("admin is now role=%s active=%v, want an active ADMIN", role, active)
	}
}

// The branch list is what the switcher reads: an admin sees the account, a seller sees their
// assignments.
func TestBranches_ListIsScopedToTheCaller(t *testing.T) {
	e := newEnv(t)
	accountID, firstBranch := e.seedAccount(t, "Corralón A")
	secondBranch := uuid.New()
	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`INSERT INTO branch (id, account_id, name) VALUES ($1, $2, 'Sucursal Dos')`,
		secondBranch, accountID); err != nil {
		t.Fatalf("seed second branch: %v", err)
	}

	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)
	seller := e.seedUser(t, accountID, domain.UserRoleSeller)
	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`INSERT INTO user_branch (account_id, user_id, branch_id) VALUES ($1, $2, $3)`,
		accountID, seller.ID, firstBranch); err != nil {
		t.Fatalf("assign seller: %v", err)
	}

	list := func(t *testing.T, user domain.AppUser) []uuid.UUID {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet, path: "/v1/branches", token: e.tokenFor(t, user)})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body)
		}
		var body struct {
			Items []struct {
				ID uuid.UUID `json:"id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		ids := make([]uuid.UUID, 0, len(body.Items))
		for _, item := range body.Items {
			ids = append(ids, item.ID)
		}
		return ids
	}

	if got := list(t, admin); len(got) != 2 {
		t.Errorf("admin sees %v, want both branches", got)
	}
	got := list(t, seller)
	if len(got) != 1 || got[0] != firstBranch {
		t.Errorf("seller sees %v, want [%v]", got, firstBranch)
	}
}

// Omitting X-Branch-Id must not let a seller read a branch they are not assigned to. This is
// the boundary the whole branch scope exists for.
func TestPrices_SellerCannotReadAnUnassignedBranchByOmittingTheHeader(t *testing.T) {
	e := newEnv(t)
	accountID, assigned := e.seedAccount(t, "Corralón A")
	unassigned := uuid.New()
	ctx := context.Background()
	if _, err := e.db.CrossAccount().Exec(ctx,
		`INSERT INTO branch (id, account_id, name) VALUES ($1, $2, 'Sucursal Ajena')`,
		unassigned, accountID); err != nil {
		t.Fatalf("seed second branch: %v", err)
	}

	productID := uuid.New()
	if _, err := e.db.CrossAccount().Exec(ctx,
		`INSERT INTO product (id, account_id, canonical_name) VALUES ($1, $2, 'Cemento')`,
		productID, accountID); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	for _, branchID := range []uuid.UUID{assigned, unassigned} {
		if _, err := e.db.CrossAccount().Exec(ctx,
			`INSERT INTO product_price (account_id, branch_id, product_id, price, valid_from)
			 VALUES ($1, $2, $3, 1000.00, now() - interval '1 day')`,
			accountID, branchID, productID); err != nil {
			t.Fatalf("seed price: %v", err)
		}
	}
	t.Cleanup(func() {
		e.mustCleanup(t, `DELETE FROM product_price WHERE product_id = $1`, productID)
		e.mustCleanup(t, `DELETE FROM product WHERE id = $1`, productID)
	})

	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)
	seller := e.seedUser(t, accountID, domain.UserRoleSeller)
	if _, err := e.db.CrossAccount().Exec(ctx,
		`INSERT INTO user_branch (account_id, user_id, branch_id) VALUES ($1, $2, $3)`,
		accountID, seller.ID, assigned); err != nil {
		t.Fatalf("assign seller: %v", err)
	}

	countPrices := func(t *testing.T, user domain.AppUser) []uuid.UUID {
		t.Helper()
		rec := e.do(t, request{method: http.MethodGet,
			path: fmt.Sprintf("/v1/products/%s/prices", productID), token: e.tokenFor(t, user)})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body)
		}
		var body struct {
			Items []struct {
				BranchID uuid.UUID `json:"branch_id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		branches := make([]uuid.UUID, 0, len(body.Items))
		for _, item := range body.Items {
			branches = append(branches, item.BranchID)
		}
		return branches
	}

	// The admin legitimately compares branches.
	if got := countPrices(t, admin); len(got) != 2 {
		t.Errorf("admin with no branch header sees %v, want both branches", got)
	}

	// The seller, with the header omitted, must see only their own branch.
	got := countPrices(t, seller)
	if len(got) != 1 {
		t.Fatalf("seller with no branch header sees %d rows, want 1: %v", len(got), got)
	}
	if got[0] != assigned {
		t.Errorf("seller sees branch %v, want %v", got[0], assigned)
	}
	if got[0] == unassigned {
		t.Error("a seller read a branch they are not assigned to by omitting X-Branch-Id")
	}
}

// An admin's own address moves only where the password is asked for again.
func TestUsers_AnAdminCannotChangeTheirOwnEmailThroughAdministration(t *testing.T) {
	e := newEnv(t)
	accountID, branchID := e.seedAccount(t, "Corralón Propio")
	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)

	rec := e.do(t, request{method: http.MethodPut, path: "/v1/users/" + admin.ID.String(),
		token: e.tokenFor(t, admin),
		body: map[string]any{"name": admin.Name, "email": "otra+" + uuid.NewString() + "@corralon.test",
			"role": string(domain.UserRoleAdmin), "branch_ids": []uuid.UUID{branchID}}})
	if rec.Code != http.StatusUnprocessableEntity || errorCode(t, rec) != string(domain.CodeSelfEmailChange) {
		t.Fatalf("PUT /v1/users/:self with a new email: status = %d, code = %s; want 422 %s",
			rec.Code, errorCode(t, rec), domain.CodeSelfEmailChange)
	}
	var email string
	if err := e.db.CrossAccount().QueryRow(context.Background(),
		`SELECT email FROM app_user WHERE id = $1`, admin.ID).Scan(&email); err != nil {
		t.Fatalf("read the admin: %v", err)
	}
	if email != admin.Email {
		t.Errorf("email = %q after the refusal, want %q", email, admin.Email)
	}
}

// A lockout started elsewhere reaches a session already open, and says what it is.
func TestMe_ALockedAccountAnswersAccountLocked(t *testing.T) {
	e := newEnv(t)
	accountID, _ := e.seedAccount(t, "Corralón Bloqueado")
	admin := e.seedUser(t, accountID, domain.UserRoleAdmin)
	token := e.tokenFor(t, admin)

	if _, err := e.db.CrossAccount().Exec(context.Background(),
		`UPDATE app_user SET locked_until = now() + interval '10 minutes' WHERE id = $1`, admin.ID); err != nil {
		t.Fatalf("lock the admin: %v", err)
	}

	rec := e.do(t, request{method: http.MethodGet, path: "/v1/me", token: token})
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec) != string(domain.CodeLocked) {
		t.Fatalf("GET /v1/me while locked: status = %d, code = %s; want 429 %s",
			rec.Code, errorCode(t, rec), domain.CodeLocked)
	}
}
