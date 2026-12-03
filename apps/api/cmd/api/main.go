// Command api is the Coti backend: the composition root reads configuration, opens
// the connection pools, injects dependencies into the layers, and serves HTTP.
//
//	@title						Coti API
//	@version					1.0
//	@description				Every /v1 route outside /public needs an access token. The active branch travels in the X-Branch-Id header, not in the token, and is validated per request.
//	@BasePath					/
//	@securityDefinitions.apikey	BearerAuth
//	@in							header
//	@name						Authorization
//	@description				Access token, prefixed with "Bearer ".
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/ai"
	aiprovider "github.com/santialemarino/coti/apps/api/internal/ai/provider"
	"github.com/santialemarino/coti/apps/api/internal/arca"
	arcainvoice "github.com/santialemarino/coti/apps/api/internal/arca/invoicing"
	"github.com/santialemarino/coti/apps/api/internal/branding"
	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/customeridentity"
	deliveryhttp "github.com/santialemarino/coti/apps/api/internal/delivery/http"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/handler"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/gmail"
	"github.com/santialemarino/coti/apps/api/internal/mail"
	quotePDF "github.com/santialemarino/coti/apps/api/internal/pdf"
	"github.com/santialemarino/coti/apps/api/internal/ratelimit"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/secrets"
	"github.com/santialemarino/coti/apps/api/internal/services"
	storageprovider "github.com/santialemarino/coti/apps/api/internal/storage/provider"
	"github.com/santialemarino/coti/apps/api/internal/whatsapp"
)

