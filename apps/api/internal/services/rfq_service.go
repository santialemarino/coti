package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

// rfqRepository is the RFQ persistence surface the service needs.
type rfqRepository interface {
	SetFailedArchived(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID, bool) error
	Create(ctx context.Context, q repository.Querier, accountID uuid.UUID, in domain.NewRFQ) (*domain.RFQ, error)
	GetByID(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID) (*domain.RFQ, error)
	UpdateStatus(ctx context.Context, q repository.Querier, accountID, id uuid.UUID, status domain.RFQStatus) (*domain.RFQ, error)
	AppendStatusChange(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID, previousStatus *domain.RFQStatus, newStatus domain.RFQStatus, userID *uuid.UUID) (*domain.RFQStatusChange, error)
	ListStatusChanges(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID) ([]domain.RFQStatusChange, error)
	ListByTenant(ctx context.Context, q repository.Querier, tenant domain.Tenant, includeArchived bool, env domain.ARCAEnvironment, staleAfter time.Duration) ([]domain.RfqListItem, error)
	GetByRFQID(ctx context.Context, q repository.Querier, tenant domain.Tenant, rfqID uuid.UUID, env domain.ARCAEnvironment, staleAfter time.Duration) (*domain.RfqListItem, error)
	AssignSeller(ctx context.Context, q repository.Querier, tenant domain.Tenant, rfqID uuid.UUID) (*domain.Quote, error)
	SetSeller(ctx context.Context, q repository.Querier, tenant domain.Tenant, rfqID uuid.UUID, sellerID *uuid.UUID) (*domain.Quote, error)
	GetManualEntryChannelID(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID) (uuid.UUID, error)
	CountProductsInAccount(ctx context.Context, q repository.Querier, accountID uuid.UUID, productIDs []uuid.UUID) (int, error)
	CreateManualEntry(ctx context.Context, q repository.Querier, tenant domain.Tenant, channelID uuid.UUID, in domain.NewRfq, now time.Time) (*domain.RfqCreation, error)
}

// quoteDraftRepository is the quote persistence surface for creating draft versions.
type quoteDraftRepository interface {
	Create(ctx context.Context, q repository.Querier, accountID uuid.UUID, in domain.NewQuote) (*domain.Quote, error)
	UpdateCurrentVersion(ctx context.Context, q repository.Querier, accountID, quoteID, versionID uuid.UUID) (*domain.Quote, error)
	CreateVersion(ctx context.Context, q repository.Querier, accountID uuid.UUID, in domain.NewQuoteVersion) (*domain.QuoteVersion, error)
	UpdateVersionTotal(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID, total decimal.Decimal) (*domain.QuoteVersion, error)
	CreateItems(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID, items []domain.NewQuoteItem) ([]domain.QuoteItem, error)
	CreateAlternatives(ctx context.Context, q repository.Querier, accountID uuid.UUID, alternatives []domain.NewQuoteItemAlternative) error
	ListAlternativesByItemIDs(ctx context.Context, q repository.Querier, accountID uuid.UUID, itemIDs []uuid.UUID) (map[uuid.UUID][]domain.QuoteItemAlternative, error)
	AppendStatusChange(ctx context.Context, q repository.Querier, accountID, quoteID uuid.UUID, previousStatus *domain.QuoteStatus, newStatus domain.QuoteStatus, userID *uuid.UUID) (*domain.QuoteStatusChange, error)
	GetByRFQID(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (*domain.Quote, error)
	GetByID(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) (*domain.Quote, error)
	ClaimForEdit(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) (*domain.Quote, error)
	GetCurrentVersion(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) (*domain.QuoteVersion, error)
	ReadCurrentVersion(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) (*domain.QuoteVersion, error)
	GetPreviousVersion(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID, versionNumber int) (*domain.QuoteVersion, error)
	ListItems(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID) ([]domain.QuoteItem, error)
	ListItemsWithProduct(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID) ([]domain.QuoteItem, error)
	GetItem(ctx context.Context, q repository.Querier, accountID, versionID, itemID uuid.UUID) (*domain.QuoteItem, error)
	UpdateItem(ctx context.Context, q repository.Querier, accountID, versionID, itemID uuid.UUID, in domain.QuoteItemUpdate) (*domain.QuoteItem, error)
	DeleteItem(ctx context.Context, q repository.Querier, accountID, versionID, itemID uuid.UUID) error
	CreateSingleItem(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID, in domain.QuoteItemCreate) (*domain.QuoteItem, error)
	ListStatusChanges(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) ([]domain.QuoteStatusChange, error)
}

// quoteSendTracker is the delivery tracking surface the RFQ detail needs.
type quoteSendTracker interface {
	ListByQuote(ctx context.Context, q repository.Querier, accountID, branchID, quoteID uuid.UUID) ([]domain.QuoteSend, error)
}

// quoteDiscountRepository is the discount application persistence surface the RFQ flow needs.
type quoteDiscountRepository interface {
	versionDiscountStore
	Create(ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID, in domain.QuoteDiscountCreate) (*domain.QuoteDiscount, error)
	GetByID(ctx context.Context, q repository.Querier, accountID, versionID, discountID uuid.UUID) (*domain.QuoteDiscount, error)
	UpdateByID(ctx context.Context, q repository.Querier, accountID, versionID, discountID uuid.UUID, in domain.QuoteDiscountUpdate) (*domain.QuoteDiscount, error)
	DeleteByID(ctx context.Context, q repository.Querier, accountID, versionID, discountID uuid.UUID) error
	CreateItemLinks(ctx context.Context, q repository.Querier, accountID, versionID, discountID uuid.UUID, itemIDs []uuid.UUID) error
	ListItemIDs(ctx context.Context, q repository.Querier, accountID, discountID uuid.UUID) ([]uuid.UUID, error)
}

// quoteAIGenerationRepository stores the original proposal independently of its editable version.
type quoteAIGenerationRepository interface {
	Create(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		in domain.NewQuoteAIGeneration, items []domain.NewQuoteAIGenerationItem,
	) (*domain.QuoteAIGeneration, error)
}

// rfqClientActionRepository lists the customer responses a quote's versions received, so the
// seller review can show what the client answered and on which version.
type rfqClientActionRepository interface {
	ListByQuote(ctx context.Context, q repository.Querier, accountID, branchID,
		quoteID uuid.UUID) ([]domain.ClientAction, error)
}

// rfqInboundMessageReader finds the sender identifier retained for an inbound RFQ.
type rfqInboundMessageReader interface {
	FindSenderIDByRFQID(ctx context.Context, q repository.Querier, accountID, branchID,
		rfqID uuid.UUID) (*string, error)
}

// rfqNonOrderStore reserves channel messages and files the ones that turn out not to be orders.
type rfqNonOrderStore interface {
	Reserve(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID,
		in domain.NewInboundChannelMessage) (*domain.InboundChannelMessage, error)
	DetachNonOrder(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID,
		kind domain.InboundMessageKind) (*domain.InboundChannelMessage, error)
}

// rfqUnworkedDeleter removes an RFQ a non-order message opened before it was read.
type rfqUnworkedDeleter interface {
	DeleteUnworked(ctx context.Context, q repository.Querier, accountID, branchID,
		rfqID uuid.UUID) (bool, error)
}

// rfqSplitOrderFinder finds the other order a sender's conversation became.
type rfqSplitOrderFinder interface {
	FindSplitOrder(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID,
		window time.Duration) (*domain.SplitOrder, error)
}

// errRFQAlreadyWorked rolls back filing a non-order whose RFQ something was already built on.
var errRFQAlreadyWorked = errors.New("rfq already worked on")

type rfqPublicContactReader interface {
	FindPublicContactByRFQID(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (*domain.PublicRFQContact, error)
}

type rfqPublicAttachmentLinks interface {
	readForLinks(context.Context, repository.Querier, domain.Tenant, uuid.UUID) ([]domain.RFQAttachment, error)
	signLinks(context.Context, []domain.RFQAttachment) ([]domain.AttachmentLink, error)
}

// rfqChannelReader is the channel validation surface the RFQ flow needs.
type rfqChannelReader interface {
	ListActiveByType(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, channelType domain.ChannelType) ([]domain.Channel, error)
	GetActiveByID(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID) (*domain.Channel, error)
}

// anyStateChannelReader reads a branch's channel whether or not it is active.
type anyStateChannelReader interface {
	GetByID(ctx context.Context, q repository.Querier, accountID, branchID, channelID uuid.UUID) (*domain.Channel, error)
}

// catalogMatcher is the matching surface the change handlers need.
type catalogMatcher interface {
	Match(ctx context.Context, tenant domain.Tenant, descriptions []string) ([]domain.LineMatch, error)
}

// rfqLineMatcher is the matching surface the RFQ flow needs: it searches on the extractor's
// cleaned text and keeps seller corrections keyed on the client's words.
type rfqLineMatcher interface {
	MatchQueries(ctx context.Context, tenant domain.Tenant, queries []domain.MatchQuery) ([]domain.LineMatch, error)
}

// productAlternativeReader supplies the configured replacement products for a batch of matched lines.
type productAlternativeReader interface {
	ListByBaseProductIDs(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		baseProductIDs []uuid.UUID, kind domain.ProductAlternativeType,
	) (map[uuid.UUID][]domain.ProductAlternativeView, error)
}

// interpretationMemoryFinder retrieves account-local examples of how this supplier has read
// previous orders, which the extractor can lean on to disambiguate its own readings.
type interpretationMemoryFinder interface {
	FindInterpretationExamples(ctx context.Context, tenant domain.Tenant,
		raw string) ([]domain.RFQInterpretationExample, error)
}

// memoryAwareRFQExtractor is an extractor that can use interpretation examples when they exist.
type memoryAwareRFQExtractor interface {
	ExtractWithExamples(ctx context.Context, raw string,
		examples []domain.RFQInterpretationExample) (*domain.RFQExtraction, error)
}

// rfqAttachmentStorer keeps the file an order arrived as, against the RFQ it produced.
type rfqAttachmentStorer interface {
	StoreForRFQ(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
		file domain.AttachmentUpload, data []byte, extractedText string) (uuid.UUID, error)
	ReturnToQueue(ctx context.Context, tenant domain.Tenant, attachmentID uuid.UUID) error
}

// sellerReach checks that a named seller can serve the caller's branch before a manual entry
// names them, so an order cannot point at a seller another branch owns.
type sellerReach interface {
	SellerServesBranches(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		branchIDs []uuid.UUID, userID uuid.UUID) (bool, error)
}

type clientMessageReader interface {
	ListClientSince(ctx context.Context, q repository.Querier, accountID, quoteID uuid.UUID,
		since time.Time) ([]domain.QuoteMessage, error)
}

type handlerDecisionReader interface {
	GetLatestByVersionID(ctx context.Context, q repository.Querier, accountID,
		versionID uuid.UUID) (*domain.HandlerDecisionNote, error)
}

type rfqTxRunner interface {
	tenantTxRunner
	InTenantReadTx(context.Context, domain.Tenant, func(repository.Querier) error) error
}

// RFQService owns the text RFQ pipeline up to a seller-reviewable quote draft, and the manual
// entry flow.
type RFQService struct {
	autoQuoter interface {
		TryAutoQuote(context.Context, repository.Querier, domain.Tenant, uuid.UUID) (*domain.PricedQuote, error)
	}
	db                  rfqTxRunner
	rfqs                rfqRepository
	quotes              quoteDraftRepository
	discounts           quoteDiscountRepository
	promotions          promotionReader
	prices              branchPriceReader
	sends               quoteSendTracker
	generations         quoteAIGenerationRepository
	channels            rfqChannelReader
	sellers             sellerReach
	extractor           domain.RFQExtractor
	matcher             rfqLineMatcher
	priceSelector       rfqPriceSelector
	productAlternatives productAlternativeReader
	learnedSynonyms     learnedSynonymLister
	combos              comboSuggestionReader
	memories            interpretationMemoryFinder
	// clientActions trails the customer responses the quote's versions received; the detail
	// only enriches when the surface is wired, so older surfaces stay lean.
	clientActions rfqClientActionRepository
	// inboundMessages decorates WhatsApp RFQs with their sender without turning that sender into
	// a client record.
	inboundMessages   rfqInboundMessageReader
	intake            *rfqIntake
	publicContacts    rfqPublicContactReader
	publicAttachments rfqPublicAttachmentLinks
	// handlerDecisions explains the latest conversation handler run beside a change request.
	handlerDecisions handlerDecisionReader
	// conversation lists the customer's messages after a send and the handler's work on them.
	conversation *conversationReader
	orderChoices *WhatsAppOrderChoices
	// clientMessages lists what the customer wrote beside a change request.
	clientMessages clientMessageReader
	// webappURL is the customer-facing app origin; the detail rebuilds each delivery's public_url
	// from its token only when the surface is wired.
	webappURL      string
	customerPortal customerPortal
	// invoicingEnv is where this server invoices; only an invoice issued there or in production
	// closes a sale.
	invoicingEnv domain.ARCAEnvironment
	// transcriber and attachments are only needed by the file intake, which refuses when
	// either is unbound rather than making the text pipeline depend on them.
	transcriber domain.Transcriber
	attachments rfqAttachmentStorer
	maxFileSize int64
	log         *slog.Logger
	cfg         config.RFQConfig
	now         func() time.Time
}

// WithAutomaticQuoting enables deterministic valuation of complete initial proposals.
func (s *RFQService) WithAutomaticQuoting(quoter interface {
	TryAutoQuote(context.Context, repository.Querier, domain.Tenant, uuid.UUID) (*domain.PricedQuote, error)
}) *RFQService {
	s.autoQuoter = quoter
	return s
}

// WithFileIntake wires what an order that arrived as a file needs: somewhere to keep the file
// and a transcriber for a voice note.
func (s *RFQService) WithFileIntake(attachments rfqAttachmentStorer,
	transcriber domain.Transcriber, maxFileSize int64) *RFQService {
	s.attachments = attachments
	s.transcriber = transcriber
	s.maxFileSize = maxFileSize
	return s
}

// WithCorrectionMemory enables account-local interpretation examples.
func (s *RFQService) WithCorrectionMemory(memories interpretationMemoryFinder) *RFQService {
	s.memories = memories
	return s
}

// WithDiscounts wires quote discount persistence, which the manual entry detail and the
// version total depend on.
func (s *RFQService) WithDiscounts(discounts quoteDiscountRepository) *RFQService {
	s.discounts = discounts
	return s
}

// WithPrices lets a line on a priced quote take the branch price of the product chosen for it.
func (s *RFQService) WithPrices(prices branchPriceReader) *RFQService {
	s.prices = prices
	return s
}

// WithPriceSelection enables deterministic resolution of explicit price preferences.
func (s *RFQService) WithPriceSelection(selector rfqPriceSelector) *RFQService {
	s.priceSelector = selector
	return s
}

// WithProductAlternatives adds configured ECONOMY and PREMIUM offers to eligible draft lines.
func (s *RFQService) WithProductAlternatives(alternatives productAlternativeReader) *RFQService {
	s.productAlternatives = alternatives
	return s
}

// WithLearnedSynonyms wires the approved learned synonyms the workspace credits a line to.
func (s *RFQService) WithLearnedSynonyms(synonyms learnedSynonymLister) *RFQService {
	s.learnedSynonyms = synonyms
	return s
}

// WithPromotions wires the promotion rules the discount sweep earns AUTOMATIC applications from.
func (s *RFQService) WithPromotions(promotions promotionReader) *RFQService {
	s.promotions = promotions
	return s
}

// WithClientActions wires customer response reads, which the seller detail lists when present.
func (s *RFQService) WithClientActions(clientActions rfqClientActionRepository) *RFQService {
	s.clientActions = clientActions
	return s
}

// WithInboundMessages wires the retained inbound sender into the RFQ detail projection.
func (s *RFQService) WithInboundMessages(messages rfqInboundMessageReader) *RFQService {
	s.inboundMessages = messages
	return s
}

// WithPublicContacts adds customer declarations to the authorized seller's RFQ detail.
func (s *RFQService) WithPublicContacts(contacts rfqPublicContactReader, attachments rfqPublicAttachmentLinks) *RFQService {
	s.publicContacts = contacts
	s.publicAttachments = attachments
	return s
}

// WithHandlerDecisions wires the latest handler decision into the change-request comparison.
func (s *RFQService) WithHandlerDecisions(decisions handlerDecisionReader) *RFQService {
	s.handlerDecisions = decisions
	return s
}

// WithConversation configures where the detail reads a quote's conversation from.
func (s *RFQService) WithConversation(batches conversationBatchLister,
	messages conversationMessageLister, reviews conversationReviewLister,
) *RFQService {
	s.conversation = &conversationReader{batches: batches, messages: messages, reviews: reviews}
	return s
}

// WithClientMessages configures where the detail reads the customer's messages from.
func (s *RFQService) WithClientMessages(messages clientMessageReader) *RFQService {
	s.clientMessages = messages
	return s
}

// WithWebAppURL configures the customer-facing origin the detail decorates each delivery's
// public_url with; without it the tracking rows carry their token but no resolvable link.
func (s *RFQService) WithWebAppURL(webappURL string) *RFQService {
	s.webappURL = strings.TrimRight(webappURL, "/")
	return s
}

// WithInvoicingEnvironment sets the ARCA environment whose invoices close a sale.
func (s *RFQService) WithInvoicingEnvironment(env domain.ARCAEnvironment) *RFQService {
	s.invoicingEnv = env
	return s
}

// NewRFQService builds an RFQService.
func NewRFQService(
	db rfqTxRunner, rfqs rfqRepository, quotes quoteDraftRepository,
	sends quoteSendTracker, generations quoteAIGenerationRepository,
	channels rfqChannelReader, sellers sellerReach,
	extractor domain.RFQExtractor, matcher rfqLineMatcher,
	log *slog.Logger, cfg config.RFQConfig,
) *RFQService {
	if log == nil {
		log = slog.Default()
	}
	return &RFQService{
		db: db, rfqs: rfqs, quotes: quotes, sends: sends, generations: generations, channels: channels,
		sellers: sellers, extractor: extractor, matcher: matcher, log: log, cfg: cfg,
		now: time.Now,
	}
}

// ---------- Manual entry ----------

// List returns the RFQ list for the caller's tenant scope. includeArchived keeps archived quotes
// in the result so the dashboard can offer them as a filter.
func (s *RFQService) List(
	ctx context.Context, tenant domain.Tenant, includeArchived bool,
) ([]domain.RfqListItem, error) {
	var items []domain.RfqListItem
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		items, err = s.rfqs.ListByTenant(ctx, q, tenant, includeArchived, s.invoicingEnv, s.cfg.QueueStaleAfter)
		return err
	}); err != nil {
		return nil, err
	}
	return items, nil
}

