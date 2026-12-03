package services

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

const (
	maxClientNameLength  = 255
	maxClientNotesLength = 512
	maxClientTagLength   = 128
)

type clientProfileRepository interface {
	LockNewClientContacts(context.Context, repository.Querier, uuid.UUID, domain.NewClient) error
	DestinationsBelongToAnotherClient(context.Context, repository.Querier, uuid.UUID, *uuid.UUID, []string, []string) (bool, error)
	Delete(context.Context, repository.Querier, uuid.UUID, uuid.UUID) error
	CanDelete(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (bool, error)
	GetActivity(context.Context, repository.Querier, domain.Tenant, uuid.UUID) (domain.ClientActivity, error)
	UpdateNotes(context.Context, repository.Querier, uuid.UUID, uuid.UUID, *string) (*domain.Client, error)
	GetRequestContact(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (*domain.ClientContactHints, error)
	FindByTaxID(context.Context, repository.Querier, uuid.UUID, string) ([]domain.Client, error)
	IsRegistered(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (bool, error)
	IsNamePending(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (bool, error)
	RegisteredIDs(context.Context, repository.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID]bool, error)
	CreateMatchObservations(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID, domain.ChannelType, string, string) error
	ListSummaries(ctx context.Context, q repository.Querier,
		tenant domain.Tenant) ([]domain.ClientSummary, error)
	GetByID(ctx context.Context, q repository.Querier, accountID,
		clientID uuid.UUID) (*domain.Client, error)
	GetSurvivor(ctx context.Context, q repository.Querier, accountID,
		clientID uuid.UUID) (uuid.UUID, error)
	FindByContacts(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		phone, email *string) ([]domain.Client, error)
	ListAcceptedSales(ctx context.Context, q repository.Querier, tenant domain.Tenant,
		clientID uuid.UUID, env domain.ARCAEnvironment) ([]domain.ClientSale, error)
	Create(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		in domain.NewClient) (*domain.Client, error)
}

type clientTagRepository interface {
	ListAutomaticByClientIDs(context.Context, repository.Querier, domain.Tenant, []uuid.UUID) (map[uuid.UUID]domain.AutomaticClientTags, error)
	ListRules(context.Context, repository.Querier, uuid.UUID) ([]domain.ClientTagRule, error)
	UpdateRule(context.Context, repository.Querier, uuid.UUID, domain.ClientTagRule) error
	SetExclusion(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID, bool) error
	List(ctx context.Context, q repository.Querier,
		accountID uuid.UUID) ([]domain.ClientTag, error)
	ListByClientIDs(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		clientIDs []uuid.UUID) (map[uuid.UUID][]domain.ClientTag, error)
	GetByIDs(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		tagIDs []uuid.UUID) ([]domain.ClientTag, error)
	Create(ctx context.Context, q repository.Querier, accountID uuid.UUID,
		name string) (*domain.ClientTag, error)
	ReplaceClientTags(ctx context.Context, q repository.Querier, accountID,
		clientID uuid.UUID, tagIDs []uuid.UUID) error
}

type clientQuoteRepository interface {
	GetByID(ctx context.Context, q repository.Querier, accountID, branchID,
		quoteID uuid.UUID) (*domain.Quote, error)
	GetByIDForUpdate(ctx context.Context, q repository.Querier, accountID, branchID,
		quoteID uuid.UUID) (*domain.Quote, error)
	SetClient(ctx context.Context, q repository.Querier, accountID, branchID, quoteID,
		clientID uuid.UUID) error
}

type clientRFQRepository interface {
	SetClient(ctx context.Context, q repository.Querier, accountID, branchID, rfqID,
		clientID uuid.UUID) error
}

type clientSendRepository interface {
	ListByQuote(ctx context.Context, q repository.Querier, accountID, branchID,
		quoteID uuid.UUID) ([]domain.QuoteSend, error)
}

type clientContactDirectoryReader interface {
	List(context.Context, repository.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID][]domain.ClientContact, error)
}

// ClientService manages client profiles, tags, and quotation-send associations.
type ClientService struct {
	contacts clientContactDirectoryReader
	db       tenantTxRunner
	clients  clientProfileRepository
	tags     clientTagRepository
	quotes   clientQuoteRepository
	rfqs     clientRFQRepository
	sends    clientSendRepository
	// invoicingEnv is the ARCA environment whose invoices close a sale.
	invoicingEnv domain.ARCAEnvironment
}

// NewClientService builds the client profile use cases.
func NewClientService(
	db tenantTxRunner, clients clientProfileRepository, tags clientTagRepository,
	quotes clientQuoteRepository, rfqs clientRFQRepository, sends clientSendRepository,
) *ClientService {
	return &ClientService{db: db, clients: clients, tags: tags, quotes: quotes, rfqs: rfqs,
		sends: sends}
}

// WithContactDirectory enables batch reads of the client's active delivery destinations.
func (s *ClientService) WithContactDirectory(contacts clientContactDirectoryReader) *ClientService {
	s.contacts = contacts
	return s
}

// WithInvoicingEnvironment sets the ARCA environment whose invoices close a sale.
func (s *ClientService) WithInvoicingEnvironment(env domain.ARCAEnvironment) *ClientService {
	s.invoicingEnv = env
	return s
}

// ListClients returns account profiles with activity constrained to the caller's sales reach.
func (s *ClientService) ListClients(
	ctx context.Context, tenant domain.Tenant,
) ([]domain.ClientSummary, error) {
	var summaries []domain.ClientSummary
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		summaries, err = s.clients.ListSummaries(ctx, q, tenant)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(summaries))
		for i := range summaries {
			ids[i] = summaries[i].ID
		}
		byClient, err := s.tags.ListByClientIDs(ctx, q, tenant.AccountID, ids)
		if err != nil {
			return err
		}
		automatic, err := s.tags.ListAutomaticByClientIDs(ctx, q, tenant, ids)
		if err != nil {
			return err
		}
		if s.contacts != nil {
			contacts, err := s.contacts.List(ctx, q, tenant.AccountID, ids)
			if err != nil {
				return err
			}
			for i := range summaries {
				summaries[i].Contacts = contacts[summaries[i].ID]
			}
		}
		for i := range summaries {
			summaries[i].Tags = nonNilTags(append(byClient[summaries[i].ID], automatic[summaries[i].ID].Applied...))
		}
		return nil
	})
	return summaries, err
}

