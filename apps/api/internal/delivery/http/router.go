// Package http wires the routes onto a Gin engine. It owns no business logic — the
// handlers it mounts do that, and the composition root builds them.
package http

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	swaggerfiles "github.com/swaggo/files"
	ginswagger "github.com/swaggo/gin-swagger"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/handler"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/middleware"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/storage"

	// The generated spec registers itself on import. It is regenerated from the handler
	// annotations by `pnpm docs:api`, and CI fails if the committed copy is stale.
	_ "github.com/santialemarino/coti/apps/api/docs"
)

// apiPrefix is where every versioned route is mounted.
const apiPrefix = "/v1"

// mailScope is the per-caller allowance for every route that mails someone.
const mailScope = "mail"

// Handlers carries every handler the router mounts.
type Handlers struct {
	ClientContacts        *handler.ClientContactHandler
	Health                *handler.HealthHandler
	Auth                  *handler.AuthHandler
	CustomerAuth          *handler.CustomerAuthHandler
	CustomerOrders        *handler.CustomerOrderHandler
	Password              *handler.PasswordHandler
	Verification          *handler.VerificationHandler
	User                  *handler.UserHandler
	Branch                *handler.BranchHandler
	Rfq                   *handler.RfqHandler
	Channel               *handler.ChannelHandler
	Product               *handler.ProductHandler
	LearnedSynonym        *handler.LearnedSynonymHandler
	AlternativeSuggestion *handler.AlternativeSuggestionHandler
	BranchCatalog         *handler.BranchCatalogHandler
	RFQ                   *handler.RFQHandler
	RFQAttachment         *handler.RFQAttachmentHandler
	InboundMessage        *handler.InboundMessageHandler
	PublicRFQ             *handler.PublicRFQHandler
	Quote                 *handler.QuoteHandler
	RecommendationRequest *handler.RecommendationRequestHandler
	Conversation          *handler.ConversationHandler
	QuoteFollowup         *handler.QuoteFollowupHandler
	Client                *handler.ClientHandler
	Account               *handler.AccountHandler
	SignupInvite          *handler.SignupInviteHandler
	CustomerPortal        *handler.CustomerPortalHandler
	AccountLogo           *handler.BrandLogoHandler
	Prices                *handler.ProductPriceHandler
	CatalogImport         *handler.CatalogImportHandler
	DataExport            *handler.DataExportHandler
	Onboarding            *handler.OnboardingHandler
	WhatsApp              *handler.WhatsAppWebhookHandler
	Gmail                 *handler.GmailHandler
	ARCASetup             *handler.ARCASetupHandler
	Invoice               *handler.InvoiceHandler
	Promotion             *handler.PromotionHandler
	Combo                 *handler.ComboHandler
	Report                *handler.SellerReportHandler
	// File is nil unless the local storage adapter is bound.
	File *handler.FileHandler
}

// Auth carries what the authentication middleware needs to resolve a tenant.
type Auth struct {
	Verifier middleware.AccessVerifier
	Resolver middleware.TenantResolver
	Customer middleware.CustomerSessionVerifier
}

// RateLimit carries the counter and the identity reader the limiter counts by.
type RateLimit struct {
	Limiter  middleware.Limiter
	Identify func(token string) (string, bool)
}