// GetDetail returns the full detail of one RFQ including its quote, items, and alternatives.
func (s *RFQService) GetDetail(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID) (*domain.RfqDetail, error) {
	var detail *domain.RfqDetail
	var publicFiles []domain.RFQAttachment
	if err := s.db.InTenantReadTx(ctx, tenant, func(q repository.Querier) error {
		rfq, rfqErr := s.rfqs.GetByRFQID(ctx, q, tenant, rfqID, s.invoicingEnv, s.cfg.QueueStaleAfter)
		if rfqErr != nil {
			return rfqErr
		}

		quote, quoteErr := s.quotes.GetByRFQID(ctx, q, tenant.AccountID, rfqID)
		if quoteErr != nil && !errors.Is(quoteErr, domain.ErrNotFound) {
			return quoteErr
		}

		source, err := s.rfqs.GetByID(ctx, q, tenant.AccountID, rfq.BranchID, rfqID)
		if err != nil {
			return err
		}
		detail = &domain.RfqDetail{Rfq: *rfq, OriginalText: source.RawText}
		if detail.NameSuggestion, err = s.nameSuggestion(ctx, q, tenant, rfq.BranchID, rfqID); err != nil {
			return err
		}
		// A file order's text only names the file, which the seller already sees in the list.
		if source.RawText != nil && strings.HasPrefix(*source.RawText, fileOrderPlaceholderPrefix) {
			detail.OriginalText = nil
		}
		if s.publicContacts != nil && rfq.Channel == strings.ToLower(string(domain.ChannelTypeWebApp)) {
			contact, err := s.publicContacts.FindPublicContactByRFQID(ctx, q, tenant.AccountID, rfq.BranchID, rfqID)
			if err != nil {
				return err
			}
			detail.PublicContact = contact
			if contact != nil && s.publicAttachments != nil {
				scope := tenant
				scope.BranchID = rfq.BranchID
				publicFiles, err = s.publicAttachments.readForLinks(ctx, q, scope, rfqID)
				if err != nil {
					return err
				}
			}
		}
		if s.inboundMessages != nil && rfq.Channel == strings.ToLower(string(domain.ChannelTypeWhatsApp)) {
			senderID, senderErr := s.inboundMessages.FindSenderIDByRFQID(ctx, q, tenant.AccountID,
				rfq.BranchID, rfqID)
			if senderErr != nil {
				return senderErr
			}
			detail.InboundWhatsAppPhone = inboundWhatsAppPhone(senderID)
		}
		if s.inboundMessages != nil && rfq.Channel == strings.ToLower(string(domain.ChannelTypeEmail)) {
			senderID, senderErr := s.inboundMessages.FindSenderIDByRFQID(ctx, q, tenant.AccountID,
				rfq.BranchID, rfqID)
			if senderErr != nil {
				return senderErr
			}
			detail.InboundEmail = inboundEmailAddress(senderID)
		}
		if finder, ok := s.inboundMessages.(rfqSplitOrderFinder); ok && s.cfg.SplitOrderWindow > 0 {
			split, splitErr := finder.FindSplitOrder(ctx, q, tenant.AccountID, rfq.BranchID, rfqID,
				s.cfg.SplitOrderWindow)
			if splitErr != nil {
				return splitErr
			}
			detail.SplitFrom = split
		}
		if s.intake != nil {
			window, windowErr := s.intake.windows.Get(ctx, q, tenant.AccountID, rfqID)
			if windowErr != nil {
				return windowErr
			}
			if window != nil && (len(window.AppendedItemIDs) > 0 || len(window.AppendedQuantityChanges) > 0) {
				detail.IntakeAppendedAt = window.AppendedAt
			}
		}

		rfqChanges, rfqChangesErr := s.rfqs.ListStatusChanges(ctx, q, tenant.AccountID,
			rfq.BranchID, rfqID)
		if rfqChangesErr != nil {
			return rfqChangesErr
		}
		detail.RFQStatusChanges = rfqChanges

		if quote == nil {
			return nil
		}

		detail.Quote = quote
		if s.orderChoices != nil && quote.ArchivedAt == nil {
			choiceTenant := tenant
			choiceTenant.BranchID = quote.BranchID
			choice, choiceErr := s.orderChoices.store.PendingPromptForQuote(ctx, q, choiceTenant, quote.ID, s.orderChoices.now())
			if choiceErr != nil {
				return choiceErr
			}
			detail.OrderChoice = choice
		}

		quoteChanges, quoteChangesErr := s.quotes.ListStatusChanges(ctx, q, tenant.AccountID,
			quote.BranchID, quote.ID)
		if quoteChangesErr != nil {
			return quoteChangesErr
		}
		detail.QuoteStatusChanges = quoteChanges

		if s.sends != nil {
			deliveries, deliveryErr := s.sends.ListByQuote(ctx, q, tenant.AccountID,
				quote.BranchID, quote.ID)
			if deliveryErr != nil {
				return deliveryErr
			}
			if s.customerPortal.hostnames != nil {
				base, err := s.customerPortal.base(ctx, q, tenant.AccountID)
				if err != nil {
					return err
				}
				for i := range deliveries {
					if base != "" {
						deliveries[i].PublicURL = customerQuoteURL(base, deliveries[i].PublicToken)
					}
				}
			} else {
				s.decorateDeliveryURLs(deliveries)
			}
			detail.Deliveries = deliveries
		}

		if s.clientActions != nil {
			actions, actionsErr := s.clientActions.ListByQuote(ctx, q, tenant.AccountID,
				quote.BranchID, quote.ID)
			if actionsErr != nil {
				return actionsErr
			}
			detail.ClientActions = actions
		}

		if quote.CurrentVersionID != nil {
			version, versionErr := s.quotes.ReadCurrentVersion(ctx, q, tenant.AccountID,
				quote.BranchID, quote.ID)
			if versionErr != nil && !errors.Is(versionErr, domain.ErrNotFound) {
				return versionErr
			}
			if version != nil {
				detail.Version = version

				items, itemsErr := s.quotes.ListItemsWithProduct(ctx, q, tenant.AccountID, version.ID)
				if itemsErr != nil {
					return itemsErr
				}
				detail.Items = items

				itemIDs := make([]uuid.UUID, 0, len(items))
				for _, item := range items {
					itemIDs = append(itemIDs, item.ID)
				}
				alternatives, altErr := s.quotes.ListAlternativesByItemIDs(ctx, q,
					tenant.AccountID, itemIDs)
				if altErr != nil {
					return altErr
				}
				detail.Alternatives = alternatives
				bought, boughtErr := s.boughtProducts(ctx, q, tenant, quote, items, alternatives)
				if boughtErr != nil {
					return boughtErr
				}
				detail.BoughtProductIDs = bought
				learned, learnedErr := s.learnedItems(ctx, q, tenant.AccountID, items)
				if learnedErr != nil {
					return learnedErr
				}
				detail.LearnedItems = learned

				detail.Discounts = []domain.QuoteDiscount{}
				if s.discounts != nil {
					discounts, discountErr := s.discounts.ListByVersionID(ctx, q,
						tenant.AccountID, version.ID)
					if discountErr != nil {
						return discountErr
					}
					detail.Discounts = discounts
					if linkErr := s.attachDiscountItemIDs(ctx, q, tenant.AccountID,
						version.ID, detail.Discounts); linkErr != nil {
						return linkErr
					}
					if quote.CurrentStatus == domain.QuoteStatusChangeRequested && !version.IsImmutable {
						if buildErr := s.buildChangeRequestDiff(ctx, q, tenant,
							quote, version, items, discounts, detail); buildErr != nil {
							return buildErr
						}
					}
				}
			}
		}

		if s.conversation != nil {
			conversation, conversationErr := s.conversation.load(ctx, q, tenant.AccountID, *quote,
				detail.Version)
			if conversationErr != nil {
				return conversationErr
			}
			detail.Conversation = conversation
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if detail.PublicContact != nil && s.publicAttachments != nil {
		files, err := s.publicAttachments.signLinks(ctx, publicFiles)
		if err != nil {
			return nil, err
		}
		detail.PublicAttachments = files
	}
	return detail, nil
}

func inboundEmailAddress(senderID *string) *string {
	if senderID == nil {
		return nil
	}
	address := strings.TrimSpace(*senderID)
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address {
		return nil
	}
	return &address
}

// inboundWhatsAppPhone adapts Meta's digits-only wa_id to the E.164 form delivery accepts.
func inboundWhatsAppPhone(senderID *string) *string {
	if senderID == nil {
		return nil
	}
	digits := strings.TrimPrefix(strings.TrimSpace(*senderID), "+")
	phone := "+" + digits
	if !e164PhonePattern.MatchString(phone) {
		return nil
	}
	return &phone
}

// decorateDeliveryURLs rebuilds each delivery's public_url from the token the repository stored,
// mirroring the URL the sender embedded in the client message so the seller can reopen it.
func (s *RFQService) decorateDeliveryURLs(sends []domain.QuoteSend) {
	if s.webappURL == "" {
		return
	}
	for i := range sends {
		sends[i].PublicURL = s.webappURL + "/quotes/" + url.PathEscape(sends[i].PublicToken)
	}
}

// AssignSeller claims an unclaimed order for the seller. Self-assignment is seller-only: an
// admin already reaches the whole account, so they have no unclaimed pool to draw from. The
// claim is atomic at the repository, and the loser of a race answers ErrConflict.
func (s *RFQService) AssignSeller(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
) (*domain.Quote, error) {
	if tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	var quote *domain.Quote
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		quote, err = s.rfqs.AssignSeller(ctx, q, tenant, rfqID)
		return err
	}); err != nil {
		return nil, err
	}
	return quote, nil
}

// SetSeller writes an order's owner for an admin: the caller themself, a seller who can serve
// the order's own branch, or — with a nil id — no one. The order's branch anchors the seller
// check rather than the admin's active branch, so an admin shown every branch cannot hand an
// order to a seller who would never list it. Self always passes, because the caller is already
// inside the account. Unlike AssignSeller there is no unclaimed-pool to draw from: the write
// replaces whoever owns the order.
func (s *RFQService) SetSeller(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, sellerID *uuid.UUID,
) (*domain.Quote, error) {
	if !tenant.IsAdmin() {
		return nil, domain.ErrForbidden
	}
	var quote *domain.Quote
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		item, err := s.rfqs.GetByRFQID(ctx, q, tenant, rfqID, s.invoicingEnv, s.cfg.QueueStaleAfter)
		if err != nil {
			return err
		}
		if sellerID != nil && *sellerID != tenant.UserID {
			serves, checkErr := s.sellers.SellerServesBranches(ctx, q, tenant.AccountID,
				[]uuid.UUID{item.BranchID}, *sellerID)
			if checkErr != nil {
				return checkErr
			}
			if !serves {
				return fmt.Errorf("%w: seller_id names a seller who cannot serve the order's branch",
					domain.ErrInvalidInput)
			}
		}
		quote, err = s.rfqs.SetSeller(ctx, q, tenant, rfqID, sellerID)
		return err
	}); err != nil {
		return nil, err
	}
	return quote, nil
}