func main() {
	if err := run(); err != nil {
		slog.Error("startup failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load() // .env is optional in production.

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := newLogger(cfg)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := repository.NewDB(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	log.Info("database pools ready")

	userRepo := repository.NewUserRepository()
	branchRepo := repository.NewBranchRepository()
	refreshTokenRepo := repository.NewRefreshTokenRepository()
	userBranchRepo := repository.NewUserBranchRepository()
	productRepo := repository.NewProductRepository()
	productSynonymRepo := repository.NewProductSynonymRepository()
	productAlternativeRepo := repository.NewProductAlternativeRepository()
	branchProductRepo := repository.NewBranchProductRepository()
	productPriceRepo := repository.NewProductPriceRepository()
	catalogImportRepo := repository.NewCatalogImportRepository()
	dataExportRepo := repository.NewDataExportRepository()
	rfqRepo := repository.NewRFQRepository()
	rfqAttachmentRepo := repository.NewRFQAttachmentRepository()
	quoteRepo := repository.NewQuoteRepository()
	quoteDiscountRepo := repository.NewQuoteDiscountRepository()
	quoteAIGenerationRepo := repository.NewQuoteAIGenerationRepository()
	quoteCorrectionRepo := repository.NewQuoteCorrectionRepository()
	quoteQualityRepo := repository.NewQuoteQualityRepository()
	quoteSendRepo := repository.NewQuoteSendRepository()
	inboundChannelMessageRepo := repository.NewInboundChannelMessageRepository()
	clientActionRepo := repository.NewClientActionRepository()
	quoteMessageRepo := repository.NewQuoteMessageRepository()
	handlerDecisionRepo := repository.NewHandlerDecisionRepository()
	messageBatchRepo := repository.NewMessageBatchRepository()
	quoteRepresentationRepo := repository.NewQuoteRepresentationRepository()
	clientRepo := repository.NewClientRepository()
	tagRepo := repository.NewTagRepository(cfg.ClientTagRules)
	accountRepo := repository.NewAccountRepository()
	onboardingRepo := repository.NewOnboardingRepository()
	channelRepo := repository.NewChannelRepository()
	promotionRepo := repository.NewPromotionRepository()
	comboRepo := repository.NewComboRepository()
	authTokenRepo := repository.NewAuthTokenRepository()
	notificationRepo := repository.NewNotificationRepository()
	limiter := ratelimit.NewMemory(nil)
	mailTargetLimiter := handler.NewMailTargetLimiter(limiter, handler.MailTargetLimitOptions{
		Limit:   cfg.RateLimit.MailPerAddress,
		Window:  cfg.RateLimit.Window,
		Enabled: cfg.RateLimit.Enabled,
	})

	mailer, err := newMailer(cfg, log)
	if err != nil {
		return err
	}

	usage := services.NewAIUsageService(db, repository.NewAIUsageRepository(),
		cfg.AI.UsageWriteTimeout, log)
	providers, err := aiprovider.Bind(cfg.AI, log, usage)
	if err != nil {
		return err
	}
	providers.Describe(log)

	objectStorage, err := storageprovider.Bind(cfg.Storage, log)
	if err != nil {
		return err
	}
	objectStorage.Describe(log)

	channelSealer, err := secrets.NewAESGCM(cfg.Channel.EncryptionKey)
	if err != nil {
		return err
	}
	if !channelSealer.Enabled() {
		log.Warn("channel credentials cannot be stored: CHANNEL_CONFIG_ENCRYPTION_KEY is unset")
	}

	tokenService := services.NewTokenService(cfg.Auth.JWTSecret, cfg.Auth.AccessTTL, nil)
	customerAuthService := services.NewCustomerAuthService(db, repository.NewCustomerAuthRepository(), cfg.CustomerAuth, nil)
	authService := services.NewAuthService(db, userRepo, branchRepo, refreshTokenRepo, tokenService, cfg.Auth, nil)
	mailService := services.NewMailService(db, mailer, notificationRepo, accountRepo, nil)
	quoteMailService := mailService
	if cfg.Mail.Provider == config.MailProviderConsole {
		quoteMailService = services.NewMailService(db, mail.DisabledMailer{}, notificationRepo,
			accountRepo, nil)
	}
	customerAuthService.WithIdentityProviders(repository.NewCustomerAuthRepository(), customeridentity.NewGoogle(cfg.CustomerAuth.GoogleClientID, cfg.CustomerAuth.GoogleClientSecret, cfg.CustomerAuth.GoogleTimeout))
	passwordService := services.NewPasswordService(db, userRepo, authTokenRepo, refreshTokenRepo,
		mailService, authService, log, cfg.Auth, cfg.Web, nil)
	verificationService := services.NewVerificationService(db, userRepo, authTokenRepo,
		mailService, log, cfg.Auth, cfg.Web, nil)
	userService := services.NewUserService(db, userRepo, userBranchRepo, branchRepo, authTokenRepo,
		mailService, verificationService, log, cfg.Auth, cfg.Web, cfg.Mail.Delivers(), nil)
	branchService := services.NewBranchService(db, branchRepo, channelRepo, branchProductRepo,
		cfg.Branch.DefaultExpiryDays)
	arcaSetupRepo := repository.NewARCASetupRepository()
	invoicingRepo := repository.NewInvoicingRepository()
	signupInviteRepo := repository.NewSignupInviteRepository()
	accountService := services.NewAccountService(db, accountRepo, arcaSetupRepo, invoicingRepo, branchRepo, channelRepo,
		userRepo, onboardingRepo, authService, verificationService, log, cfg.Auth, cfg.Branch).
		WithDefaultTags(tagRepo).
		WithDefaultPortal(services.NewDefaultPortalService(db, repository.NewCustomerPortalRepository(), cfg.CustomerPortal)).
		WithLogoStorage(objectStorage.Storage, cfg.Storage.MaxFileSize).
		WithSignup(cfg.Signup, signupInviteRepo)
	signupInviteService := services.NewSignupInviteService(db, signupInviteRepo, cfg.Signup, cfg.Web, nil)
	onboardingService := services.NewOnboardingService(db, onboardingRepo).WithReadinessReader(onboardingRepo)
	productService := services.NewProductService(db, productRepo, productSynonymRepo,
		productAlternativeRepo, branchProductRepo, productPriceRepo, cfg.Catalog).
		WithImageStorage(objectStorage.Storage, cfg.Storage.MaxFileSize)
	branchCatalogService := services.NewBranchCatalogService(db, productRepo, branchProductRepo,
		productPriceRepo, quoteRepo, nil)
	productPriceImportService := services.NewProductPriceImportService(db, productPriceRepo, nil)
	catalogImportService := services.NewCatalogImportService(db, catalogImportRepo, nil)
	dataExportService := services.NewDataExportService(db, dataExportRepo)
	channelService := services.NewChannelService(db, channelRepo, channelSealer, cfg.Channel.HealthWindow)
	signup := services.NewWhatsAppSignupService(db, channelRepo, nil, channelService, "")
	signupEnabled := cfg.WhatsApp.SignupEnabled() && channelSealer.Enabled()
	if signupEnabled {
		client := &http.Client{Timeout: cfg.WhatsApp.RequestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		provider := whatsapp.NewMetaSignup(client, cfg.WhatsApp.GraphAPIVersion, cfg.WhatsApp.SignupAppID, cfg.WhatsApp.AppSecret)
		signup = services.NewWhatsAppSignupService(db, channelRepo, provider, channelService, cfg.WhatsApp.AppSecret)
	}
	arcaCipher, err := secrets.NewAESGCM(cfg.ARCA.EncryptionKey)
	if err != nil {
		return err
	}
	// The env var spells the deployment in lowercase; records store the native enum.
	arcaEnvironment := domain.ARCAEnvironment(strings.ToUpper(cfg.ARCA.Environment))
	invoiceService := services.NewInvoiceService(db, invoicingRepo, quoteRepo, quoteDiscountRepo, arcainvoice.NewIssuer(arcainvoice.Settings{Timeout: cfg.ARCA.Timeout, Log: log}, arcainvoice.NewMemoryTicketCache()), arcaCipher, services.InvoiceSettings{Enabled: arcaCipher.Enabled(), Environment: arcaEnvironment, IssueTimeout: cfg.ARCA.IssueTimeout, ReconcileAfter: cfg.ARCA.ReconcileAfter, UnidentifiedMax: cfg.ARCA.ReceiverIDThreshold, LogoMaxBytes: cfg.QuoteLogo.MaxSizeBytes, LogoMaxPixels: cfg.QuoteLogo.MaxPixels}, nil, accountService, quotePDF.NewInvoiceRenderer()).
		WithCustomerPortal(repository.NewCustomerAuthRepository(), cfg.CustomerAuth.LinkLocalOrigin())
	arcaSetupService := services.NewARCASetupService(db, arcaSetupRepo, accountRepo, invoicingRepo, arcaCipher,
		arca.NewSetupConnector(), arcaEnvironment)
	catalogSearchService := services.NewCatalogSearchService(db, productRepo, providers.Embedder,
		cfg.Catalog)
	var alternativeReviewer domain.AlternativeReviewer
	if providers.LanguageModelBound() {
		alternativeReviewer = ai.NewCatalogAlternativeReviewer(providers.Generator)
	}
	alternativeSuggestionService := services.NewCatalogAlternativeSuggestionService(db,
		productAlternativeRepo, productRepo, productPriceRepo, alternativeReviewer, cfg.Catalog)
	catalogMatchService := services.NewCatalogMatchService(catalogSearchService, cfg.Catalog).
		WithReviewer(ai.NewCatalogMatchReviewer(providers.Generator), log)
	quoteCorrectionService := services.NewQuoteCorrectionService(db, quoteCorrectionRepo,
		providers.Embedder, cfg.QuoteCorrection, log)
	rfqExtractor := ai.NewRFQExtractor(providers.Generator, cfg.RFQ.MaxItems)
	rfqAttachmentService := services.NewRFQAttachmentService(db, rfqAttachmentRepo,
		objectStorage.Storage, cfg.Storage, nil)
	rfqService := services.NewRFQService(db, rfqRepo, quoteRepo, quoteSendRepo,
		quoteAIGenerationRepo, channelRepo, userRepo, rfqExtractor, catalogMatchService, log, cfg.RFQ).
		WithCorrectionMemory(quoteCorrectionService).
		WithDetailReader(repository.NewRFQDetailRepository()).
		WithDiscounts(quoteDiscountRepo).
		WithPromotions(promotionRepo).
		WithPrices(productPriceRepo).
		WithPriceSelection(services.NewRFQPriceSelectionService(db, productRepo, productPriceRepo, cfg.Catalog)).
		WithProductAlternatives(productAlternativeRepo).
		WithLearnedSynonyms(productSynonymRepo).
		WithCombos(comboRepo).
		WithClientActions(clientActionRepo).
		WithInboundMessages(inboundChannelMessageRepo).
		WithPublicContacts(repository.NewPublicRFQRepository(), rfqAttachmentService).
		WithHandlerDecisions(handlerDecisionRepo).
		WithConversation(messageBatchRepo, quoteMessageRepo, handlerDecisionRepo).
		WithClientMessages(quoteMessageRepo).
		WithWebAppURL(cfg.Web.WebAppURL).
		WithCustomerPortal(repository.NewCustomerAuthRepository(), cfg.CustomerAuth.LinkLocalOrigin()).
		WithInvoicingEnvironment(arcaEnvironment).
		WithFileIntake(rfqAttachmentService, providers.Transcriber, cfg.Storage.MaxFileSize)
	inboundRoutingService := services.NewInboundRoutingService(db, channelRepo)
	contactService := services.NewClientContactService(db, clientRepo, repository.NewClientContactRepository()).WithContactLimit(cfg.CustomerAuth.ProfileContactsMax)
	customerAuthService.WithClientProfiles(contactService)
	contactMessenger := services.NewClientContactDeliveryService(db, repository.NewClientContactRepository(), accountRepo, mailer, whatsapp.NewMetaSender(&http.Client{Timeout: cfg.WhatsApp.RequestTimeout}, cfg.WhatsApp.GraphAPIVersion), channelSealer, cfg.CustomerAuth)
	contactService.WithMessaging(contactMessenger, cfg.CustomerAuth.LinkLocalOrigin()).WithPromptLease(cfg.CustomerAuth.ContactPromptLease)
	contactVerification := services.NewClientContactVerificationService(contactService, repository.NewClientContactRepository(), contactMessenger, cfg.CustomerAuth).
		WithInboundProofs([]byte(cfg.Auth.JWTSecret))
	customerAuthService.WithContactRecovery(contactVerification).WithContactProof(contactVerification)
	publicRFQService := services.NewPublicRFQService(db, repository.NewPublicRFQRepository(),
		inboundChannelMessageRepo, rfqRepo, rfqAttachmentService, rfqAttachmentRepo, rfqService,
		cfg.RFQ, cfg.Storage.MaxFileSize).WithContacts(contactService)
	conversationService := services.NewConversationService(quoteRepo, quoteSendRepo,
		quoteMessageRepo, messageBatchRepo, cfg.Conversation)
	var changeProposer domain.ChangeRequestHandler
	if providers.LanguageModelBound() {
		changeProposer = ai.NewChangeRequestHandler(providers.Generator)
		conversationService.WithAcceptedReading()
	}
	batchChangeHandler := services.NewBatchChangeHandler(db, accountRepo, quoteRepo, quoteMessageRepo,
		messageBatchRepo, handlerDecisionRepo, productPriceRepo, quoteDiscountRepo, promotionRepo,
		productAlternativeRepo, changeProposer, catalogMatchService, services.BatchChangeHandlerConfig{
			ContextMessages: cfg.Conversation.ContextMessages, MaxOperations: cfg.RFQ.MaxItems}, log).
		WithNewOrders(rfqService).WithNewOrderReceipts(contactService)
	conversationTicker := services.NewConversationBatchTicker(
		services.NewConversationBatchService(db, messageBatchRepo,
			batchChangeHandler, cfg.Conversation, nil, log),
		cfg.Conversation.TickerInterval, log)
	attachmentWake := make(chan struct{}, 1)
	wakeAttachments := func() {
		select {
		case attachmentWake <- struct{}{}:
		default:
		}
	}
	intakeWindowRepo := repository.NewRFQIntakeWindowRepository()
	rfqService.WithIntakeWindows(intakeWindowRepo, rfqAttachmentRepo, inboundChannelMessageRepo,
		wakeAttachments)
	whatsAppInboundService := services.NewWhatsAppInboundService(db, inboundRoutingService,
		inboundChannelMessageRepo, channelRepo, rfqService, channelSealer, log).
		WithConversations(conversationService).WithContacts(contactService).
		WithContactProofs(contactVerification).
		WithMedia(services.NewWhatsAppMediaIntake(db, rfqRepo, rfqAttachmentRepo,
			objectStorage.Storage, wakeAttachments))
	var attachmentJobs *services.JobService
	intakeWindow := services.NewWhatsAppIntakeWindow(db, intakeWindowRepo, rfqRepo,
		rfqAttachmentRepo, objectStorage.Storage, cfg.RFQ, wakeAttachments, log).
		WithContacts(contactService)
	orderChoices := services.NewWhatsAppOrderChoices(db, repository.NewWhatsAppOrderChoiceRepository(), intakeWindow, conversationService, contactMessenger, cfg.Conversation.OrderChoiceIdle, cfg.Conversation.OrderChoiceExpiry)
	whatsAppInboundService.WithOrderChoices(orderChoices)
	rfqService.WithOrderChoices(orderChoices)
	if providers.LanguageModelBound() {
		whatsAppInboundService.WithIntakeWindow(intakeWindow)
		reader := attachmentReader(db, rfqAttachmentService, rfqAttachmentRepo, channelRepo, productRepo,
			channelSealer, objectStorage.Storage, providers.Transcriber, cfg, log)
		attachmentJobs, err = services.NewJobService(db, repository.NewJobRunRepository(), log,
			services.NewAttachmentExtractionJob(rfqAttachmentRepo, reader, rfqService, cfg.Attachment, log).
				WithIntake(intakeWindow))
		if err != nil {
			return err
		}
	}
	var gmailHandler *handler.GmailHandler
	var gmailWorker *services.GmailSyncWorker
	if cfg.Gmail.Enabled() {
		oauth, err := gmail.NewOAuth(cfg.Gmail.ClientID, cfg.Gmail.ClientSecret, cfg.Gmail.RedirectURL,
			cfg.Gmail.RequestTimeout, cfg.Gmail.MaxJSONBytes)
		if err != nil {
			return err
		}
		mailboxes := repository.NewGmailMailboxRepository()
		gmailHandler = handler.NewGmailHandler(services.NewGmailAuthorizationService(db, mailboxes,
			channelRepo, userRepo, oauth, channelSealer, cfg.Gmail.StateTTL,
			cfg.Auth.RequireVerifiedEmail), cfg.Web.BackofficeURL)
		intake := services.NewEmailInboundService(db, inboundChannelMessageRepo, rfqRepo,
			rfqAttachmentRepo, channelRepo, objectStorage.Storage, cfg.Storage.MaxFileSize).
			WithContacts(contactService).
			WithThreads(inboundChannelMessageRepo, intakeWindowRepo, rfqRepo).
			WithConversations(conversationService, cfg.Gmail.SignatureImageMaxBytes).
			WithRecordedCallback(wakeAttachments)
		gmailWorker = services.NewGmailSyncWorker(db, mailboxes, channelSealer,
			gmail.NewFactory(cfg.Gmail), services.NewEmailSyncService(intake), cfg.Gmail.PollInterval, log)
	}
	quoteService := services.NewQuoteService(db, quoteRepo, productPriceRepo, arcaEnvironment, log).
		WithAutomaticQuoteInputs(productPriceRepo).
		WithDiscountEngine(quoteDiscountRepo, promotionRepo, quoteRepo).
		WithInvoicingSwitch(invoicingRepo).
		WithCatalogRecommendations(productAlternativeRepo).
		WithRecommendationProducts(productRepo).
		WithReplyAcceptance(quoteRepo, clientActionRepo, quoteSendRepo, quoteDiscountRepo,
			handlerDecisionRepo)
	if cfg.RFQ.AutoQuoteEnabled {
		rfqService.WithAutomaticQuoting(quoteService)
	}
	recommendationRequestService := services.NewRecommendationRequestService(db, quoteRepo,
		productAlternativeRepo, productPriceRepo)
	quoteQualityService := services.NewQuoteQualityService(db, quoteQualityRepo).
		WithCorrectionLearning(quoteCorrectionService)
	quoteRepresentationService := services.NewQuoteRepresentationService(db,
		quoteRepresentationRepo, quoteRepo, objectStorage.Storage,
		branding.NewLogoLoader(cfg.QuoteLogo), quotePDF.NewQuoteRenderer(),
		cfg.Storage.SignedURLExpiry, nil, log).
		WithHandlerDecisions(services.NewHandlerDecisionSettler(handlerDecisionRepo, quoteRepo,
			quoteDiscountRepo)).
		WithSelectionPricing(promotionRepo).
		WithRecommendationProducts(productRepo)
	conversationReviewService := services.NewConversationReviewService(db, quoteRepo,
		productPriceRepo, quoteDiscountRepo, promotionRepo, handlerDecisionRepo, messageBatchRepo)
	quoteDeliveryService := services.NewQuoteDeliveryService(db, quoteSendRepo, quoteRepo, rfqRepo,
		channelRepo, branchRepo, productPriceRepo,
		whatsapp.NewMetaSender(&http.Client{Timeout: cfg.WhatsApp.RequestTimeout},
			cfg.WhatsApp.GraphAPIVersion).
			WithArgentineTestRecipientFallback(cfg.Environment == config.EnvironmentDevelopment), quoteMailService,
		quoteQualityService, cfg.Web.WebAppURL, nil, log).
		WithRepresentationService(quoteRepresentationService).
		WithSelectionSnapshots(quoteRepresentationRepo).
		WithEmailThreads(inboundChannelMessageRepo).
		WithClientActions(clientActionRepo, userRepo).
		WithMessages(quoteMessageRepo, messageBatchRepo).
		WithDraftDiscounts(quoteDiscountRepo, promotionRepo, quoteRepo).
		WithWhatsAppCredentials(channelSealer).
		WithCustomerHostnames(repository.NewCustomerAuthRepository(), cfg.CustomerAuth.LinkLocalOrigin()).
		WithPortalContacts(repository.NewClientContactRepository()).
		WithWhatsAppWindow(inboundChannelMessageRepo, domain.QuoteWhatsAppTemplates{
			Quote: cfg.WhatsApp.QuoteTemplate, Followup: cfg.WhatsApp.FollowupTemplate,
			Language: cfg.WhatsApp.TemplateLanguage})
	if gmailWorker != nil {
		quoteDeliveryService.WithEmailMetadata(gmailWorker)
	}
	clientService := services.NewClientService(db, clientRepo, tagRepo, quoteRepo, rfqRepo,
		quoteSendRepo).WithInvoicingEnvironment(arcaEnvironment).WithContactDirectory(repository.NewClientContactRepository())
	quoteDeliveryService.WithClientAssociations(clientService)
	batchChangeHandler.WithReplyAcceptance(services.ReplyAcceptancePolicy(cfg.Conversation),
		quoteSendRepo, clientActionRepo, quoteRepo, quoteDeliveryService)
	// What a MATCHED line clears to read as HIGH, on the 0..1 scale the item carries its score on.
	highConfidence := decimal.NewFromInt(int64(cfg.Catalog.MatchHighConfidencePercent)).
		Div(decimal.NewFromInt(100))
	rateLimit := deliveryhttp.RateLimit{Limiter: limiter, Identify: identifyForRateLimit(tokenService)}
	router := deliveryhttp.NewRouter(cfg, log,
		deliveryhttp.Handlers{
			Health:         handler.NewHealthHandler(db),
			Auth:           handler.NewAuthHandler(authService),
			CustomerAuth:   handler.NewCustomerAuthHandler(customerAuthService),
			CustomerOrders: handler.NewCustomerOrderHandler(services.NewCustomerOrderService(db, repository.NewCustomerOrderRepository(), cfg.CustomerAuth.OrderPageSize).WithInvoicingEnvironment(arcaEnvironment)),
			Password:       handler.NewPasswordHandler(passwordService, mailTargetLimiter),
			Verification:   handler.NewVerificationHandler(verificationService, mailTargetLimiter),
			User: handler.NewUserHandler(userService, handler.SessionPolicy{
				RequireVerifiedEmail: cfg.Auth.RequireVerifiedEmail,
				MailDelivers:         cfg.Mail.Delivers(),
			}, deliveryhttp.MailAllowance(cfg, rateLimit)),
			Branch:  handler.NewBranchHandler(branchService),
			Rfq:     handler.NewRfqHandler(rfqService, highConfidence),
			Channel: handler.NewChannelHandler(channelService).WithWhatsAppSignup(signup, signupEnabled, cfg.WhatsApp.SignupAppID, cfg.WhatsApp.SignupConfigID, cfg.WhatsApp.GraphAPIVersion),
			Product: handler.NewProductHandler(productService, cfg.Storage.MaxFileSize),
			LearnedSynonym: handler.NewLearnedSynonymHandler(services.NewLearnedSynonymService(db,
				quoteCorrectionRepo, productSynonymRepo, cfg.QuoteCorrection, cfg.Catalog.MaxPageSize)),
			BranchCatalog:         handler.NewBranchCatalogHandler(branchCatalogService),
			RFQ:                   handler.NewRFQHandler(rfqService, cfg.Storage.MaxFileSize, highConfidence),
			RFQAttachment:         handler.NewRFQAttachmentHandler(rfqAttachmentService, cfg.Storage.MaxFileSize),
			InboundMessage:        handler.NewInboundMessageHandler(rfqService, highConfidence),
			PublicRFQ:             handler.NewPublicRFQHandler(publicRFQService, cfg.Storage.MaxFileSize),
			AlternativeSuggestion: handler.NewAlternativeSuggestionHandler(alternativeSuggestionService),
			Quote: handler.NewQuoteHandler(quoteService, quoteDeliveryService,
				quoteRepresentationService, highConfidence),
			RecommendationRequest: handler.NewRecommendationRequestHandler(recommendationRequestService),
			Conversation:          handler.NewConversationHandler(conversationReviewService),
			QuoteFollowup: handler.NewQuoteFollowupHandler(services.NewQuoteFollowupService(db,
				quoteRepo, accountRepo, clientRepo)),
			Client:         handler.NewClientHandler(clientService),
			ClientContacts: handler.NewClientContactHandler(contactService).WithVerification(contactVerification),
			Prices:         handler.NewProductPriceHandler(productPriceImportService, cfg.PriceImport.MaxBytes),
			CatalogImport:  handler.NewCatalogImportHandler(catalogImportService, cfg.CatalogImport.MaxBytes),
			DataExport:     handler.NewDataExportHandler(dataExportService),
			Account:        handler.NewAccountHandler(accountService),
			SignupInvite:   handler.NewSignupInviteHandler(signupInviteService),
			CustomerPortal: handler.NewCustomerPortalHandler(services.NewCustomerPortalService(db, repository.NewCustomerPortalRepository(), cfg.CustomerPortal)),
			AccountLogo:    handler.NewBrandLogoHandler(accountService, cfg.Storage.MaxFileSize),
			Onboarding:     handler.NewOnboardingHandler(onboardingService),
			WhatsApp: handler.NewWhatsAppWebhookHandler(cfg.WhatsApp.AppSecret,
				cfg.WhatsApp.WebhookMaxBytes, whatsAppInboundService).WithSignupVerifyToken(cfg.WhatsApp.SignupVerifyToken).
				WithDeliveryStatuses(services.NewWhatsAppDeliveryStatusService(db, inboundRoutingService,
					quoteSendRepo, log)),
			Gmail:     gmailHandler,
			File:      fileHandler(objectStorage),
			ARCASetup: handler.NewARCASetupHandler(arcaSetupService),
			Invoice:   handler.NewInvoiceHandler(invoiceService, cfg.Storage.MaxFileSize),
			Promotion: handler.NewPromotionHandler(services.NewPromotionService(db, promotionRepo)),
			Combo: handler.NewComboHandler(services.NewComboService(db, comboRepo), rfqService,
				highConfidence),
			Report: handler.NewSellerReportHandler(services.NewSellerReportService(db,
				repository.NewSellerReportRepository(), quotePDF.NewSellerReportRenderer(),
				services.SellerReportSettings{
					MaxRangeDays:   cfg.Reports.MaxRangeDays,
					HighConfidence: highConfidence,
				})),
		},
		deliveryhttp.Auth{Verifier: tokenService, Resolver: authService, Customer: customerAuthService},
		rateLimit,
	)

	server := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      router,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	// Stopped and awaited before the pools close, whichever way run returns.
	tickerCtx, stopTicker := context.WithCancel(ctx)
	tickerDone := make(chan struct{})
	go func() {
		defer close(tickerDone)
		conversationTicker.Run(tickerCtx)
	}()
	var gmailDone chan struct{}
	if gmailWorker != nil {
		gmailDone = make(chan struct{})
		go func() { defer close(gmailDone); gmailWorker.Run(tickerCtx) }()
	}
	var attachmentDone chan struct{}
	if attachmentJobs != nil {
		attachmentDone = make(chan struct{})
		go func() {
			defer close(attachmentDone)
			runAttachmentWake(tickerCtx, attachmentWake, attachmentJobs, cfg.Gmail.PollInterval, cfg.Job.Timeout, log)
		}()
		// A restart drops the in-memory wake of every open intake window, so the sweep also looks
		// at boot and then once per idle span.
		go func() {
			wakeAttachments()
			beat := time.NewTicker(cfg.RFQ.IntakeWindowIdle)
			defer beat.Stop()
			for {
				select {
				case <-tickerCtx.Done():
					return
				case <-beat.C:
					wakeAttachments()
				}
			}
		}()
	}
	defer func() {
		stopTicker()
		<-tickerDone
		if gmailDone != nil {
			<-gmailDone
		}
		if attachmentDone != nil {
			<-attachmentDone
		}
	}()

	serverErr := make(chan error, 1)
	go func() {
		log.Info("api listening", slog.String("port", cfg.Server.Port),
			slog.String("environment", string(cfg.Environment)))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// attachmentReader is the sweep's file reader: stored files, the ones WhatsApp still holds, and
// recordings transcribed with the account's own product names.
func attachmentReader(db *repository.DB, files *services.RFQAttachmentService,
	attachments *repository.RFQAttachmentRepository, channels *repository.ChannelRepository,
	products *repository.ProductRepository, sealer *secrets.AESGCM, storage domain.ObjectStorage,
	transcriber domain.Transcriber, cfg *config.Config, log *slog.Logger,
) *services.RFQAttachmentService {
	fetcher := whatsapp.NewMetaMediaFetcher(&http.Client{Timeout: cfg.WhatsApp.RequestTimeout},
		cfg.WhatsApp.GraphAPIVersion)
	return files.WithStoredReading(transcriber, cfg.RFQ.MaxTextCharacters, cfg.RFQ.MaxSpreadsheetRows).
		WithWhatsAppMedia(services.NewWhatsAppMediaSource(db, channels, attachments, sealer,
			fetcher, storage, cfg.Storage.MaxFileSize)).
		WithTranscriptionVocabulary(services.NewTranscriptionVocabulary(db, products, log).For)
}

func runAttachmentWake(ctx context.Context, wake chan struct{}, jobs *services.JobService,
	interval, timeout time.Duration, log *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		run, err := jobs.Run(runCtx, "attachment-extraction")
		cancel()
		if err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, "immediate attachment extraction failed", slog.Any("error", err))
		}
		if err == nil && (run == nil || run.Scanned > 0) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}
}

func identifyForRateLimit(tokens *services.TokenService) func(string) (string, bool) {
	return func(raw string) (string, bool) {
		claims, err := tokens.ParseAccessToken(raw)
		if err != nil {
			return "", false
		}
		return claims.UserID.String(), true
	}
}

func newMailer(cfg *config.Config, log *slog.Logger) (domain.Mailer, error) {
	switch cfg.Mail.Provider {
	case config.MailProviderConsole:
		log.Warn("outbound mail goes to the log, not to a recipient",
			slog.String("provider", string(cfg.Mail.Provider)))
		return mail.NewConsoleMailer(log, cfg.Mail.FromAddress), nil
	case config.MailProviderSMTP:
		return mail.NewSMTPMailer(cfg.Mail), nil
	default:
		return nil, fmt.Errorf("no mail adapter for provider %q", cfg.Mail.Provider)
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}
	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func parseLevel(raw string) slog.Level {
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func fileHandler(set storageprovider.Set) *handler.FileHandler {
	if set.Local == nil {
		return nil
	}
	return handler.NewFileHandler(set.Local)
}