// GetClient returns one profile and the accepted sales visible to the caller. A merged profile's id
// answers with the profile it was merged into, whose id tells the caller where it now lives.
func (s *ClientService) GetClient(
	ctx context.Context, tenant domain.Tenant, clientID uuid.UUID,
) (*domain.ClientProfile, error) {
	var profile *domain.ClientProfile
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		clientID, err = s.clients.GetSurvivor(ctx, q, tenant.AccountID, clientID)
		if err != nil {
			return err
		}
		client, err := s.clients.GetByID(ctx, q, tenant.AccountID, clientID)
		if err != nil {
			return err
		}
		registered, err := s.clients.IsRegistered(ctx, q, tenant.AccountID, clientID)
		if err != nil {
			return err
		}
		namePending, err := s.clients.IsNamePending(ctx, q, tenant.AccountID, clientID)
		if err != nil {
			return err
		}
		byClient, err := s.tags.ListByClientIDs(ctx, q, tenant.AccountID, []uuid.UUID{clientID})
		if err != nil {
			return err
		}
		automatic, err := s.tags.ListAutomaticByClientIDs(ctx, q, tenant, []uuid.UUID{clientID})
		if err != nil {
			return err
		}
		sales, err := s.clients.ListAcceptedSales(ctx, q, tenant, clientID, s.invoicingEnv)
		if err != nil {
			return err
		}
		activity, err := s.clients.GetActivity(ctx, q, tenant, clientID)
		if err != nil {
			return err
		}
		deletable := false
		if tenant.IsAdmin() && !registered {
			deletable, err = s.clients.CanDelete(ctx, q, tenant.AccountID, clientID)
			if err != nil {
				return err
			}
		}
		profile = &domain.ClientProfile{Deletable: deletable, Activity: activity, Client: *client, Registered: registered, NamePending: namePending, Tags: nonNilTags(append(byClient[clientID], automatic[clientID].Applied...)),
			ExcludedTags: nonNilTags(automatic[clientID].Excluded), Sales: sales}
		return nil
	})
	return profile, err
}

// ListTags returns the account's reusable client tags.
func (s *ClientService) ListTags(
	ctx context.Context, tenant domain.Tenant,
) ([]domain.ClientTag, error) {
	var tags []domain.ClientTag
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		tags, err = s.tags.List(ctx, q, tenant.AccountID)
		return err
	})
	return tags, err
}