// attachDiscountItemIDs loads every discount's covered lines in one batch and folds them back
// into the detail so the seller sees what an ITEM/ITEM_SET discount applies to.
func (s *RFQService) attachDiscountItemIDs(
	ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID,
	discounts []domain.QuoteDiscount,
) error {
	if len(discounts) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(discounts))
	for _, discount := range discounts {
		ids = append(ids, discount.ID)
	}
	links, err := s.discounts.ListItemIDsByDiscountIDs(ctx, q, accountID, versionID, ids)
	if err != nil {
		return err
	}
	for i := range discounts {
		discounts[i].ItemIDs = links[discounts[i].ID]
	}
	return nil
}

// buildChangeRequestDiff fills the change-request comparison for a CHANGE_REQUESTED
// quote whose current version is a mutable draft: the frozen predecessor the client
// saw versus the lines and discounts the seller is rebuilding. The client's reason
// rides on the draft version comment, so it stays visible while the rework is open.
func (s *RFQService) buildChangeRequestDiff(
	ctx context.Context, q repository.Querier, tenant domain.Tenant,
	quote *domain.Quote, version *domain.QuoteVersion, items []domain.QuoteItem,
	discounts []domain.QuoteDiscount, detail *domain.RfqDetail,
) error {
	previous, prevErr := s.quotes.GetPreviousVersion(ctx, q, tenant.AccountID,
		quote.BranchID, quote.ID, version.VersionNumber)
	if prevErr != nil {
		if errors.Is(prevErr, domain.ErrNotFound) {
			return nil
		}
		return prevErr
	}
	frozenItems, itemsErr := s.quotes.ListItemsWithProduct(ctx, q, tenant.AccountID, previous.ID)
	if itemsErr != nil {
		return itemsErr
	}
	frozenDiscounts, discountsErr := s.discounts.ListByVersionID(ctx, q,
		tenant.AccountID, previous.ID)
	if discountsErr != nil {
		return discountsErr
	}
	if linkErr := s.attachDiscountItemIDs(ctx, q, tenant.AccountID, previous.ID,
		frozenDiscounts); linkErr != nil {
		return linkErr
	}
	diff := domain.BuildChangeRequestDiff(version.Comment, domain.ChangeRequestSnapshot{
		Items: frozenItems, Discounts: frozenDiscounts, Total: previous.Total,
	}, domain.ChangeRequestSnapshot{
		Items: items, Discounts: discounts, Total: version.Total,
	})
	if s.handlerDecisions != nil {
		note, noteErr := s.handlerDecisions.GetLatestByVersionID(ctx, q, tenant.AccountID, version.ID)
		if noteErr != nil && !errors.Is(noteErr, domain.ErrNotFound) {
			return noteErr
		}
		diff.Handler = note
	}
	if s.clientMessages != nil && previous.FrozenAt != nil {
		messages, messagesErr := s.clientMessages.ListClientSince(ctx, q, tenant.AccountID,
			quote.ID, *previous.FrozenAt)
		if messagesErr != nil {
			return messagesErr
		}
		diff.ClientMessages = messages
	}
	detail.ChangesRequested = &diff
	return nil
}

// UpdateItem patches a quote item. The version must be mutable and the item must belong to it.
func (s *RFQService) UpdateItem(
	ctx context.Context, tenant domain.Tenant, quoteID, itemID uuid.UUID, in domain.QuoteItemUpdate,
	projection ...*domain.QuoteEditSnapshot,
) (*domain.QuoteItem, error) {
	if err := requireBranch(tenant, "updating a quote item"); err != nil {
		return nil, err
	}
	if in.Quantity != nil {
		if in.Quantity.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("%w: quantity must be greater than zero", domain.ErrInvalidInput)
		}
		if err := validateAmount(*in.Quantity, "quantity"); err != nil {
			return nil, err
		}
	}
	if in.UnitPriceSnapshot != nil {
		if in.UnitPriceSnapshot.LessThan(decimal.Zero) {
			return nil, fmt.Errorf("%w: unit_price_snapshot must be greater than or equal to zero",
				domain.ErrInvalidInput)
		}
		if err := validateAmount(*in.UnitPriceSnapshot, "unit_price_snapshot"); err != nil {
			return nil, err
		}
	}

	var item *domain.QuoteItem
	if err := s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, quoteErr := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if quoteErr != nil {
			return quoteErr
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		if quote.CurrentVersionID == nil {
			return domain.ErrNotFound
		}
		version, versionErr := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID,
			tenant.BranchID, quote.ID)
		if versionErr != nil {
			return versionErr
		}
		var updateErr error
		if version.IsImmutable {
			return domain.ErrImmutable
		}
		if in.ConfirmMatch && in.ProductID == nil {
			current, getErr := s.quotes.GetItem(ctx, q, tenant.AccountID, version.ID, itemID)
			if getErr != nil {
				return getErr
			}
			if current.ProductID == nil {
				return fmt.Errorf("%w: a line with no product cannot be confirmed", domain.ErrInvalidInput)
			}
		}
		// A priced quote prices the product chosen for a line at the branch, as accepting did.
		if quote.CurrentStatus == domain.QuoteStatusQuoted && in.ProductID != nil &&
			in.UnitPriceSnapshot == nil && s.prices != nil {
			prices, priceErr := s.prices.GetCurrentByProductIDs(ctx, q, tenant.AccountID,
				quote.BranchID, []uuid.UUID{*in.ProductID})
			if priceErr != nil {
				return priceErr
			}
			if price, ok := prices[*in.ProductID]; ok {
				in.UnitPriceSnapshot = &price.Price
				if price.MinPrice.Valid {
					in.MinPriceSnapshot = &price.MinPrice.Decimal
				}
			}
		}
		item, updateErr = s.quotes.UpdateItem(ctx, q, tenant.AccountID, version.ID, itemID, in)
		if updateErr != nil {
			return updateErr
		}

		// A product change invalidates its previous price until materials are accepted again.
		if in.ProductID != nil || in.UnitPriceSnapshot != nil || in.Quantity != nil ||
			in.ConfirmMatch {
			if recalcErr := s.recalculateVersionTotal(ctx, q, tenant, version.ID); recalcErr != nil {
				return recalcErr
			}
			// Reload item with updated snapshots.
			item, updateErr = s.quotes.GetItem(ctx, q, tenant.AccountID, version.ID, itemID)
			if updateErr != nil {
				return updateErr
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return item, nil
}

// DeleteItem removes a quote item. The version must be mutable and the item must belong
// to it.
func (s *RFQService) DeleteItem(
	ctx context.Context, tenant domain.Tenant, quoteID, itemID uuid.UUID,
	projection ...*domain.QuoteEditSnapshot,
) error {
	if err := requireBranch(tenant, "deleting a quote item"); err != nil {
		return err
	}
	return s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, quoteErr := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if quoteErr != nil {
			return quoteErr
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		if quote.CurrentVersionID == nil {
			return domain.ErrNotFound
		}
		version, versionErr := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID,
			tenant.BranchID, quote.ID)
		if versionErr != nil {
			return versionErr
		}
		if version.IsImmutable {
			return domain.ErrImmutable
		}
		if deleteErr := s.quotes.DeleteItem(ctx, q, tenant.AccountID, version.ID, itemID); deleteErr != nil {
			return deleteErr
		}
		// Recalculate version total after deletion.
		return s.recalculateVersionTotal(ctx, q, tenant, version.ID)
	})
}

// AddItem appends one material line to a quote version.
func (s *RFQService) AddItem(
	ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, in domain.QuoteItemCreate,
	projection ...*domain.QuoteEditSnapshot,
) (*domain.QuoteItem, error) {
	if err := requireBranch(tenant, "adding a quote item"); err != nil {
		return nil, err
	}
	in.RequestedDescription = strings.TrimSpace(in.RequestedDescription)
	if in.RequestedDescription == "" {
		return nil, fmt.Errorf("%w: requested_description is required", domain.ErrInvalidInput)
	}
	if in.Quantity.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: quantity must be greater than zero", domain.ErrInvalidInput)
	}
	if err := validateAmount(in.Quantity, "quantity"); err != nil {
		return nil, err
	}

	var item *domain.QuoteItem
	if err := s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, quoteErr := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if quoteErr != nil {
			return quoteErr
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		if quote.CurrentVersionID == nil {
			return domain.ErrNotFound
		}
		version, versionErr := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID,
			tenant.BranchID, quote.ID)
		if versionErr != nil {
			return versionErr
		}
		var createErr error
		if version.IsImmutable {
			return domain.ErrImmutable
		}
		item, createErr = s.quotes.CreateSingleItem(ctx, q, tenant.AccountID, version.ID, in)
		if createErr != nil {
			return createErr
		}
		if quote.CurrentStatus == domain.QuoteStatusQuoted && in.ProductID != nil && s.prices != nil {
			prices, err := s.prices.GetCurrentByProductIDs(ctx, q, tenant.AccountID, quote.BranchID, []uuid.UUID{*in.ProductID})
			if err != nil {
				return err
			}
			if price, ok := prices[*in.ProductID]; ok {
				update := domain.QuoteItemUpdate{ProductID: in.ProductID, UnitPriceSnapshot: &price.Price}
				if price.MinPrice.Valid {
					update.MinPriceSnapshot = &price.MinPrice.Decimal
				}
				item, createErr = s.quotes.UpdateItem(ctx, q, tenant.AccountID, version.ID, item.ID, update)
				if createErr != nil {
					return createErr
				}
			}
		}
		return s.recalculateVersionTotal(ctx, q, tenant, version.ID)
	}); err != nil {
		return nil, err
	}
	return item, nil
}