// NewRouter builds the engine with the global middleware and mounts every route.
func NewRouter(cfg *config.Config, log *slog.Logger, h Handlers, auth Auth, rl RateLimit) *gin.Engine {
	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(middleware.RequestID(), middleware.Logger(log), middleware.Recovery(log))

	r.GET("/health", h.Health.Live)
	r.GET("/ready", h.Health.Ready)
	if h.WhatsApp != nil {
		r.GET(apiPrefix+"/webhooks/whatsapp", h.WhatsApp.Verify)
		r.POST(apiPrefix+"/webhooks/whatsapp", h.WhatsApp.Receive)
	}

	if !cfg.IsProduction() {
		r.GET("/swagger/*any", ginswagger.WrapHandler(swaggerfiles.Handler))
	}

	limit := func(scope string, max int) gin.HandlerFunc {
		return middleware.RateLimit(rl.Limiter, rateLimitOptions(cfg, rl, scope, max))
	}
	// Counts each request twice, by customer and by address, so neither many accounts behind one
	// address nor one account across many addresses gets past it.
	customerLimit := func(scope string, max int) []gin.HandlerFunc {
		perCustomer := rateLimitOptions(cfg, rl, scope, max)
		perCustomer.PerCustomer = true
		return []gin.HandlerFunc{limit(scope+"-ip", max), middleware.RateLimit(rl.Limiter, perCustomer)}
	}

	if h.CustomerAuth != nil && auth.Customer != nil {
		customers := r.Group(apiPrefix+"/customer/sites/:hostname", limit("global", cfg.RateLimit.Global))
		customers.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store") })
		credentialBody := func(c *gin.Context) { c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32768) }
		customers.GET("/auth/google/options", h.CustomerAuth.GoogleOptions)
		customers.POST("/auth/google/exchange", credentialBody, limit("customer-login", cfg.RateLimit.Credentials), h.CustomerAuth.GoogleExchange)
		customers.POST("/auth/google/complete", credentialBody, limit("customer-signup", cfg.RateLimit.Signup), h.CustomerAuth.CompleteGoogle)
		// Recovery is counted per address and per account named, so neither side gets around it.
		perAccount := func(scope string, max int, key func(*gin.Context) (string, bool)) gin.HandlerFunc {
			return middleware.RateLimitBy(rl.Limiter, rateLimitOptions(cfg, rl, scope, max), key)
		}
		customers.POST("/auth/recovery/options", credentialBody, limit("customer-recovery", cfg.RateLimit.Credentials),
			perAccount("customer-recovery-account", cfg.RateLimit.Credentials, middleware.JSONBodyKey(func(b dto.CustomerRecoveryOptionsRequest) (string, bool) { return recoveryTaxIDKey(b.TaxID) })),
			h.CustomerAuth.RecoveryOptions)
		customers.POST("/auth/recovery/code", credentialBody, limit("customer-recovery-code", cfg.RateLimit.Mail),
			perAccount("customer-recovery-code-account", cfg.RateLimit.Mail, middleware.JSONBodyKey(func(b dto.CustomerRecoveryCodeRequest) (string, bool) { return recoveryTaxIDKey(b.TaxID) })),
			h.CustomerAuth.RecoveryCode)
		customers.POST("/auth/recovery/reset", credentialBody, limit("customer-recovery-reset", cfg.RateLimit.Credentials),
			perAccount("customer-recovery-reset-code", cfg.RateLimit.Credentials, middleware.JSONBodyKey(func(b dto.CustomerRecoveryResetRequest) (string, bool) {
				return "id:" + b.ID.String(), b.ID != uuid.Nil
			})),
			h.CustomerAuth.RecoveryReset)
		customers.POST("/auth/register", credentialBody, limit("customer-signup", cfg.RateLimit.Signup), h.CustomerAuth.Register)
		customers.POST("/auth/login", credentialBody, limit("customer-login", cfg.RateLimit.Credentials), h.CustomerAuth.Login)
		customers.Use(middleware.RequireCustomer(auth.Customer))
		customers.GET("/me", h.CustomerAuth.Me)
		if h.ClientContacts != nil {
			customers.GET("/profile", h.ClientContacts.GetProfile)
			customers.PUT("/profile/main-contact", append(customerLimit("customer-profile", cfg.RateLimit.Profile), h.ClientContacts.SetMainContact)...)
			customers.PUT("/profile", append(customerLimit("customer-profile", cfg.RateLimit.Profile), h.ClientContacts.UpdateProfile)...)
			customers.POST("/profile/contacts/verification", append(customerLimit("contact-request", cfg.RateLimit.ContactVerification), h.ClientContacts.RequestVerification)...)
			customers.POST("/profile/contacts/verification/confirm", append(customerLimit("contact-confirm", cfg.RateLimit.ContactVerification), h.ClientContacts.ConfirmVerification)...)
			customers.GET("/profile/contacts/verification/:id", h.ClientContacts.GetVerification)
		}
		customers.POST("/auth/logout", h.CustomerAuth.Logout)
		customers.POST("/auth/google/link", credentialBody, h.CustomerAuth.LinkGoogle)
		if h.PublicRFQ != nil {
			customers.POST("/rfq-channels/:channelId/requests", limit("customer-rfq", cfg.RateLimit.AI), h.PublicRFQ.Create)
		}
		if h.CustomerOrders != nil {
			customers.GET("/orders", h.CustomerOrders.List)
			customers.GET("/orders/:rfqId", h.CustomerOrders.Get)
			customers.GET("/quote-sends/:token/order", h.CustomerOrders.GetByToken)
			customers.GET("/quote-sends/:token", h.CustomerOrders.AuthorizeDelivery, h.Quote.ResolvePublic)
			customers.POST("/quote-sends/:token/viewed", limit("quote-view", cfg.RateLimit.Global), h.CustomerOrders.AuthorizeDelivery, h.Quote.MarkViewed)
			customers.POST("/quote-sends/:token/preview", limit("quote-preview", cfg.RateLimit.Global), h.CustomerOrders.AuthorizeDelivery, h.Quote.PreviewPublic)
			customers.POST("/quote-sends/:token/action", limit("quote-action", cfg.RateLimit.Global), h.CustomerOrders.AuthorizeDelivery, h.Quote.RespondPublic)
		}
	}

	v1 := r.Group(apiPrefix,
		limit("global", cfg.RateLimit.Global),
		middleware.Authenticate(auth.Verifier, auth.Resolver))

	if h.File != nil {
		v1.GET(strings.TrimPrefix(storage.LinkPath, apiPrefix)+"/*key", h.File.Get)
	}

	public := v1.Group("/public")
	if h.PublicRFQ != nil {
		public.GET("/rfq-sites/:hostname", h.PublicRFQ.GetSite)
		public.GET("/rfq-channels/:channelId", h.PublicRFQ.GetDestination)
		public.POST("/rfq-channels/:channelId/requests", func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
	}
	mail := limit(mailScope, cfg.RateLimit.Mail)

	public.POST("/auth/login", limit("login", cfg.RateLimit.Credentials), h.Auth.Login)
	public.POST("/auth/refresh", h.Auth.Refresh)

	public.POST("/auth/forgot-password", mail, h.Password.Forgot)
	public.POST("/auth/reset-password", limit("reset", cfg.RateLimit.Credentials), h.Password.Reset)

	public.POST("/auth/verify-email", limit("verify", cfg.RateLimit.Credentials), h.Verification.Confirm)
	public.POST("/auth/resend-verification", mail, h.Verification.Resend)

	public.POST("/accounts", limit("signup", cfg.RateLimit.Signup), h.Account.Register)
	public.POST("/signup-invites/check", limit("signup-invite", cfg.RateLimit.Credentials), h.SignupInvite.Check)
	public.GET("/product-images/:accountId/:productId/:imageId", h.Product.GetImage)
	if h.AccountLogo != nil {
		public.GET("/account-logos/:accountId/:logoId", h.AccountLogo.Get)
	}
	if h.Gmail != nil {
		public.GET("/gmail/callback", limit("gmail-oauth", cfg.RateLimit.Credentials), h.Gmail.Callback)
	}
	if h.CustomerAuth != nil {
		public.GET("/quote-sends/:token/site", h.CustomerAuth.GetDeliverySite)
	}
	public.GET("/quote-sends/:token", func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
	public.POST("/quote-sends/:token/action", func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })

	authed := v1.Group("", middleware.RequireTenant())

	// The three an unconfirmed address does not close, because they are the only way out of
	// that state: closing them would trap whoever mistyped theirs at signup.
	authed.POST("/auth/logout", h.Auth.Logout)
	// The frontend reads its own identity here instead of decoding the access token.
	authed.GET("/me", h.User.Me)
	// On the mail allowance: it sends to an address the caller names.
	authed.POST("/auth/change-email", mail, h.Verification.ChangeEmail)

	// Using the product needs a confirmed address. Everything below is closed until then.
	verified := authed.Group("", middleware.RequireVerifiedEmail(cfg.Auth.RequireVerifiedEmail))
	if h.ARCASetup != nil {
		arca := verified.Group("/arca/setup", middleware.RequireAdmin())
		arca.Use(func(c *gin.Context) { c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32768) })
		arca.GET("", h.ARCASetup.Get)
		arca.POST("", limit("arca-setup", cfg.RateLimit.Credentials), h.ARCASetup.Create)
		arca.PUT("/certificate", h.ARCASetup.Upload)
		arca.DELETE("", h.ARCASetup.Delete)
	}
	verified.POST("/auth/change-password", h.Password.Change)

	ai := limit("ai", cfg.RateLimit.AI)
	verified.POST("/rfqs/text-drafts", ai, h.RFQ.CreateTextDraft)
	verified.POST("/rfqs/file-drafts", ai, h.RFQ.CreateFileDraft)
	rfqs := verified.Group("/rfqs")
	rfqs.GET("/:rfqId", h.Rfq.Get)
	rfqs.POST("/:rfqId/assign", h.Rfq.AssignAsSelf)
	// Overwriting who owns an order is an admin's power: a seller draws from the unclaimed
	// pool, an admin steers the whole branch.
	rfqs.PUT("/:rfqId/seller", middleware.RequireAdmin(), h.Rfq.SetSeller)
	rfqs.PUT("/:rfqId/archive", h.Rfq.SetFailedArchived)
	rfqs.POST("/:rfqId/split-appended", h.Rfq.SplitAppended)
	rfqs.POST("/:rfqId/name-suggestion/dismiss", h.Rfq.DismissNameSuggestion)
	rfqs.POST("/:rfqId/held-material/read", h.Rfq.ReadHeldMaterial)
	rfqs.GET("/:rfqId/attachments", h.RFQAttachment.List)
	rfqs.POST("/:rfqId/attachments", h.RFQAttachment.Upload)
	inbound := verified.Group("/inbound-messages")
	inbound.GET("/non-orders", h.InboundMessage.ListNonOrders)
	inbound.POST("/:messageId/order", ai, h.InboundMessage.CreateOrder)
	inbound.POST("/:messageId/dismiss", h.InboundMessage.Dismiss)

	// Reading is not admin-only: a text draft has to name the channel its order arrived through,
	// so any seller needs the list. Configuring one, credentials included, is admin-only.
	channels := verified.Group("/channels")
	channels.GET("", h.Channel.List)
	channelAdmin := channels.Group("", middleware.RequireAdmin())
	channelAdmin.POST("", h.Channel.Create)
	channelAdmin.PUT("/:channelId", h.Channel.Update)
	channelAdmin.PATCH("/:channelId/whatsapp", h.Channel.UpdateWhatsApp)
	channelAdmin.GET("/:channelId/whatsapp/signup", h.Channel.GetWhatsAppSignup)
	channelAdmin.POST("/:channelId/whatsapp/signup", limit("whatsapp-signup", cfg.RateLimit.Credentials), h.Channel.ConnectWhatsAppSignup)
	channelAdmin.DELETE("/:channelId", h.Channel.Delete)
	gmailStart := gin.HandlerFunc(func(c *gin.Context) { handler.Respond(c, domain.ErrNotConfigured) })
	if h.Gmail != nil {
		gmailStart = h.Gmail.Start
	}
	channelAdmin.POST("/:channelId/gmail/authorization", limit("gmail-oauth", cfg.RateLimit.Credentials), gmailStart)

	// Accepting the materials is what prices the quote, so the route names the seller's action
	// rather than the calculation behind it. It reaches no provider, so it needs no allowance of
	// its own beyond the global one.
	quotes := verified.Group("/quotes")
	quotes.POST("/:quoteId/accept-materials", h.Quote.AcceptMaterials)
	quotes.POST("/:quoteId/recommendations/search", h.RecommendationRequest.Search)
	quotes.POST("/:quoteId/recommendations/fill", h.RecommendationRequest.FillVacant)
	quotes.POST("/:quoteId/items/:itemId/recommendations/:recommendationType/add", h.RecommendationRequest.AddIfVacant)
	quotes.POST("/:quoteId/representations", h.Quote.GenerateRepresentation)
	quotes.PATCH("/:quoteId/items/:itemId/alternatives/:alternativeId", h.Quote.ApproveAlternative)
	quotes.DELETE("/:quoteId/items/:itemId/alternatives/:alternativeId", h.Quote.DeleteRecommendationAlternative)
	quotes.PUT("/:quoteId/items/:itemId/recommendations/:recommendationType", h.Quote.SetRecommendationAlternative)
	quotes.GET("/:quoteId/delivery-preset", h.Quote.DeliveryPreset)
	quotes.POST("/:quoteId/sends", h.Quote.Send)
	quotes.POST("/:quoteId/transition", h.Quote.Transition)
	quotes.POST("/:quoteId/reactivate", h.Quote.Reactivate)
	quotes.POST("/:quoteId/acceptance/confirm", h.Quote.ConfirmAcceptance)
	quotes.POST("/:quoteId/acceptance/undo", h.Quote.UndoAcceptance)
	quotes.POST("/:quoteId/accept-sent-version", h.Quote.AcceptSentVersion)
	quotes.POST("/:quoteId/archive", h.Quote.Archive)
	quotes.POST("/:quoteId/followup-draft", h.QuoteFollowup.Draft)
	quotes.POST("/:quoteId/discard-ai-changes", h.Conversation.DiscardAIChanges)
	quotes.POST("/:quoteId/customer-reply/read", h.Conversation.ReadCustomerReply)
	quotes.POST("/:quoteId/message-batches/:batchId/retry", h.Conversation.RetryBatch)
	quotes.POST("/:quoteId/unarchive", h.Quote.Unarchive)
	quotes.POST("/:quoteId/payment", h.Quote.MarkPaid)
	quotes.DELETE("/:quoteId/payment", h.Quote.UnmarkPaid)
	quotes.POST("/:quoteId/invoice-waiver", h.Quote.WaiveInvoice)
	quotes.DELETE("/:quoteId/invoice-waiver", h.Quote.RestoreInvoiceWait)
	quotes.GET("/:quoteId/client-association", h.Client.GetQuoteAssociation)
	quotes.PUT("/:quoteId/client-association", h.Client.AssociateQuote)
	quotes.POST("/:quoteId/items", h.Rfq.AddItem)
	quotes.GET("/:quoteId/combo-suggestions", h.Combo.Suggestions)
	quotes.POST("/:quoteId/combo-suggestions/:comboId/add", h.Combo.AddItems)
	quotes.POST("/:quoteId/items/confirm-suggested", h.Rfq.ConfirmSuggested)
	quotes.PATCH("/:quoteId/items/:itemId", h.Rfq.UpdateItem)
	quotes.POST("/:quoteId/contacted", h.Rfq.MarkContacted)
	quotes.DELETE("/:quoteId/items/:itemId", h.Rfq.DeleteItem)
	quotes.POST("/:quoteId/discounts", h.Rfq.AddDiscount)
	quotes.PATCH("/:quoteId/discounts/:discountId", h.Rfq.UpdateDiscount)
	quotes.DELETE("/:quoteId/discounts/:discountId", h.Rfq.DeleteDiscount)

	if h.Invoice != nil {
		verified.GET("/invoices", h.Invoice.List)
		verified.GET("/invoices/:invoiceId/pdf", h.Invoice.DownloadPDF)
		verified.POST("/invoices/:invoiceId/recover", h.Invoice.Recover)
		verified.POST("/invoices/:invoiceId/credit-note", h.Invoice.IssueCreditNote)
		quotes.GET("/awaiting-invoice", h.Invoice.ListAwaitingInvoice)
		quotes.GET("/:quoteId/invoice", h.Invoice.Preview)
		quotes.POST("/:quoteId/invoice", h.Invoice.Issue)
	}
	if h.Report != nil {
		verified.GET("/reports", h.Report.Get)
		verified.GET("/reports/pdf", h.Report.DownloadPDF)
	}
	clients := verified.Group("/clients")
	clients.GET("", h.Client.List)
	if h.ClientContacts != nil {
		clients.POST("/:clientId/registration-link", h.ClientContacts.SendRegistrationLink)
		verified.GET("/client-contact-suggestions", h.ClientContacts.ListSuggestions)
		verified.PUT("/client-contact-suggestions/:suggestionId", h.ClientContacts.ResolveSuggestion)
		clients.GET("/:clientId/merge-candidates", h.ClientContacts.ListMergeCandidates)
		clients.PUT("/:clientId/name", h.ClientContacts.RenameClient)
		clients.POST("/:clientId/merge", h.ClientContacts.MergeClients)
	}
	clients.GET("/:clientId", h.Client.Get)
	clients.DELETE("/:clientId", middleware.RequireAdmin(), h.Client.Delete)
	if h.Invoice != nil {
		clients.GET("/:clientId/fiscal", h.Invoice.GetClientFiscal)
		clients.PUT("/:clientId/fiscal", h.Invoice.UpdateClientFiscal)
	}
	clients.PUT("/:clientId/notes", h.Client.UpdateNotes)
	clients.PUT("/:clientId/tags", h.Client.ReplaceTags)
	clients.PUT("/:clientId/tag-exclusions/:tagId", h.Client.SetTagExclusion)

	tags := verified.Group("/tags")
	tags.GET("", h.Client.ListTags)
	tags.POST("", h.Client.CreateTag)
	tagRules := tags.Group("/rules", middleware.RequireAdmin())
	tagRules.GET("", h.Client.ListTagRules)
	tagRules.PUT("/:kind", h.Client.UpdateTagRule)

	if !cfg.IsProduction() {
		verified.POST("/dev/whatsapp/messages", ai, h.RFQ.CreateWhatsAppMockDraft)
	}

	account := verified.Group("/account")
	account.GET("", h.Account.Get)
	if h.CustomerPortal != nil {
		portal := account.Group("/portal", middleware.RequireAdmin())
		portal.GET("", h.CustomerPortal.Get)
		portal.GET("/availability", h.CustomerPortal.Available)
		portal.PUT("", h.CustomerPortal.Update)
	}
	account.PUT("", middleware.RequireAdmin(), h.Account.Update)
	if h.AccountLogo != nil {
		account.POST("/logo", middleware.RequireAdmin(), h.AccountLogo.Upload)
	}

	onboarding := verified.Group("/onboarding", middleware.RequireAdmin())
	onboarding.GET("", h.Onboarding.Get)
	onboarding.GET("/readiness", h.Onboarding.GetReadiness)
	onboarding.PUT("", h.Onboarding.SaveProgress)
	onboarding.POST("/complete", h.Onboarding.Complete)
	onboarding.POST("/dismiss", h.Onboarding.Dismiss)
	onboarding.POST("/resume", h.Onboarding.Resume)
	onboarding.POST("/checklist/hide", h.Onboarding.HideChecklist)
	onboarding.POST("/checklist/show", h.Onboarding.ShowChecklist)

	// The branch switcher needs the list before it can send X-Branch-Id, so reading is not
	// admin-only: the repository already narrows a seller to their assignments. Writing is.
	branches := verified.Group("/branches")
	branches.GET("", h.Branch.List)
	branchAdmin := branches.Group("", middleware.RequireAdmin())
	branchAdmin.POST("", h.Branch.Create)
	branchAdmin.PUT("/:branchId", h.Branch.Update)
	branchAdmin.DELETE("/:branchId", h.Branch.Delete)

	// Manual RFQ intake.
	verified.GET("/rfqs", h.Rfq.List)
	verified.POST("/rfqs", h.Rfq.Create)

	// The manual RFQ creator offers the assignable sellers before the order exists, so the
	// list is not admin-only: it narrows to the branch the X-Branch-Id header named, and the
	// same header the creator will send when the RFQ is created.
	verified.GET("/sellers", h.User.ListSellers)

	// Account configuration is admin-only. RequireAdmin runs after RequireTenant, which is what
	// put the role on the context.
	admin := verified.Group("", middleware.RequireAdmin())
	admin.GET("/product-prices/export", h.Prices.Export)
	admin.POST("/product-prices/import/preview", h.Prices.PreviewImport)
	admin.POST("/product-prices/import/confirm", h.Prices.ConfirmImport)
	admin.GET("/products/export", h.CatalogImport.Export)
	admin.POST("/products/import/preview", h.CatalogImport.Preview)
	admin.POST("/products/import/confirm", h.CatalogImport.Confirm)
	admin.GET("/product-taxonomy", h.CatalogImport.Taxonomy)
	admin.GET("/exports/:entity", h.DataExport.Export)
	admin.GET("/promotions", h.Promotion.List)
	admin.GET("/promotions/:promotionId", h.Promotion.Get)
	admin.POST("/promotions", h.Promotion.Create)
	admin.PUT("/promotions/:promotionId", h.Promotion.Replace)
	admin.GET("/combos", h.Combo.List)
	admin.GET("/combos/:comboId", h.Combo.Get)
	admin.POST("/combos", h.Combo.Create)
	admin.PUT("/combos/:comboId", h.Combo.Replace)
	admin.PUT("/invoicing/enabled", h.Account.SetInvoicingEnabled)
	if h.Invoice != nil {
		admin.GET("/invoicing/settings", h.Invoice.GetSettings)
		admin.PUT("/invoicing/settings", h.Invoice.UpdateSettings)
		admin.PUT("/invoicing/points-of-sale", h.Invoice.UpdatePointsOfSale)
	}

	users := verified.Group("/users", middleware.RequireAdmin())
	users.GET("", h.User.List)
	users.POST("", h.User.Create)
	users.GET("/:userId", h.User.Get)
	users.PUT("/:userId", h.User.Update)
	users.DELETE("/:userId", h.User.Delete)
	users.POST("/:userId/password-reset", mail, h.Password.AdminReset)
	users.POST("/:userId/invite", mail, h.User.ResendInvite)

	// The catalog itself is account-scoped, so those routes need no active branch. The
	// per-branch ones below take it from the X-Branch-Id header the middleware validated.
	products := verified.Group("/products")
	products.GET("", h.Product.List)
	products.GET("/:productId", h.Product.Get)
	productAdmin := products.Group("", middleware.RequireAdmin())
	productAdmin.POST("", h.Product.Create)
	productAdmin.PUT("/:productId", h.Product.Update)
	productAdmin.DELETE("/:productId", h.Product.Delete)
	productAdmin.POST("/:productId/image", h.Product.UploadImage)
	productAdmin.GET("/learned-synonyms", h.LearnedSynonym.List)
	productAdmin.POST("/learned-synonyms/:suggestionId/approve", h.LearnedSynonym.Approve)
	productAdmin.POST("/learned-synonyms/:suggestionId/dismiss", h.LearnedSynonym.Dismiss)
	productAdmin.GET("/alternative-suggestions", h.AlternativeSuggestion.List)
	productAdmin.POST("/alternative-suggestions/approve", h.AlternativeSuggestion.Approve)
	products.GET("/:productId/synonyms", h.Product.ListSynonyms)
	products.POST("/:productId/synonyms", h.Product.AddSynonym)
	products.DELETE("/:productId/synonyms/:synonymId", h.Product.RemoveSynonym)
	products.GET("/:productId/alternatives", h.Product.ListAlternatives)
	products.POST("/:productId/alternatives", h.Product.AddAlternative)
	products.DELETE("/:productId/alternatives/:alternativeId", h.Product.RemoveAlternative)
	products.PUT("/:productId/recommendations/:recommendationType", h.Product.SetRecommendation)
	products.GET("/:productId/availability", h.BranchCatalog.ListAvailability)
	products.PUT("/:productId/availability", h.BranchCatalog.SetAvailability)
	products.GET("/:productId/prices", h.BranchCatalog.ListPrices)
	products.POST("/:productId/prices", h.BranchCatalog.SetPrice)

	return r
}

// MailAllowance is the per-caller mail allowance for a handler that mails only on some requests,
// counting into the same bucket as the mail routes.
func MailAllowance(cfg *config.Config, rl RateLimit) middleware.Allowance {
	return middleware.NewAllowance(rl.Limiter, rateLimitOptions(cfg, rl, mailScope, cfg.RateLimit.Mail))
}

// recoveryTaxIDKey buckets every spelling of one CUIT/CUIL together and refuses anything that is not one.
func recoveryTaxIDKey(raw string) (string, bool) {
	taxID := domain.NormalizeTaxID(raw)
	return "tax_id:" + taxID, domain.ValidCUIT(taxID)
}

func rateLimitOptions(cfg *config.Config, rl RateLimit, scope string, max int) middleware.RateLimitOptions {
	return middleware.RateLimitOptions{
		Scope:            scope,
		Limit:            max,
		Window:           cfg.RateLimit.Window,
		Enabled:          cfg.RateLimit.Enabled,
		TrustedProxyHops: cfg.RateLimit.TrustedProxyHops,
		TrustedProxies:   cfg.RateLimit.TrustedProxies,
		Identify:         rl.Identify,
	}
}