// GetQuoteAssociation returns contact-based suggestions without changing the quote or any client.
func (s *ClientService) GetQuoteAssociation(
	ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID,
) (*domain.QuoteClientAssociation, error) {
	if err := requireBranch(tenant, "a client association"); err != nil {
		return nil, err
	}
	var association *domain.QuoteClientAssociation
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		quote, err := s.quotes.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if err != nil {
			return err
		}
		if err := requireUnarchived(*quote); err != nil {
			return err
		}
		sends, err := s.sends.ListByQuote(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if err != nil {
			return err
		}
		hints := contactHints(sends)
		{
			request, readErr := s.clients.GetRequestContact(ctx, q, tenant.AccountID, tenant.BranchID, quote.RFQID)
			if readErr != nil {
				return readErr
			}
			hints.TaxID, hints.Name = request.TaxID, request.Name
			if request.Phone != nil {
				phone := domain.CanonicalPhone(*request.Phone)
				hints.Phone = &phone
			}
			if request.Email != nil {
				hints.Email = request.Email
			}
		}
		var matches []domain.Client
		if hints.TaxID != nil {
			matches, err = s.clients.FindByTaxID(ctx, q, tenant.AccountID, *hints.TaxID)
		} else {
			matches, err = s.clients.FindByContacts(ctx, q, tenant.AccountID, hints.Phone, hints.Email)
		}
		if err != nil {
			return err
		}

		ids := make([]uuid.UUID, 0, len(matches)+1)
		for i := range matches {
			ids = append(ids, matches[i].ID)
		}
		var current *domain.Client
		if quote.ClientID != nil {
			current, err = s.clients.GetByID(ctx, q, tenant.AccountID, *quote.ClientID)
			if err != nil {
				return err
			}
			ids = append(ids, current.ID)
		}
		registered, err := s.clients.RegisteredIDs(ctx, q, tenant.AccountID, uniqueUUIDs(ids))
		if err != nil {
			return err
		}
		byClient, err := s.tags.ListByClientIDs(ctx, q, tenant.AccountID, uniqueUUIDs(ids))
		if err != nil {
			return err
		}
		available, err := s.tags.List(ctx, q, tenant.AccountID)
		if err != nil {
			return err
		}

		if s.contacts != nil {
			contacts, err := s.contacts.List(ctx, q, tenant.AccountID, uniqueUUIDs(ids))
			if err != nil {
				return err
			}
			for i := range matches {
				matches[i].Contacts = contacts[matches[i].ID]
			}
			if current != nil {
				current.Contacts = contacts[current.ID]
			}
		}
		association = &domain.QuoteClientAssociation{ContactHints: hints,
			AvailableTags: nonNilTags(available), Suggestions: make([]domain.ClientMatch, 0)}
		if current != nil {
			association.CurrentClient = &domain.ClientMatch{Client: *current, Registered: registered[current.ID],
				Tags: nonNilTags(byClient[current.ID])}
		}
		for i := range matches {
			if current != nil && matches[i].ID == current.ID {
				continue
			}
			association.Suggestions = append(association.Suggestions, domain.ClientMatch{
				Client: matches[i], Registered: registered[matches[i].ID], Tags: nonNilTags(byClient[matches[i].ID])})
		}
		return nil
	})
	return association, err
}

// CreateTag normalizes and creates one reusable account tag, returning an existing match safely.
func (s *ClientService) CreateTag(
	ctx context.Context, tenant domain.Tenant, name string,
) (*domain.ClientTag, error) {
	name, err := normalizeTagName(name)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(name, "Recurrente") || strings.EqualFold(name, "Abandonador") || strings.EqualFold(name, "Sin compras") {
		return nil, fmt.Errorf("%w: automatic tag name is reserved", domain.ErrInvalidInput)
	}
	var tag *domain.ClientTag
	err = s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var createErr error
		tag, createErr = s.tags.Create(ctx, q, tenant.AccountID, name)
		return createErr
	})
	return tag, err
}

// AssociateQuote refuses the retired standalone association operation.
func (s *ClientService) AssociateQuote(ctx context.Context, tenant domain.Tenant, quoteID uuid.UUID, in domain.AssociateQuoteClientInput) (*domain.ClientMatch, error) {
	if err := requireBranch(tenant, "a client association"); err != nil {
		return nil, err
	}
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		quote, err := s.quotes.GetByID(ctx, q, tenant.AccountID, tenant.BranchID, quoteID)
		if err != nil {
			return err
		}
		if err := requireUnarchived(*quote); err != nil {
			return err
		}
		return fmt.Errorf("%w: confirm the client when sending the quotation", domain.ErrConflict)
	})
	return nil, err
}

// ReplaceClientTags validates account ownership and replaces one profile's tag set.
func (s *ClientService) ReplaceClientTags(
	ctx context.Context, tenant domain.Tenant, clientID uuid.UUID, tagIDs []uuid.UUID,
) ([]domain.ClientTag, error) {
	tagIDs = uniqueUUIDs(tagIDs)
	var selected []domain.ClientTag
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if _, err := s.clients.GetByID(ctx, q, tenant.AccountID, clientID); err != nil {
			return err
		}
		var err error
		selected, err = s.tags.GetByIDs(ctx, q, tenant.AccountID, tagIDs)
		if err != nil {
			return err
		}
		if len(selected) != len(tagIDs) {
			return fmt.Errorf("%w: one or more tags do not belong to the account",
				domain.ErrInvalidInput)
		}
		return s.tags.ReplaceClientTags(ctx, q, tenant.AccountID, clientID, tagIDs)
	})
	return nonNilTags(selected), err
}