// AddDiscount applies a seller-typed discount to the current version. A FIXED_AMOUNT value
// must not exceed the subtotal it is scoped to; a PERCENTAGE one is a rate the recalculator
// turns into money, so it moves in step with the items underneath it. The total never goes
// negative: it bottoms out at zero in the recalculator.
func (s *RFQService) AddDiscount(
	ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, in domain.QuoteDiscountCreate,
	projection ...*domain.QuoteEditSnapshot,
) (*domain.QuoteDiscount, error) {
	if err := requireBranch(tenant, "adding a discount"); err != nil {
		return nil, err
	}
	if s.discounts == nil {
		return nil, fmt.Errorf("%w: discount persistence is not wired", domain.ErrInvalidInput)
	}
	normalized, err := normalizeDiscountRule(in)
	if err != nil {
		return nil, err
	}

	var discount *domain.QuoteDiscount
	if err := s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, quoteErr := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if quoteErr != nil {
			return quoteErr
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		if quote.CurrentVersionID == nil {
			return domain.ErrNotFound
		}
		version, versionErr := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID,
			tenant.BranchID, quote.ID)
		if versionErr != nil {
			return versionErr
		}
		items, itemsErr := s.quotes.ListItems(ctx, q, tenant.AccountID, version.ID)
		if itemsErr != nil {
			return itemsErr
		}
		amount, baseErr := s.amountForRule(items, normalized)
		if baseErr != nil {
			return baseErr
		}
		normalized.Amount = amount
		var createErr error
		discount, createErr = s.discounts.Create(ctx, q, tenant.AccountID, version.ID, normalized)
		if createErr != nil {
			return createErr
		}
		if normalized.Scope != domain.DiscountScopeTotal {
			if linkErr := s.discounts.CreateItemLinks(ctx, q, tenant.AccountID, version.ID,
				discount.ID, normalized.ItemIDs); linkErr != nil {
				return linkErr
			}
		}
		if recalcErr := s.recalculateVersionTotal(ctx, q, tenant, version.ID); recalcErr != nil {
			return recalcErr
		}
		fresh, freshErr := s.discounts.GetByID(ctx, q, tenant.AccountID, version.ID, discount.ID)
		if freshErr != nil {
			return freshErr
		}
		discount = fresh
		return nil
	}); err != nil {
		return nil, err
	}
	return discount, nil
}

// UpdateDiscount patches a seller-typed discount: its rule (value, action type, scope, the
// lines it covers) or the suppression flag. Editing the rule revalidates the covered base
// and recomputes the money amount, so the total stays consistent after the write.
func (s *RFQService) UpdateDiscount(
	ctx context.Context, tenant domain.Tenant, quoteID, discountID uuid.UUID,
	in domain.QuoteDiscountUpdate,
	projection ...*domain.QuoteEditSnapshot,
) (*domain.QuoteDiscount, error) {
	if err := requireBranch(tenant, "updating a discount"); err != nil {
		return nil, err
	}
	if s.discounts == nil {
		return nil, fmt.Errorf("%w: discount persistence is not wired", domain.ErrInvalidInput)
	}
	if err := validateDiscountUpdate(&in); err != nil {
		return nil, err
	}

	var discount *domain.QuoteDiscount
	if err := s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, quoteErr := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if quoteErr != nil {
			return quoteErr
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		if quote.CurrentVersionID == nil {
			return domain.ErrNotFound
		}
		version, versionErr := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID,
			tenant.BranchID, quote.ID)
		if versionErr != nil {
			return versionErr
		}
		existing, existingErr := s.discounts.GetByID(ctx, q, tenant.AccountID, version.ID,
			discountID)
		if existingErr != nil {
			return existingErr
		}
		// An engine-applied discount is only ever suppressed or restored; its rule is the promotion's.
		ruleEdited := in.Value != nil || in.ActionType != nil || in.Scope != nil || len(in.ItemIDs) > 0
		if existing.Origin != domain.DiscountOriginManualSeller &&
			(ruleEdited || in.Description != nil || in.SuppressedBySeller == nil) {
			return fmt.Errorf("%w: only a seller-typed discount can be edited",
				domain.ErrInvalidInput)
		}

		if ruleEdited {
			rule, ruleErr := s.rebuiltRule(ctx, q, tenant.AccountID, version.ID, existing, in)
			if ruleErr != nil {
				return ruleErr
			}
			suppression := existing.SuppressedBySeller
			update := domain.QuoteDiscountUpdate{
				ActionType:         &rule.actionType,
				Value:              &rule.value,
				Scope:              &rule.scope,
				ConditionType:      conditionTypeFor(rule.scope),
				SuppressedBySeller: &suppression,
			}
			if in.Description != nil {
				update.Description = in.Description
			}
			if _, updateErr := s.discounts.UpdateByID(ctx, q, tenant.AccountID, version.ID,
				discountID, update); updateErr != nil {
				return updateErr
			}
			if rule.items != nil {
				if linkErr := s.discounts.ReplaceItemLinks(ctx, q, tenant.AccountID, version.ID,
					discountID, rule.items); linkErr != nil {
					return linkErr
				}
			}
			if amountErr := s.discounts.UpdateAmount(ctx, q, tenant.AccountID, version.ID,
				discountID, rule.amount); amountErr != nil {
				return amountErr
			}
		} else if in.Description != nil {
			if _, updateErr := s.discounts.UpdateByID(ctx, q, tenant.AccountID, version.ID,
				discountID, domain.QuoteDiscountUpdate{Description: in.Description}); updateErr != nil {
				return updateErr
			}
		} else if in.SuppressedBySeller != nil {
			if _, updateErr := s.discounts.UpdateByID(ctx, q, tenant.AccountID, version.ID,
				discountID, domain.QuoteDiscountUpdate{SuppressedBySeller: in.SuppressedBySeller}); updateErr != nil {
				return updateErr
			}
		}

		if recalcErr := s.recalculateVersionTotal(ctx, q, tenant, version.ID); recalcErr != nil {
			return recalcErr
		}
		fresh, freshErr := s.discounts.GetByID(ctx, q, tenant.AccountID, version.ID, discountID)
		// A restored application the sweep no longer earns is gone: the restore is refused instead.
		if errors.Is(freshErr, domain.ErrNotFound) &&
			existing.Origin.EngineOwned() {
			return domain.WithCode(domain.CodeDiscountNotApplicable, domain.ErrConflict)
		}
		if freshErr != nil {
			return freshErr
		}
		discount = fresh
		return nil
	}); err != nil {
		return nil, err
	}
	return discount, nil
}

// DeleteDiscount removes a seller-typed discount. An AUTOMATIC one is never deleted: it is
// suppressed instead, because suppressing stays reversible and deleting does not.
func (s *RFQService) DeleteDiscount(
	ctx context.Context, tenant domain.Tenant, quoteID, discountID uuid.UUID,
	projection ...*domain.QuoteEditSnapshot,
) error {
	if err := requireBranch(tenant, "deleting a discount"); err != nil {
		return err
	}
	if s.discounts == nil {
		return fmt.Errorf("%w: discount persistence is not wired", domain.ErrInvalidInput)
	}
	return s.editQuote(ctx, tenant, quoteID, projection, func(q repository.Querier) error {
		quote, quoteErr := s.quotes.ClaimForEdit(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if quoteErr != nil {
			return quoteErr
		}
		if err := requireEditableLines(*quote); err != nil {
			return err
		}
		if quote.CurrentVersionID == nil {
			return domain.ErrNotFound
		}
		version, versionErr := s.quotes.GetCurrentVersion(ctx, q, tenant.AccountID,
			tenant.BranchID, quote.ID)
		if versionErr != nil {
			return versionErr
		}
		existing, existingErr := s.discounts.GetByID(ctx, q, tenant.AccountID, version.ID,
			discountID)
		if existingErr != nil {
			return existingErr
		}
		if existing.Origin != domain.DiscountOriginManualSeller {
			return fmt.Errorf("%w: only a seller-typed discount can be deleted",
				domain.ErrInvalidInput)
		}
		if deleteErr := s.discounts.DeleteByID(ctx, q, tenant.AccountID, version.ID, discountID); deleteErr != nil {
			return deleteErr
		}
		return s.recalculateVersionTotal(ctx, q, tenant, version.ID)
	})
}

// CreateManual records a counter, phone or otherwise unintegrated order.
func (s *RFQService) CreateManual(
	ctx context.Context, tenant domain.Tenant, in domain.NewRfq,
) (*domain.RfqCreation, error) {
	if err := requireBranch(tenant, "a manual RFQ"); err != nil {
		return nil, err
	}
	in, err := normalizeManualEntry(in)
	if err != nil {
		return nil, err
	}
	// A seller's order is theirs: they claim for themselves everywhere else, never for another.
	if !tenant.IsAdmin() {
		if in.SellerID != nil && *in.SellerID != tenant.UserID {
			return nil, fmt.Errorf("%w: a seller can only assign an order to themselves",
				domain.ErrForbidden)
		}
		self := tenant.UserID
		in.SellerID = &self
	}

	var creation *domain.RfqCreation
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if in.SellerID != nil {
			serves, checkErr := s.sellers.SellerServesBranches(ctx, q, tenant.AccountID,
				tenant.BranchFilter(), *in.SellerID)
			if checkErr != nil {
				return checkErr
			}
			if !serves {
				return fmt.Errorf("%w: seller_id names a seller who cannot serve the active branch",
					domain.ErrInvalidInput)
			}
		}
		channelID, getErr := s.rfqs.GetManualEntryChannelID(ctx, q, tenant.AccountID, tenant.BranchID)
		if getErr != nil {
			return getErr
		}
		if assertErr := s.assertProductsInAccount(ctx, q, tenant.AccountID, in.Items); assertErr != nil {
			return assertErr
		}
		now := time.Now()
		if s.now != nil {
			now = s.now()
		}
		var createErr error
		if in.RawText == nil && len(in.Items) > 0 {
			lines := make([]string, 0, len(in.Items))
			for _, item := range in.Items {
				unit := ""
				if item.Unit != nil {
					unit = " " + *item.Unit
				}
				lines = append(lines, item.Quantity.String()+unit+" — "+item.RequestedDescription)
			}
			raw := strings.Join(lines, "\n")
			in.RawText = &raw
		}
		creation, createErr = s.rfqs.CreateManualEntry(ctx, q, tenant, channelID, in, now)
		if createErr != nil || s.productAlternatives == nil {
			return createErr
		}
		items, itemsErr := s.quotes.ListItems(ctx, q, tenant.AccountID, creation.Version.ID)
		if itemsErr != nil {
			return itemsErr
		}
		alternatives, alternativesErr := s.withConfiguredAlternatives(ctx, q, tenant.AccountID,
			items, nil)
		if alternativesErr != nil {
			return alternativesErr
		}
		_, persistErr := s.persistAlternatives(ctx, q, tenant.AccountID, items, alternatives)
		return persistErr
	}); err != nil {
		return nil, err
	}
	return creation, nil
}

func normalizeManualEntry(in domain.NewRfq) (domain.NewRfq, error) {
	if in.RawText != nil {
		trimmed := strings.TrimSpace(*in.RawText)
		in.RawText = &trimmed
	}
	if in.WorkType != nil {
		trimmed := strings.TrimSpace(*in.WorkType)
		in.WorkType = &trimmed
	}
	if in.ClientLabel != nil {
		trimmed := strings.TrimSpace(*in.ClientLabel)
		in.ClientLabel = &trimmed
	}
	if len(in.Items) == 0 && (in.RawText == nil || *in.RawText == "") {
		return domain.NewRfq{}, fmt.Errorf("%w: a manual entry needs raw_text or at least one item",
			domain.ErrInvalidInput)
	}
	for i := range in.Items {
		if err := normalizeManualItem(&in.Items[i], i+1); err != nil {
			return domain.NewRfq{}, err
		}
	}
	return in, nil
}

func normalizeManualItem(it *domain.NewRfqItem, index int) error {
	it.RequestedDescription = strings.TrimSpace(it.RequestedDescription)
	if it.RequestedDescription == "" {
		return fmt.Errorf("%w: item %d needs a requested_description", domain.ErrInvalidInput, index)
	}
	if it.Unit != nil {
		trimmed := strings.TrimSpace(*it.Unit)
		if trimmed == "" {
			it.Unit = nil
		} else {
			it.Unit = &trimmed
		}
	}
	if it.Quantity.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("%w: item %d quantity must be greater than zero", domain.ErrInvalidInput, index)
	}
	return validateAmount(it.Quantity, fmt.Sprintf("item %d quantity", index))
}

func (s *RFQService) assertProductsInAccount(
	ctx context.Context, q repository.Querier, accountID uuid.UUID, items []domain.NewRfqItem,
) error {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		if it.ProductID != nil {
			ids = append(ids, *it.ProductID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	owned, err := s.rfqs.CountProductsInAccount(ctx, q, accountID, ids)
	if err != nil {
		return err
	}
	if owned != len(ids) {
		return domain.ErrNotFound
	}
	return nil
}

// ---------- AI pipeline ----------

// CreateInboundTextDraft turns a routed external text message into an unassigned quote draft.
func (s *RFQService) CreateInboundTextDraft(
	ctx context.Context, route domain.InboundChannelRoute, in domain.InboundTextRFQDraftInput,
) (*domain.TextRFQDraft, error) {
	return s.createInboundTextDraft(ctx, route, in, nil)
}

// CreateInboundTextDraftForMessage resumes the RFQ reserved for one durable provider message.
func (s *RFQService) CreateInboundTextDraftForMessage(
	ctx context.Context, route domain.InboundChannelRoute, in domain.InboundTextRFQDraftInput,
	rfqID uuid.UUID,
) (*domain.TextRFQDraft, error) {
	if rfqID == uuid.Nil {
		return nil, fmt.Errorf("%w: an inbound provider message needs an RFQ ID", domain.ErrInvalidInput)
	}
	return s.createInboundTextDraft(ctx, route, in, &rfqID)
}

// CreateConversationOrder turns a conversation the customer meant as a separate order into one on
// the channel it arrived through, resuming the RFQ with rfqID.
func (s *RFQService) CreateConversationOrder(ctx context.Context, tenant domain.Tenant,
	channelID uuid.UUID, in domain.InboundTextRFQDraftInput, rfqID uuid.UUID,
) (*domain.TextRFQDraft, error) {
	if s.channels == nil {
		return nil, fmt.Errorf("%w: conversation orders need the channel reader", domain.ErrNotConfigured)
	}
	var channel *domain.Channel
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		// A channel switched off since the conversation began still names the order's type.
		if reader, ok := s.channels.(anyStateChannelReader); ok {
			channel, err = reader.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
		} else {
			channel, err = s.channels.GetActiveByID(ctx, q, tenant.AccountID, tenant.BranchID, channelID)
		}
		return err
	}); err != nil {
		return nil, err
	}
	route := domain.InboundChannelRoute{AccountID: tenant.AccountID, BranchID: tenant.BranchID,
		ChannelID: channel.ID, ChannelType: channel.Type}
	return s.CreateInboundTextDraftForMessage(ctx, route, in, rfqID)
}

func (s *RFQService) createInboundTextDraft(
	ctx context.Context, route domain.InboundChannelRoute, in domain.InboundTextRFQDraftInput,
	rfqID *uuid.UUID,
) (*domain.TextRFQDraft, error) {
	if err := route.Validate(); err != nil {
		return nil, err
	}
	tenant := route.Tenant()
	if err := requireBranch(tenant, "an inbound RFQ draft"); err != nil {
		return nil, err
	}
	normalized, err := s.normalizeTextRFQDraftInput(domain.TextRFQDraftInput{
		ChannelID: route.ChannelID, ClientID: in.ClientID, ClientLabel: in.ClientLabel,
		RawText: in.RawText, WorkType: in.WorkType,
	})
	if err != nil {
		return nil, err
	}
	// Only WhatsApp keeps a greeting as a non-order; a web-link request stays the customer's order.
	return s.createTextDraft(ctx, tenant, normalized, nil, rfqID,
		route.ChannelType == domain.ChannelTypeWhatsApp)
}

// CreateTextDraft turns plain RFQ text into a quote DRAFT for seller review.
func (s *RFQService) CreateTextDraft(
	ctx context.Context, tenant domain.Tenant, in domain.TextRFQDraftInput,
) (*domain.TextRFQDraft, error) {
	if err := requireBranch(tenant, "an RFQ draft"); err != nil {
		return nil, err
	}
	normalized, err := s.normalizeTextRFQDraftInput(in)
	if err != nil {
		return nil, err
	}
	sellerID := tenant.UserID
	return s.createTextDraft(ctx, tenant, normalized, &sellerID, nil, false)
}

// CreateFileDraft turns an order that arrived as a file into a quote DRAFT for seller review.
// The file is read before anything is written, so an unreadable one leaves no half-made order
// behind; once it reads, the RFQ, the stored file and the draft are the same flow the text
// pipeline runs.
func (s *RFQService) CreateFileDraft(
	ctx context.Context, tenant domain.Tenant, in domain.FileRFQDraftInput,
) (*domain.TextRFQDraft, error) {
	if err := requireBranch(tenant, "an RFQ draft"); err != nil {
		return nil, err
	}
	if s.extractor == nil || s.channels == nil || s.attachments == nil {
		return nil, fmt.Errorf("%w: the RFQ file pipeline is not fully wired",
			domain.ErrInvalidInput)
	}
	contentExtractor, ok := s.extractor.(domain.RFQContentExtractor)
	if !ok {
		return nil, domain.ErrNotConfigured
	}

	normalized, format, data, err := s.normalizeFileRFQDraftInput(in)
	if err != nil {
		return nil, err
	}

	pipelineCtx, cancel := context.WithTimeout(ctx, s.cfg.InlinePipelineTimeout)
	defer cancel()
	// A recording is transcribed before its order exists, so that spend carries no rfq_id.
	pipelineCtx = domain.WithAIAccount(pipelineCtx, tenant)
	blocks, extractedText, err := s.readFileContent(pipelineCtx, normalized, format, data)
	if err != nil {
		return nil, err
	}
	if normalized.Note != nil {
		blocks = append(blocks,
			domain.TextContent("Nota del vendedor sobre este pedido:\n"+*normalized.Note))
	}

	// The RFQ keeps whatever text the file yielded. An image or a PDF yields none — the file
	// itself is the record, and the attachment row points at it.
	rawText := extractedText
	if rawText == "" {
		rawText = fileOrderPlaceholder(normalized.Filename)
	}
	rfq, _, err := s.persistReceivedRFQ(ctx, tenant, domain.TextRFQDraftInput{
		ChannelID:   normalized.ChannelID,
		ClientID:    normalized.ClientID,
		ClientLabel: normalized.ClientLabel,
		RawText:     rawText,
		WorkType:    normalized.WorkType,
	}, nil)
	if err != nil {
		return nil, err
	}

	// Storing the file before the model runs means an outage there still leaves the seller the
	// order the client actually sent, on an RFQ they can work by hand.
	attachmentID, storeErr := s.attachments.StoreForRFQ(ctx, tenant, rfq.ID, normalized.File, data,
		extractedText)
	if storeErr != nil {
		return nil, storeErr
	}

	sellerID := tenant.UserID
	pipelineCtx = domain.WithAIRFQ(pipelineCtx, rfq.ID)
	extraction, items, alternatives, err := s.readMaterialsFromContent(pipelineCtx, tenant,
		contentExtractor, blocks, extractedText)
	if err != nil {
		/*
		 * A budget that ran out, or a provider that was not there, says nothing about the file:
		 * it is stored, it is readable, and the sweep has a longer budget with no caller holding
		 * a connection open. So the order is handed over rather than failed, and stays RECEIVED —
		 * which is the truth, because it is still being worked.
		 */
		if deferrableToSweep(err) {
			queueErr := s.attachments.ReturnToQueue(ctx, tenant, attachmentID)
			if queueErr == nil {
				s.log.InfoContext(ctx, "rfq file handed to the attachment sweep",
					slog.String("rfq_id", rfq.ID.String()), slog.Any("reason", err))
				return &domain.TextRFQDraft{RFQ: *rfq}, nil
			}
			// The hand-off itself failed, so the order falls through to FAILED: a seller looking
			// at it by hand beats one waiting on a sweep that will never see the file.
			s.log.ErrorContext(ctx, "could not hand the rfq file to the sweep",
				slog.String("rfq_id", rfq.ID.String()), slog.Any("error", queueErr))
		}
		s.markRFQFailed(ctx, tenant, rfq, &sellerID)
		return nil, err
	}
	if len(items) == 0 {
		s.log.InfoContext(ctx, "rfq file produced no materials",
			slog.String("rfq_id", rfq.ID.String()))
		return &domain.TextRFQDraft{RFQ: *s.markRFQFailed(ctx, tenant, rfq, &sellerID)}, nil
	}
	return s.persistGeneratedDraft(ctx, tenant, rfq, &sellerID, extraction, items, alternatives)
}

// CreateWhatsAppMockDraft simulates one inbound WhatsApp text message in development.
func (s *RFQService) CreateWhatsAppMockDraft(
	ctx context.Context, tenant domain.Tenant, in domain.WhatsAppMockRFQInput,
) (*domain.TextRFQDraft, error) {
	if err := requireBranch(tenant, "a WhatsApp mock message"); err != nil {
		return nil, err
	}
	from, err := requiredText(in.From, "from")
	if err != nil {
		return nil, err
	}
	if err := requireMaxRunes(from, "from", 64); err != nil {
		return nil, err
	}
	profileName, err := optionalLimitedText(in.ProfileName, "profile_name", 160)
	if err != nil {
		return nil, err
	}
	raw, err := s.requiredRFQText(in.Text)
	if err != nil {
		return nil, err
	}

	channel, err := s.resolveWhatsAppChannel(ctx, tenant, in.ChannelID)
	if err != nil {
		return nil, err
	}
	clientLabel := from
	if profileName != nil {
		clientLabel = fmt.Sprintf("%s (%s)", *profileName, from)
	}
	draftIn := domain.TextRFQDraftInput{ChannelID: channel.ID, ClientLabel: &clientLabel, RawText: raw}
	store, ok := s.inboundMessages.(rfqNonOrderStore)
	if !ok {
		return s.createTextDraft(ctx, tenant, draftIn, nil, nil, false)
	}
	// The message is retained the way a real delivery is, so a greeting files as a non-order here too.
	rfqID := uuid.New()
	payload, err := json.Marshal(map[string]string{"provider": "development"})
	if err != nil {
		return nil, err
	}
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		_, err := store.Reserve(ctx, q, tenant.AccountID, tenant.BranchID, channel.ID,
			domain.NewInboundChannelMessage{
				ID: uuid.New(), RFQID: &rfqID, ExternalMessageID: "development-" + uuid.NewString(),
				SenderID: from, SenderLabel: profileName, Body: raw, Payload: payload,
				ProviderReceivedAt: time.Now().UTC(),
			})
		return err
	}); err != nil {
		return nil, err
	}
	return s.createTextDraft(ctx, tenant, draftIn, nil, &rfqID, true)
}

// createTextDraft runs the text pipeline. With nonOrders, a reserved channel message that names no
// material is filed as a non-order instead of a failed order.
func (s *RFQService) createTextDraft(
	ctx context.Context, tenant domain.Tenant, in domain.TextRFQDraftInput, sellerID *uuid.UUID,
	rfqID *uuid.UUID, nonOrders bool,
) (*domain.TextRFQDraft, error) {
	if s.extractor == nil || s.channels == nil {
		return nil, fmt.Errorf("%w: the RFQ pipeline is not fully wired", domain.ErrInvalidInput)
	}

	rfq, existing, err := s.persistReceivedRFQ(ctx, tenant, in, rfqID)
	if err != nil {
		return nil, err
	}
	if existing && rfq.Status != domain.RFQStatusReceived {
		return &domain.TextRFQDraft{RFQ: *rfq}, nil
	}

	ctx = domain.WithAIRFQ(ctx, rfq.ID)
	extraction, items, alternatives, err := s.readMaterials(ctx, tenant, in.RawText)
	if err != nil {
		s.markRFQFailed(ctx, tenant, rfq, sellerID)
		return nil, err
	}
	if len(items) == 0 {
		// A channel message that names no material is a greeting or a question, not a failed order.
		if nonOrders && rfqID != nil {
			message, fileErr := s.fileNonOrder(ctx, tenant, rfq.ID, extraction.Kind)
			if fileErr != nil {
				return nil, fileErr
			}
			if message != nil {
				return &domain.TextRFQDraft{NonOrder: message}, nil
			}
		}
		s.log.InfoContext(ctx, "rfq produced no materials", slog.String("rfq_id", rfq.ID.String()))
		return &domain.TextRFQDraft{RFQ: *s.markRFQFailed(ctx, tenant, rfq, sellerID)}, nil
	}
	return s.persistGeneratedDraft(ctx, tenant, rfq, sellerID, extraction, items, alternatives)
}

// fileNonOrder keeps the message reserved for rfqID as a non-order of kind and removes the RFQ
// opened for it, in one transaction. It returns nil when the RFQ was already worked on or no
// channel message names it, so the caller fails the order as before.
func (s *RFQService) fileNonOrder(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, kind domain.RFQMessageKind,
) (*domain.InboundChannelMessage, error) {
	store, storeOK := s.inboundMessages.(rfqNonOrderStore)
	deleter, deleterOK := s.rfqs.(rfqUnworkedDeleter)
	if !storeOK || !deleterOK {
		return nil, nil
	}
	var message *domain.InboundChannelMessage
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		message, err = store.DetachNonOrder(ctx, q, tenant.AccountID, tenant.BranchID, rfqID,
			domain.InboundMessageKindFor(kind))
		if err != nil || message == nil {
			return err
		}
		deleted, err := deleter.DeleteUnworked(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
		if err == nil && !deleted {
			return errRFQAlreadyWorked
		}
		return err
	})
	if errors.Is(err, errRFQAlreadyWorked) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return message, nil
}

// readMaterialsFromContent is readMaterials for an order that arrived as a file. Interpretation
// memory is keyed on text, so it only applies when the file yielded some: a photo has nothing
// to look up examples by.
func (s *RFQService) readMaterialsFromContent(
	ctx context.Context, tenant domain.Tenant, extractor domain.RFQContentExtractor,
	blocks []domain.Content, extractedText string,
) (*domain.RFQExtraction, []domain.NewQuoteItem, []domain.NewQuoteItemAlternative, error) {
	var examples []domain.RFQInterpretationExample
	if s.memories != nil && extractedText != "" {
		var memoryErr error
		examples, memoryErr = s.memories.FindInterpretationExamples(ctx, tenant, extractedText)
		if memoryErr != nil {
			s.log.WarnContext(ctx, "interpretation memory unavailable", slog.Any("error", memoryErr))
		}
	}
	extraction, err := extractor.ExtractFromContent(ctx, blocks, examples)
	if err != nil {
		return nil, nil, nil, err
	}
	if extraction == nil {
		return nil, nil, nil, fmt.Errorf("%w: RFQ extraction returned no result",
			domain.ErrInvalidInput)
	}
	return s.quoteItemsFromExtraction(ctx, tenant, extraction)
}