// UpdateNotes edits internal notes for a live client, including registered profiles.
func (s *ClientService) UpdateNotes(
	ctx context.Context, tenant domain.Tenant, clientID uuid.UUID, notes string,
) (*domain.Client, error) {
	value, err := normalizeClientNotes(notes)
	if err != nil {
		return nil, err
	}
	var client *domain.Client
	err = s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		client, err = s.clients.UpdateNotes(ctx, q, tenant.AccountID, clientID, value)
		return err
	})
	return client, err
}

// DeleteClient removes an unused profile after an administrator confirms it.
func (s *ClientService) DeleteClient(ctx context.Context, tenant domain.Tenant, clientID uuid.UUID) error {
	if tenant.Role != domain.UserRoleAdmin {
		return domain.ErrForbidden
	}
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if err := s.tags.ReplaceClientTags(ctx, q, tenant.AccountID, clientID, nil); err != nil {
			return err
		}
		return s.clients.Delete(ctx, q, tenant.AccountID, clientID)
	})
}

func normalizeClientNotes(notes string) (*string, error) {
	if !utf8.ValidString(notes) || utf8.RuneCountInString(notes) > maxClientNotesLength {
		return nil, fmt.Errorf("%w: client notes exceed %d characters or contain invalid UTF-8", domain.ErrInvalidInput, maxClientNotesLength)
	}
	if strings.ContainsFunc(notes, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		return nil, fmt.Errorf("%w: client notes contain a control character", domain.ErrInvalidInput)
	}
	return normalizedOptional(&notes), nil
}

func normalizeNewClient(client *domain.NewClient) error {
	client.Name = normalizedOptional(client.Name)
	client.Phone = normalizedOptional(client.Phone)
	client.Email = normalizedOptional(client.Email)
	if client.Phone == nil && client.Email == nil {
		return fmt.Errorf("%w: a client needs at least one contact", domain.ErrInvalidInput)
	}
	if client.Name != nil && utf8.RuneCountInString(*client.Name) > maxClientNameLength {
		return fmt.Errorf("%w: client name exceeds %d characters", domain.ErrInvalidInput,
			maxClientNameLength)
	}
	if client.Phone != nil {
		phone := domain.CanonicalPhone(*client.Phone)
		if !e164PhonePattern.MatchString(phone) {
			return fmt.Errorf("%w: client phone must use E.164 format", domain.ErrInvalidInput)
		}
		client.Phone = &phone
	}
	if client.Email != nil {
		email := domain.NormalizeEmail(*client.Email)
		parsed, err := mail.ParseAddress(email)
		if err != nil || parsed.Address != email {
			return fmt.Errorf("%w: client email is invalid", domain.ErrInvalidInput)
		}
		client.Email = &email
	}
	if client.OriginChannel == nil {
		switch {
		case client.Phone != nil:
			origin := domain.ClientOriginWhatsApp
			client.OriginChannel = &origin
		case client.Email != nil:
			origin := domain.ClientOriginEmail
			client.OriginChannel = &origin
		}
	}
	return nil
}

func normalizeTagName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > maxClientTagLength {
		return "", fmt.Errorf("%w: tag name must have 1 to %d characters",
			domain.ErrInvalidInput, maxClientTagLength)
	}
	return name, nil
}

func contactHints(sends []domain.QuoteSend) domain.ClientContactHints {
	var hints domain.ClientContactHints
	for i := range sends {
		destination := strings.TrimSpace(sends[i].Destination)
		if destination == "" {
			continue
		}
		switch sends[i].ChannelType {
		case domain.ChannelTypeWhatsApp:
			if hints.Phone == nil {
				phone := domain.CanonicalPhone(destination)
				hints.Phone = &phone
			}
		case domain.ChannelTypeEmail:
			if hints.Email == nil {
				email := domain.NormalizeEmail(destination)
				hints.Email = &email
			}
		}
	}
	return hints
}

func normalizedOptional(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func uniqueUUIDs(values []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(values))
	unique := make([]uuid.UUID, 0, len(values))
	for _, value := range values {
		if value == uuid.Nil {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}

func nonNilTags(tags []domain.ClientTag) []domain.ClientTag {
	if tags == nil {
		return []domain.ClientTag{}
	}
	return tags
}