func (s *RFQService) readMaterials(
	ctx context.Context, tenant domain.Tenant, raw string,
) (*domain.RFQExtraction, []domain.NewQuoteItem, []domain.NewQuoteItemAlternative, error) {
	pipelineCtx, cancel := context.WithTimeout(domain.WithAIAccount(ctx, tenant),
		s.cfg.InlinePipelineTimeout)
	defer cancel()

	var examples []domain.RFQInterpretationExample
	if s.memories != nil {
		var memoryErr error
		examples, memoryErr = s.memories.FindInterpretationExamples(pipelineCtx, tenant, raw)
		if memoryErr != nil {
			s.log.WarnContext(ctx, "interpretation memory unavailable", slog.Any("error", memoryErr))
		}
	}
	var extraction *domain.RFQExtraction
	var err error
	if aware, ok := s.extractor.(memoryAwareRFQExtractor); ok && len(examples) > 0 {
		extraction, err = aware.ExtractWithExamples(pipelineCtx, raw, examples)
	} else {
		extraction, err = s.extractor.Extract(pipelineCtx, raw)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if extraction == nil {
		return nil, nil, nil, fmt.Errorf("%w: RFQ extraction returned no result",
			domain.ErrInvalidInput)
	}
	return s.quoteItemsFromExtraction(pipelineCtx, tenant, extraction)
}

// quoteItemsFromExtraction turns one model answer into matched draft lines, whatever the order
// arrived as.
func (s *RFQService) quoteItemsFromExtraction(
	ctx context.Context, tenant domain.Tenant, extraction *domain.RFQExtraction,
) (*domain.RFQExtraction, []domain.NewQuoteItem, []domain.NewQuoteItemAlternative, error) {
	// Matching runs one query per line, so an order that came back as a catalog would turn one
	// request into hundreds of them. Stated in the prompt, enforced here.
	if len(extraction.Lines) > s.cfg.MaxItems {
		return nil, nil, nil, fmt.Errorf("%w: the order lists more than %d materials, which is a "+
			"catalog rather than a message", domain.ErrInvalidInput, s.cfg.MaxItems)
	}
	lines, demoted := sanitizeRFQLines(extraction.Lines)
	extraction.Lines = lines
	items := newQuoteItemsFromRFQLines(lines)
	if len(items) == 0 {
		return extraction, nil, nil, nil
	}
	return extraction, items, s.applyMatches(ctx, tenant, items, lines, demoted), nil
}

// applyMatches searches the catalog on each line's cleaned text, keeping seller corrections keyed
// on the client's words, and leaves for the seller any line the model's reading was repaired on or
// whose unit the matched product is not sold in.
func (s *RFQService) applyMatches(
	ctx context.Context, tenant domain.Tenant, items []domain.NewQuoteItem,
	lines []domain.ExtractedRFQLine, demoted []bool,
) []domain.NewQuoteItemAlternative {
	for i := range items {
		normalizeMatchedUnit(&items[i], domain.LineMatch{})
	}
	if s.matcher == nil {
		return nil
	}
	queries := make([]domain.MatchQuery, len(items))
	for i, item := range items {
		queries[i] = domain.MatchQuery{Text: item.RequestedDescription, Original: item.RequestedDescription}
		if search := lines[i].SearchDescription; search != "" &&
			(pricePreferenceWording[lines[i].SelectionPreference] != nil ||
				searchKeepsConstraints(item.RequestedDescription, search)) {
			queries[i].Text = search
		}
	}
	matches, err := s.matcher.MatchQueries(ctx, tenant, queries)
	if err != nil {
		s.log.WarnContext(ctx, "catalog matching did not run; every line stays flagged",
			slog.Any("error", err), slog.Int("lines", len(items)))
		return nil
	}
	if len(matches) != len(items) {
		s.log.ErrorContext(ctx, "catalog matching returned a different number of decisions",
			slog.Int("decisions", len(matches)), slog.Int("lines", len(items)))
		return nil
	}
	var alternatives []domain.NewQuoteItemAlternative
	for i, line := range lines {
		if pricePreferenceWording[line.SelectionPreference] != nil && matches[i].ProductID != nil {
			matches[i].MatchStatus = domain.ItemMatchStatusAmbiguous
		}
	}
	if s.priceSelector != nil {
		if err := s.priceSelector.Select(ctx, tenant, lines, matches); err != nil {
			s.log.WarnContext(ctx, "RFQ price selection did not run; price preferences stay flagged", slog.Any("error", err))
		}
	}
	for i, match := range matches {
		if demoted[i] && match.MatchStatus == domain.ItemMatchStatusMatched {
			match.MatchStatus = domain.ItemMatchStatusAmbiguous
		}
		unitNeedsReview := normalizeMatchedUnit(&items[i], match)
		if match.MatchStatus == domain.ItemMatchStatusMatched &&
			(demoted[i] || unitNeedsReview || domain.UnitsConflict(items[i].Unit, leaderUnit(match))) {
			match.MatchStatus = domain.ItemMatchStatusAmbiguous
		}
		items[i].ProductID = match.ProductID
		items[i].MatchStatus = match.MatchStatus
		items[i].ConfidenceScore = decimal.NewNullDecimal(match.Confidence)
		alternatives = append(alternatives, alternativesFromMatch(items[i].ID, match)...)
	}
	return alternatives
}

// searchKeepsConstraints reports whether the extractor's search text can stand in for the client's
// words: it names nothing the client did not and keeps every size and measure the client wrote.
// Dropped filler and purpose words are the point of it ("arena para revocar" searches "arena");
// a dropped "50 kg" would search a different product.
func searchKeepsConstraints(original, search string) bool {
	asked := slices.DeleteFunc(lineTokens(accentFolder.Replace(strings.ToLower(original))),
		func(t matchToken) bool { return t.packaging })
	query := slices.DeleteFunc(lineTokens(search), func(t matchToken) bool { return t.packaging })
	if len(query) == 0 || !priceConstraintsCovered(query, asked) {
		return false
	}
	figures := slices.DeleteFunc(slices.Clone(asked), func(t matchToken) bool { return t.kind == tokenWord })
	return len(figures) == 0 || priceConstraintsCovered(figures, query)
}

// leaderUnit is the unit the product a line was matched to is sold in, or nil when unknown.
func leaderUnit(match domain.LineMatch) *string {
	if match.ProductID == nil {
		return nil
	}
	for _, candidate := range match.Candidates {
		if candidate.ProductID == *match.ProductID {
			return candidate.Unit
		}
	}
	return nil
}

func (s *RFQService) persistReceivedRFQ(
	ctx context.Context, tenant domain.Tenant, in domain.TextRFQDraftInput, rfqID *uuid.UUID,
) (*domain.RFQ, bool, error) {
	var rfq *domain.RFQ
	existing := false
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if rfqID != nil {
			stored, getErr := s.rfqs.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, *rfqID)
			if getErr == nil {
				rfq = stored
				existing = true
				return nil
			}
			if !errors.Is(getErr, domain.ErrNotFound) {
				return getErr
			}
		}
		if _, channelErr := s.channels.GetActiveByID(ctx, q, tenant.AccountID, tenant.BranchID,
			in.ChannelID); channelErr != nil {
			return channelErr
		}
		var createErr error
		rfq, createErr = s.rfqs.Create(ctx, q, tenant.AccountID, domain.NewRFQ{
			ID:          rfqID,
			BranchID:    tenant.BranchID,
			ClientID:    in.ClientID,
			ChannelID:   in.ChannelID,
			RawText:     &in.RawText,
			Status:      domain.RFQStatusReceived,
			WorkType:    in.WorkType,
			ClientLabel: in.ClientLabel,
		})
		return createErr
	})
	if err != nil {
		return nil, false, err
	}
	return rfq, existing, nil
}

/*
 * markRFQFailed closes out an RFQ the pipeline could not turn into a quote, whether the model
 * refused, ran out of time, or read no materials at all. Without it the row keeps the RECEIVED
 * it was created with, which the backoffice reads as still in progress — so a seller waits on a
 * pipeline that already gave up instead of loading the order by hand.
 *
 * It runs on the request context rather than the pipeline one, which is exactly the context that
 * has just expired when a timeout is what brought us here. A failure to record the failure is
 * logged and swallowed: the caller is owed the original error, not this one.
 */
/*
 * deferrableToSweep separates "this order could not be interpreted in time" from "this order
 * cannot be interpreted". The first is about the budget or the provider and a later run may well
 * succeed; the second is about the file, and no later run changes it.
 *
 * A cancelled caller is deliberately absent: nothing can be written once the request is gone.
 */
func deferrableToSweep(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, domain.ErrAIUnavailable)
}

func (s *RFQService) markRFQFailed(
	ctx context.Context, tenant domain.Tenant, rfq *domain.RFQ, sellerID *uuid.UUID,
) *domain.RFQ {
	failed := rfq
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		previous := rfq.Status
		if _, appendErr := s.rfqs.AppendStatusChange(ctx, q, tenant.AccountID, rfq.ID, &previous,
			domain.RFQStatusFailed, sellerID); appendErr != nil {
			return appendErr
		}
		updated, updateErr := s.rfqs.UpdateStatus(ctx, q, tenant.AccountID, rfq.ID,
			domain.RFQStatusFailed)
		if updateErr != nil {
			return updateErr
		}
		failed = updated
		return nil
	}); err != nil {
		s.log.ErrorContext(ctx, "could not mark the rfq as failed",
			slog.String("rfq_id", rfq.ID.String()), slog.Any("error", err))
	}
	return failed
}

func (s *RFQService) persistGeneratedDraft(
	ctx context.Context, tenant domain.Tenant, rfq *domain.RFQ, sellerID *uuid.UUID,
	extraction *domain.RFQExtraction, items []domain.NewQuoteItem,
	alternatives []domain.NewQuoteItemAlternative,
) (*domain.TextRFQDraft, error) {
	return s.persistMaterialDraft(ctx, tenant, rfq, sellerID, extraction, items, alternatives, nil, "")
}

func (s *RFQService) persistMaterialDraft(ctx context.Context, tenant domain.Tenant, rfq *domain.RFQ,
	sellerID *uuid.UUID, extraction *domain.RFQExtraction, items []domain.NewQuoteItem,
	alternatives []domain.NewQuoteItemAlternative, sourceIDs []uuid.UUID, materialText string,
) (*domain.TextRFQDraft, error) {
	proposedItems := slices.Clone(items)
	if materialText != "" {
		var err error
		items, _, err = consolidateMaterialQuantities(nil, items, materialText, blockedMaterialIDs(items, alternatives, extraction.Lines))
		if err != nil {
			return nil, err
		}
	}
	var draft domain.TextRFQDraft
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		window, err := s.materialWindow(ctx, q, tenant, rfq.ID, true)
		if err != nil {
			return err
		}
		quote, createQuoteErr := s.quotes.Create(ctx, q, tenant.AccountID, domain.NewQuote{
			BranchID:      tenant.BranchID,
			ClientID:      rfq.ClientID,
			RFQID:         rfq.ID,
			SellerID:      sellerID,
			CurrentStatus: domain.QuoteStatusDraft,
		})
		if createQuoteErr != nil {
			return createQuoteErr
		}

		version, createVersionErr := s.quotes.CreateVersion(ctx, q, tenant.AccountID,
			domain.NewQuoteVersion{
				QuoteID:       quote.ID,
				AuthorID:      sellerID,
				VersionNumber: 1,
				Currency:      domain.DefaultCurrency,
				Total:         decimal.Zero,
				IsImmutable:   false,
			})
		if createVersionErr != nil {
			return createVersionErr
		}

		createdItems, createItemsErr := s.quotes.CreateItems(ctx, q, tenant.AccountID,
			version.ID, items)
		if createItemsErr != nil {
			return createItemsErr
		}
		allAlternatives, alternativesErr := s.withConfiguredAlternatives(ctx, q, tenant.AccountID,
			createdItems, alternatives)
		if alternativesErr != nil {
			return alternativesErr
		}
		candidates, candidatesErr := s.persistAlternatives(ctx, q, tenant.AccountID, createdItems,
			allAlternatives)
		if candidatesErr != nil {
			return candidatesErr
		}
		if s.generations == nil {
			return fmt.Errorf("%w: AI generation persistence is not wired", domain.ErrInvalidInput)
		}
		generationItems, generationItemsErr := newQuoteAIGenerationItems(extraction.Lines, proposedItems)
		if generationItemsErr != nil {
			return generationItemsErr
		}
		if _, generationErr := s.generations.Create(ctx, q, tenant.AccountID,
			newQuoteAIGeneration(quote.ID, version.ID, extraction), generationItems); generationErr != nil {
			return generationErr
		}

		quote, updateQuoteErr := s.quotes.UpdateCurrentVersion(ctx, q, tenant.AccountID,
			quote.ID, version.ID)
		if updateQuoteErr != nil {
			return updateQuoteErr
		}

		previousRFQStatus := rfq.Status
		if _, appendRFQErr := s.rfqs.AppendStatusChange(ctx, q, tenant.AccountID, rfq.ID,
			&previousRFQStatus, domain.RFQStatusGenerated, sellerID); appendRFQErr != nil {
			return appendRFQErr
		}
		if _, appendQuoteErr := s.quotes.AppendStatusChange(ctx, q, tenant.AccountID, quote.ID,
			nil, domain.QuoteStatusDraft, sellerID); appendQuoteErr != nil {
			return appendQuoteErr
		}

		generated, updateRFQErr := s.rfqs.UpdateStatus(ctx, q, tenant.AccountID, rfq.ID,
			domain.RFQStatusGenerated)
		if updateRFQErr != nil {
			return updateRFQErr
		}

		if err := s.saveNameSuggestion(ctx, q, tenant, rfq.ID, extraction.DeclaredCustomerName); err != nil {
			return err
		}
		draft = domain.TextRFQDraft{
			RFQ:          *generated,
			Quote:        quote,
			Version:      version,
			Items:        createdItems,
			Alternatives: candidates,
		}
		if s.autoQuoter != nil {
			priced, err := s.autoQuoter.TryAutoQuote(ctx, q, tenant, quote.ID)
			if err != nil {
				return err
			}
			if priced != nil {
				draft.Quote, draft.Version, draft.Items, draft.Alternatives = &priced.Quote, &priced.Version, priced.Items, priced.Alternatives
			}
		}
		return s.saveMaterialProgress(ctx, q, tenant, window, sourceIDs, nil)
	})
	if err != nil {
		return nil, err
	}
	return &draft, nil
}

func newQuoteAIGeneration(
	quoteID, versionID uuid.UUID, extraction *domain.RFQExtraction,
) domain.NewQuoteAIGeneration {
	return domain.NewQuoteAIGeneration{
		QuoteID: quoteID, QuoteVersionID: versionID,
		Provider: extraction.Usage.Provider, Model: extraction.Usage.Model,
		PromptVersion: extraction.PromptVersion, SchemaVersion: extraction.SchemaVersion,
		InputTokens: extraction.Usage.InputTokens, OutputTokens: extraction.Usage.OutputTokens,
		CacheReadTokens:  extraction.Usage.CacheReadTokens,
		CacheWriteTokens: extraction.Usage.CacheWriteTokens,
	}
}

func newQuoteAIGenerationItems(
	lines []domain.ExtractedRFQLine, items []domain.NewQuoteItem,
) ([]domain.NewQuoteAIGenerationItem, error) {
	if len(lines) != len(items) {
		return nil, fmt.Errorf("%w: extraction lines and quote items are not aligned",
			domain.ErrInvalidInput)
	}
	snapshots := make([]domain.NewQuoteAIGenerationItem, 0, len(items))
	for i, item := range items {
		snapshots = append(snapshots, domain.NewQuoteAIGenerationItem{
			Position: i, SourceQuoteItemID: item.ID, ProductID: item.ProductID,
			RequestedDescription: item.RequestedDescription, Quantity: item.Quantity, Unit: item.Unit,
			QuantitySource: lines[i].Source, QuantityRationale: lines[i].QuantityRationale,
			MatchStatus: item.MatchStatus, ConfidenceScore: item.ConfidenceScore,
		})
	}
	return snapshots, nil
}

// persistAlternatives writes matcher candidates and catalog recommendations, then reads them back
// with the catalog identity the seller needs to tell them apart.
func (s *RFQService) persistAlternatives(
	ctx context.Context, q repository.Querier, accountID uuid.UUID, items []domain.QuoteItem,
	alternatives []domain.NewQuoteItemAlternative,
) (map[uuid.UUID][]domain.QuoteItemAlternative, error) {
	if len(alternatives) == 0 {
		return nil, nil
	}
	if err := s.quotes.CreateAlternatives(ctx, q, accountID, alternatives); err != nil {
		return nil, err
	}
	return s.quotes.ListAlternativesByItemIDs(ctx, q, accountID, quoteItemIDs(items))
}

// withConfiguredAlternatives adds active same-unit ECONOMY and PREMIUM catalog links to each
// matched draft line. The relationship type survives with the suggestion, while a product the
// matcher already offered is annotated instead of written twice.
func (s *RFQService) withConfiguredAlternatives(
	ctx context.Context, q repository.Querier, accountID uuid.UUID, items []domain.QuoteItem,
	alternatives []domain.NewQuoteItemAlternative,
) ([]domain.NewQuoteItemAlternative, error) {
	if s.productAlternatives == nil {
		return alternatives, nil
	}
	productIDs := quoteItemProductIDs(items)
	if len(productIDs) == 0 {
		return alternatives, nil
	}

	result := append([]domain.NewQuoteItemAlternative(nil), alternatives...)
	byItemProduct := make(map[uuid.UUID]map[uuid.UUID]int, len(items))
	nextRank := make(map[uuid.UUID]int, len(items))
	for _, item := range items {
		nextRank[item.ID] = 1
	}
	for index, alternative := range result {
		if alternative.Rank >= nextRank[alternative.QuoteItemID] {
			nextRank[alternative.QuoteItemID] = alternative.Rank + 1
		}
		if alternative.ProductID == nil {
			continue
		}
		if byItemProduct[alternative.QuoteItemID] == nil {
			byItemProduct[alternative.QuoteItemID] = make(map[uuid.UUID]int)
		}
		byItemProduct[alternative.QuoteItemID][*alternative.ProductID] = index
	}

	for _, kind := range []domain.ProductAlternativeType{
		domain.ProductAlternativeEconomy,
		domain.ProductAlternativePremium,
	} {
		byBase, err := s.productAlternatives.ListByBaseProductIDs(ctx, q, accountID, productIDs, kind)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item.ProductID == nil {
				continue
			}
			if byItemProduct[item.ID] == nil {
				byItemProduct[item.ID] = make(map[uuid.UUID]int)
			}
			for _, configured := range byBase[*item.ProductID] {
				productID := configured.Product.ID
				if productID == *item.ProductID {
					continue
				}
				recommendationType := kind
				if index, exists := byItemProduct[item.ID][productID]; exists {
					result[index].RecommendationType = &recommendationType
					continue
				}
				result = append(result, domain.NewQuoteItemAlternative{
					QuoteItemID: item.ID, ProductID: &productID,
					Type:               domain.QuoteItemAlternativeTypeProduct,
					RecommendationType: &recommendationType,
					Origin:             domain.QuoteItemAlternativeOriginAI,
					Rank:               nextRank[item.ID],
				})
				byItemProduct[item.ID][productID] = len(result) - 1
				nextRank[item.ID]++
			}
		}
	}
	return result, nil
}

func (s *RFQService) getActiveChannel(
	ctx context.Context, tenant domain.Tenant, channelID uuid.UUID,
) (*domain.Channel, error) {
	var channel *domain.Channel
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var getErr error
		channel, getErr = s.channels.GetActiveByID(ctx, q, tenant.AccountID, tenant.BranchID,
			channelID)
		return getErr
	})
	if err != nil {
		return nil, err
	}
	return channel, nil
}

func (s *RFQService) resolveWhatsAppChannel(
	ctx context.Context, tenant domain.Tenant, channelID *uuid.UUID,
) (*domain.Channel, error) {
	if s.channels == nil {
		return nil, fmt.Errorf("%w: the RFQ pipeline is not fully wired", domain.ErrInvalidInput)
	}
	if channelID != nil {
		if *channelID == uuid.Nil {
			return nil, fmt.Errorf("%w: channel_id must be a valid UUID", domain.ErrInvalidInput)
		}
		channel, err := s.getActiveChannel(ctx, tenant, *channelID)
		if err != nil {
			return nil, err
		}
		if channel.Type != domain.ChannelTypeWhatsApp {
			return nil, fmt.Errorf("%w: channel_id must identify a WhatsApp channel",
				domain.ErrInvalidInput)
		}
		return channel, nil
	}

	var channels []domain.Channel
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var listErr error
		channels, listErr = s.channels.ListActiveByType(ctx, q, tenant.AccountID,
			tenant.BranchID, domain.ChannelTypeWhatsApp)
		return listErr
	})
	if err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return nil, fmt.Errorf("%w: no active WhatsApp channel for the selected branch",
			domain.ErrNotFound)
	}
	if len(channels) > 1 {
		return nil, fmt.Errorf(
			"%w: channel_id is required when the branch has multiple WhatsApp channels",
			domain.ErrInvalidInput)
	}
	return &channels[0], nil
}

func (s *RFQService) normalizeTextRFQDraftInput(
	in domain.TextRFQDraftInput,
) (domain.TextRFQDraftInput, error) {
	if in.ChannelID == uuid.Nil {
		return domain.TextRFQDraftInput{}, fmt.Errorf("%w: channel_id is required",
			domain.ErrInvalidInput)
	}
	raw, err := s.requiredRFQText(in.RawText)
	if err != nil {
		return domain.TextRFQDraftInput{}, err
	}
	clientLabel, err := optionalLimitedText(in.ClientLabel, "client_label", 255)
	if err != nil {
		return domain.TextRFQDraftInput{}, err
	}
	workType, err := optionalLimitedText(in.WorkType, "work_type", 255)
	if err != nil {
		return domain.TextRFQDraftInput{}, err
	}
	in.RawText = raw
	in.ClientLabel = clientLabel
	in.WorkType = workType
	return in, nil
}

/*
 * normalizeFileRFQDraftInput checks the envelope and buffers the file, refusing a type or a
 * size before any of it is read. It returns the resolved format and the bytes, so the caller
 * reads the upload once and both the model and storage are served from the same buffer.
 */
func (s *RFQService) normalizeFileRFQDraftInput(
	in domain.FileRFQDraftInput,
) (domain.FileRFQDraftInput, domain.AttachmentFormat, []byte, error) {
	var empty domain.AttachmentFormat
	if in.ChannelID == uuid.Nil {
		return in, empty, nil, fmt.Errorf("%w: channel_id is required", domain.ErrInvalidInput)
	}
	clientLabel, err := optionalLimitedText(in.ClientLabel, "client_label", 255)
	if err != nil {
		return in, empty, nil, err
	}
	workType, err := optionalLimitedText(in.WorkType, "work_type", 255)
	if err != nil {
		return in, empty, nil, err
	}
	note, err := optionalLimitedText(in.Note, "note", s.cfg.MaxTextCharacters)
	if err != nil {
		return in, empty, nil, err
	}

	in.File.ContentType = normalizeContentType(in.File.ContentType)
	format, ok := domain.AttachmentFormatFor(in.File.ContentType)
	if !ok {
		return in, empty, nil, domain.WithCode(domain.CodeUnsupportedFileType, fmt.Errorf(
			"%w: %q is not an accepted file type, which are: %s", domain.ErrInvalidInput,
			in.File.ContentType, strings.Join(domain.AcceptedAttachmentContentTypes(), ", ")))
	}
	data, err := readUpload(in.File, s.maxFileSize)
	if err != nil {
		return in, empty, nil, err
	}
	if err := refuseLegacyExcel(format, data); err != nil {
		return in, empty, nil, err
	}

	in.ClientLabel = clientLabel
	in.WorkType = workType
	in.Note = note
	// The extension decides how a recording is decoded, and the client's filename may carry none,
	// so the accepted format's own extension stands in.
	if in.Filename == "" || !strings.Contains(in.Filename, ".") {
		in.Filename = "pedido." + format.Extension
	}
	return in, format, data, nil
}

// fileOrderPlaceholderPrefix opens the raw_text of an order whose file yields no text of its own — a
// photo or a PDF. The row cannot be blank and the file is the record, so it names the file.
const fileOrderPlaceholderPrefix = "Pedido recibido como archivo: "

func fileOrderPlaceholder(filename string) string {
	return fileOrderPlaceholderPrefix + filename
}

func (s *RFQService) requiredRFQText(raw string) (string, error) {
	text, err := requiredText(raw, "raw_text")
	if err != nil {
		return "", err
	}
	if err := requireMaxRunes(text, "raw_text", s.cfg.MaxTextCharacters); err != nil {
		return "", err
	}
	return text, nil
}

// sanitizeRFQLines repairs what the model got wrong on a line instead of refusing the whole order:
// the repaired line is kept and marked demoted, so it reaches the seller flagged rather than
// decided. Only a line with no words at all is dropped, since there is nothing to show of it.
func sanitizeRFQLines(lines []domain.ExtractedRFQLine) ([]domain.ExtractedRFQLine, []bool) {
	kept := make([]domain.ExtractedRFQLine, 0, len(lines))
	demoted := make([]bool, 0, len(lines))
	for _, line := range lines {
		repaired := false
		line.RequestedDescription = strings.TrimSpace(line.RequestedDescription)
		line.SearchDescription = strings.TrimSpace(line.SearchDescription)
		if line.RequestedDescription == "" {
			if line.SearchDescription == "" {
				continue
			}
			line.RequestedDescription, repaired = line.SearchDescription, true
		}
		if truncated, cut := truncateRunes(line.RequestedDescription, 512); cut {
			line.RequestedDescription, repaired = truncated, true
		}
		line.SearchDescription, _ = truncateRunes(line.SearchDescription, 512)
		// A preference whose search text lost a constraint the client stated would price the wrong
		// product, so both go and the line is searched on the client's own words.
		if validateRFQSelection(line, "item") != nil {
			line.SelectionPreference, line.SearchDescription, repaired = domain.RFQSelectionNone, "", true
		}
		if validateQuantitySource(line, "item") != nil ||
			validateAmount(line.Quantity, "item.quantity") != nil {
			line.Source, line.Quantity, repaired = domain.QuantitySourceUnresolved, decimal.Zero, true
			// The model's rationale explains the number just discarded.
			line.QuantityRationale = ""
		}
		if unit := optionalText(line.Unit); unit != nil && utf8.RuneCountInString(*unit) > 64 {
			line.Unit, repaired = nil, true
		} else {
			line.Unit = unit
		}
		line.QuantityRationale, _ = truncateRunes(strings.TrimSpace(line.QuantityRationale), 512)
		kept = append(kept, line)
		demoted = append(demoted, repaired)
	}
	return kept, demoted
}

// newQuoteItemsFromRFQLines turns sanitized lines into unmatched draft items, one per line.
func newQuoteItemsFromRFQLines(lines []domain.ExtractedRFQLine) []domain.NewQuoteItem {
	items := make([]domain.NewQuoteItem, 0, len(lines))
	for _, line := range lines {
		items = append(items, domain.NewQuoteItem{
			ID:                   uuid.New(),
			RequestedDescription: line.RequestedDescription,
			Quantity:             line.Quantity,
			Unit:                 line.Unit,
			MatchStatus:          domain.ItemMatchStatusNoMatch,
			QuantityRationale:    optionalText(&line.QuantityRationale),
		})
	}
	return items
}

// truncateRunes cuts value to at most max characters and reports whether it had to.
func truncateRunes(value string, max int) (string, bool) {
	if utf8.RuneCountInString(value) <= max {
		return value, false
	}
	return strings.TrimSpace(string([]rune(value)[:max])), true
}

func alternativesFromMatch(
	itemID uuid.UUID, match domain.LineMatch,
) []domain.NewQuoteItemAlternative {
	if match.MatchStatus == domain.ItemMatchStatusMatched && !match.SettledByReview {
		return nil
	}
	alternatives := make([]domain.NewQuoteItemAlternative, 0, len(match.Candidates))
	for i, candidate := range match.Candidates {
		if match.ProductID != nil && *match.ProductID == candidate.ProductID {
			continue
		}
		if candidate.Confidence.IsZero() {
			continue
		}
		productID := candidate.ProductID
		alternatives = append(alternatives, domain.NewQuoteItemAlternative{
			QuoteItemID:     itemID,
			ProductID:       &productID,
			Type:            domain.QuoteItemAlternativeTypeProduct,
			Origin:          domain.QuoteItemAlternativeOriginAI,
			Rank:            i + 1,
			ConfidenceScore: decimal.NewNullDecimal(candidate.Confidence),
		})
	}
	return alternatives
}

func validateQuantitySource(line domain.ExtractedRFQLine, field string) error {
	switch line.Source {
	case domain.QuantitySourceExplicit, domain.QuantitySourceDerived:
		if !line.Quantity.IsPositive() {
			return fmt.Errorf("%w: %s.quantity must be positive when it comes from the message",
				domain.ErrInvalidInput, field)
		}
	case domain.QuantitySourceUnresolved:
		if !line.Quantity.IsZero() {
			return fmt.Errorf("%w: %s.quantity must be zero when no quantity could be read",
				domain.ErrInvalidInput, field)
		}
	default:
		return fmt.Errorf("%w: %s.quantity_source %q is not a known source",
			domain.ErrInvalidInput, field, line.Source)
	}
	return nil
}

func optionalLimitedText(raw *string, field string, max int) (*string, error) {
	trimmed := optionalText(raw)
	if trimmed == nil {
		return nil, nil
	}
	if err := requireMaxRunes(*trimmed, field, max); err != nil {
		return nil, err
	}
	return trimmed, nil
}

func requireMaxRunes(value, field string, max int) error {
	if utf8.RuneCountInString(value) > max {
		return fmt.Errorf("%w: %s cannot exceed %d characters", domain.ErrInvalidInput, field, max)
	}
	return nil
}

// sumItemSubtotals totals a version's item subtotals, ignoring lines nothing has valued yet.
func sumItemSubtotals(items []domain.QuoteItem) decimal.Decimal {
	totals := decimal.Zero
	for _, item := range items {
		if item.Subtotal.Valid {
			totals = totals.Add(item.Subtotal.Decimal)
		}
	}
	return totals
}

// normalizeDiscountRule validates and trims the entries a manual discount is created from.
// The amount is set by the caller once the rule is validated against its scope base.
func normalizeDiscountRule(in domain.QuoteDiscountCreate) (domain.QuoteDiscountCreate, error) {
	in.Description = strings.TrimSpace(in.Description)
	if in.Description == "" {
		return domain.QuoteDiscountCreate{}, fmt.Errorf("%w: description is required",
			domain.ErrInvalidInput)
	}
	if err := requireMaxRunes(in.Description, "description", 512); err != nil {
		return domain.QuoteDiscountCreate{}, err
	}
	if in.ActionType != domain.PromotionActionFixedAmount &&
		in.ActionType != domain.PromotionActionPercentage {
		return domain.QuoteDiscountCreate{}, fmt.Errorf(
			"%w: action_type must be FIXED_AMOUNT or PERCENTAGE", domain.ErrInvalidInput)
	}
	if in.Value.LessThanOrEqual(decimal.Zero) {
		return domain.QuoteDiscountCreate{}, fmt.Errorf("%w: value must be greater than zero",
			domain.ErrInvalidInput)
	}
	if err := validateAmount(in.Value, "value"); err != nil {
		return domain.QuoteDiscountCreate{}, err
	}
	if in.ActionType == domain.PromotionActionPercentage &&
		in.Value.GreaterThan(decimal.NewFromInt(100)) {
		return domain.QuoteDiscountCreate{}, fmt.Errorf(
			"%w: a percentage discount cannot exceed 100", domain.ErrInvalidInput)
	}
	if err := validateDiscountScope(in.Scope, len(in.ItemIDs)); err != nil {
		return domain.QuoteDiscountCreate{}, err
	}
	return in, nil
}

// validateDiscountUpdate checks the patch entries a manual discount is edited with. Values
// the caller did not send stay nil, so the transaction can tell a rule edit from a plain
// suppression toggle.
func validateDiscountUpdate(in *domain.QuoteDiscountUpdate) error {
	if in.Description != nil {
		*in.Description = strings.TrimSpace(*in.Description)
		if *in.Description == "" {
			return fmt.Errorf("%w: description is required", domain.ErrInvalidInput)
		}
		if err := requireMaxRunes(*in.Description, "description", 512); err != nil {
			return err
		}
	}
	if in.Value != nil {
		if in.Value.LessThanOrEqual(decimal.Zero) {
			return fmt.Errorf("%w: value must be greater than zero", domain.ErrInvalidInput)
		}
		if err := validateAmount(*in.Value, "value"); err != nil {
			return err
		}
		if in.ActionType != nil && *in.ActionType == domain.PromotionActionPercentage &&
			in.Value.GreaterThan(decimal.NewFromInt(100)) {
			return fmt.Errorf("%w: a percentage discount cannot exceed 100",
				domain.ErrInvalidInput)
		}
	}
	if in.ActionType != nil &&
		*in.ActionType != domain.PromotionActionFixedAmount &&
		*in.ActionType != domain.PromotionActionPercentage {
		return fmt.Errorf("%w: action_type must be FIXED_AMOUNT or PERCENTAGE",
			domain.ErrInvalidInput)
	}
	if in.Scope != nil {
		return validateDiscountScope(*in.Scope, len(in.ItemIDs))
	}
	if len(in.ItemIDs) > 0 && in.Scope == nil {
		return fmt.Errorf("%w: item_ids needs a scope", domain.ErrInvalidInput)
	}
	return nil
}

// validateDiscountScope enforces the item count a discount scope allows.
func validateDiscountScope(scope domain.DiscountScope, itemCount int) error {
	switch scope {
	case domain.DiscountScopeTotal:
		if itemCount != 0 {
			return fmt.Errorf("%w: a TOTAL discount applies to no items",
				domain.ErrInvalidInput)
		}
	case domain.DiscountScopeItem, domain.DiscountScopeItemSet:
		if itemCount == 0 {
			return fmt.Errorf("%w: %s scope needs at least one item",
				domain.ErrInvalidInput, scope)
		}
	default:
		return fmt.Errorf("%w: scope must be TOTAL, ITEM or ITEM_SET",
			domain.ErrInvalidInput)
	}
	if scope == domain.DiscountScopeItem && itemCount != 1 {
		return fmt.Errorf("%w: ITEM scope takes exactly one item", domain.ErrInvalidInput)
	}
	return nil
}

// amountForRule validates the lines a manual discount covers and returns the money its rule
// applies: the fixed amount as typed, or the percentage of the covered base.
func (s *RFQService) amountForRule(items []domain.QuoteItem, in domain.QuoteDiscountCreate) (decimal.Decimal, error) {
	base, err := scopeBaseForItems(items, in.Scope, in.ItemIDs)
	if err != nil {
		return decimal.Zero, err
	}
	amount := ruleAmount(base, in.ActionType, in.Value)
	if in.ActionType == domain.PromotionActionFixedAmount && amount.GreaterThan(base) {
		return decimal.Zero, fmt.Errorf("%w: the discount cannot exceed the subtotal it covers",
			domain.ErrInvalidInput)
	}
	return amount, nil
}

// discountRule is the resolved shape of a manual discount before it is written.
type discountRule struct {
	actionType domain.PromotionActionType
	value      decimal.Decimal
	amount     decimal.Decimal
	scope      domain.DiscountScope
	items      []uuid.UUID
}

// rebuiltRule merges the current discount with a patch: absent patch fields keep the stored
// rule, and the covered lines come from ItemIDs or, when absent, from the existing links.
func (s *RFQService) rebuiltRule(
	ctx context.Context, q repository.Querier, accountID, versionID uuid.UUID,
	existing *domain.QuoteDiscount, in domain.QuoteDiscountUpdate,
) (discountRule, error) {
	rule := discountRule{actionType: existing.ActionType, value: decimal.Zero, scope: existing.Scope}
	if existing.ActionValue != nil {
		rule.value = *existing.ActionValue
	}
	if in.ActionType != nil {
		rule.actionType = *in.ActionType
	}
	if in.Value != nil {
		rule.value = *in.Value
	}
	if in.Scope != nil {
		rule.scope = *in.Scope
	}
	if rule.actionType == domain.PromotionActionPercentage &&
		rule.value.GreaterThan(decimal.NewFromInt(100)) {
		return rule, fmt.Errorf("%w: a percentage discount cannot exceed 100",
			domain.ErrInvalidInput)
	}
	rule.items = in.ItemIDs
	if rule.scope != domain.DiscountScopeTotal && len(rule.items) == 0 {
		ids, listErr := s.discounts.ListItemIDs(ctx, q, accountID, existing.ID)
		if listErr != nil {
			return rule, listErr
		}
		rule.items = ids
	}
	if err := validateDiscountScope(rule.scope, len(rule.items)); err != nil {
		return rule, err
	}
	items, listErr := s.quotes.ListItems(ctx, q, accountID, versionID)
	if listErr != nil {
		return rule, listErr
	}
	base, baseErr := scopeBaseForItems(items, rule.scope, rule.items)
	if baseErr != nil {
		return rule, baseErr
	}
	rule.amount = ruleAmount(base, rule.actionType, rule.value)
	if rule.actionType == domain.PromotionActionFixedAmount && rule.amount.GreaterThan(base) {
		return rule, fmt.Errorf("%w: the discount cannot exceed the subtotal it covers",
			domain.ErrInvalidInput)
	}
	return rule, nil
}

// scopeBaseForItems validates the covered lines and returns the subtotal the discount acts
// on: the whole version for TOTAL, the covered items otherwise.
func scopeBaseForItems(items []domain.QuoteItem, scope domain.DiscountScope, itemIDs []uuid.UUID) (decimal.Decimal, error) {
	if scope == domain.DiscountScopeTotal {
		return sumItemSubtotals(items), nil
	}
	ids := make(map[uuid.UUID]struct{}, len(items))
	subtotals := make(map[uuid.UUID]decimal.Decimal, len(items))
	for _, item := range items {
		ids[item.ID] = struct{}{}
		if item.Subtotal.Valid {
			subtotals[item.ID] = item.Subtotal.Decimal
		}
	}
	base := decimal.Zero
	for _, id := range itemIDs {
		if _, ok := ids[id]; !ok {
			return decimal.Zero, fmt.Errorf("%w: item %s does not belong to this quote",
				domain.ErrInvalidInput, id)
		}
		base = base.Add(subtotals[id])
	}
	return base, nil
}

// ruleAmount turns a typed rule over a base into money: the typed amount itself, or the
// base percentage rounded to the money scale.
func ruleAmount(base decimal.Decimal, actionType domain.PromotionActionType, value decimal.Decimal) decimal.Decimal {
	if actionType == domain.PromotionActionPercentage {
		return base.Mul(value).Div(decimal.NewFromInt(100)).Round(domain.MoneyScale)
	}
	return value.Round(domain.MoneyScale)
}

// conditionTypeFor derives the condition a manual discount's scope implies.
func conditionTypeFor(scope domain.DiscountScope) *domain.PromotionConditionType {
	switch scope {
	case domain.DiscountScopeTotal:
		condition := domain.PromotionConditionOnTotal
		return &condition
	case domain.DiscountScopeItem:
		condition := domain.PromotionConditionPerItem
		return &condition
	default:
		condition := domain.PromotionConditionItemSet
		return &condition
	}
}

// recalculateVersionTotal sweeps a version's discounts and persists the total that follows. Called
// after any item, price, or discount mutation.
func (s *RFQService) recalculateVersionTotal(
	ctx context.Context, q repository.Querier, tenant domain.Tenant, versionID uuid.UUID,
) error {
	items, err := s.quotes.ListItems(ctx, q, tenant.AccountID, versionID)
	if err != nil {
		return err
	}
	total := sumItemSubtotals(items).Round(domain.MoneyScale)
	if s.discounts != nil {
		sweep := discountSweep{discounts: s.discounts, promotions: s.promotions, now: s.now}
		total, err = sweep.settle(ctx, q, tenant.AccountID, tenant.BranchID, versionID, items)
		if err != nil {
			return err
		}
	}
	_, err = s.quotes.UpdateVersionTotal(ctx, q, tenant.AccountID, versionID, total)
	return err
}
