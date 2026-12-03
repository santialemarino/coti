package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

func (f *fakeClientProfiles) CanDelete(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

type fakeClientProfiles struct {
	requestContact    domain.ClientContactHints
	clients           map[uuid.UUID]domain.Client
	matches           []domain.Client
	created           *domain.NewClient
	findPhone         *string
	findEmail         *string
	summaries         []domain.ClientSummary
	acceptedSales     []domain.ClientSale
	registered        bool
	namePending       bool
	registeredIDs     map[uuid.UUID]bool
	registrationReads int
	registrationIDs   []uuid.UUID
	registrationErr   error
	matched           []contactMatch
}

type contactMatch struct {
	source uuid.UUID
	kind   domain.ChannelType
	value  string
}

func (f *fakeClientProfiles) IsNamePending(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return f.namePending, nil
}

func (f *fakeClientProfiles) RegisteredIDs(_ context.Context, _ repository.Querier, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	f.registrationReads++
	f.registrationIDs = append([]uuid.UUID(nil), ids...)
	return f.registeredIDs, f.registrationErr
}

func (f *fakeClientProfiles) IsRegistered(context.Context, repository.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return f.registered, nil
}

func (f *fakeClientProfiles) CreateMatchObservations(_ context.Context, _ repository.Querier, _, _, source uuid.UUID, kind domain.ChannelType, value, _ string) error {
	f.matched = append(f.matched, contactMatch{source, kind, value})
	return nil
}

func (f *fakeClientProfiles) GetRequestContact(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (*domain.ClientContactHints, error) {
	return &f.requestContact, nil
}
func (f *fakeClientProfiles) FindByTaxID(context.Context, repository.Querier, uuid.UUID, string) ([]domain.Client, error) {
	return f.matches, nil
}

func (f *fakeClientProfiles) SetMissingTaxID(_ context.Context, _ repository.Querier, _ uuid.UUID, id uuid.UUID, taxID string) error {
	client := f.clients[id]
	client.TaxID = &taxID
	f.clients[id] = client
	return nil
}

func (f *fakeClientProfiles) ListSummaries(
	context.Context, repository.Querier, domain.Tenant,
) ([]domain.ClientSummary, error) {
	return f.summaries, nil
}

func (f *fakeClientProfiles) GetByID(_ context.Context, _ repository.Querier, _ uuid.UUID,
	clientID uuid.UUID) (*domain.Client, error) {
	client, ok := f.clients[clientID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &client, nil
}

func (f *fakeClientProfiles) GetSurvivor(_ context.Context, _ repository.Querier, _ uuid.UUID,
	clientID uuid.UUID) (uuid.UUID, error) {
	if _, ok := f.clients[clientID]; !ok {
		return uuid.Nil, domain.ErrNotFound
	}
	return clientID, nil
}

func (f *fakeClientProfiles) LockNewClientContacts(context.Context, repository.Querier, uuid.UUID, domain.NewClient) error {
	return nil
}

func (f *fakeClientProfiles) DestinationsBelongToAnotherClient(context.Context, repository.Querier, uuid.UUID, *uuid.UUID, []string, []string) (bool, error) {
	return false, nil
}

func (f *fakeClientProfiles) Delete(context.Context, repository.Querier, uuid.UUID, uuid.UUID) error {
	return nil
}

func (f *fakeClientProfiles) FindByContacts(_ context.Context, _ repository.Querier,
	_ uuid.UUID, phone, email *string) ([]domain.Client, error) {
	f.findPhone, f.findEmail = phone, email
	return f.matches, nil
}

func (f *fakeClientProfiles) GetActivity(context.Context, repository.Querier, domain.Tenant, uuid.UUID) (domain.ClientActivity, error) {
	return domain.ClientActivity{}, nil
}

func (f *fakeClientProfiles) UpdateNotes(context.Context, repository.Querier, uuid.UUID, uuid.UUID, *string) (*domain.Client, error) {
	panic("unexpected update")
}

func (f *fakeClientProfiles) ListAcceptedSales(
	context.Context, repository.Querier, domain.Tenant, uuid.UUID, domain.ARCAEnvironment,
) ([]domain.ClientSale, error) {
	return f.acceptedSales, nil
}

func (f *fakeClientProfiles) Create(_ context.Context, _ repository.Querier, accountID uuid.UUID,
	in domain.NewClient) (*domain.Client, error) {
	f.created = &in
	client := domain.Client{ID: uuid.New(), AccountID: accountID, Name: in.Name, Phone: in.Phone,
		Email: in.Email, OriginChannel: in.OriginChannel}
	return &client, nil
}

type fakeClientTags struct {
	available  []domain.ClientTag
	byClient   map[uuid.UUID][]domain.ClientTag
	selected   []domain.ClientTag
	created    string
	replacedID uuid.UUID
	replaced   []uuid.UUID
}

func (f *fakeClientTags) List(
	context.Context, repository.Querier, uuid.UUID,
) ([]domain.ClientTag, error) {
	return f.available, nil
}

func (f *fakeClientTags) ListAutomaticByClientIDs(
	_ context.Context, _ repository.Querier, _ domain.Tenant, _ []uuid.UUID,
) (map[uuid.UUID]domain.AutomaticClientTags, error) {
	return nil, nil
}

func (f *fakeClientTags) ListRules(context.Context, repository.Querier, uuid.UUID) ([]domain.ClientTagRule, error) {
	return nil, nil
}

func (f *fakeClientTags) UpdateRule(context.Context, repository.Querier, uuid.UUID, domain.ClientTagRule) error {
	return nil
}

func (f *fakeClientTags) SetExclusion(context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID, bool) error {
	return nil
}

func (f *fakeClientTags) ListByClientIDs(_ context.Context, _ repository.Querier, _ uuid.UUID,
	clientIDs []uuid.UUID) (map[uuid.UUID][]domain.ClientTag, error) {
	result := make(map[uuid.UUID][]domain.ClientTag, len(clientIDs))
	for _, id := range clientIDs {
		result[id] = f.byClient[id]
	}
	return result, nil
}

func (f *fakeClientTags) GetByIDs(
	context.Context, repository.Querier, uuid.UUID, []uuid.UUID,
) ([]domain.ClientTag, error) {
	return f.selected, nil
}

func (f *fakeClientTags) Create(_ context.Context, _ repository.Querier, accountID uuid.UUID,
	name string) (*domain.ClientTag, error) {
	f.created = name
	return &domain.ClientTag{ID: uuid.New(), AccountID: accountID, Name: name}, nil
}

func (f *fakeClientTags) ReplaceClientTags(_ context.Context, _ repository.Querier, _ uuid.UUID,
	clientID uuid.UUID, tagIDs []uuid.UUID) error {
	f.replacedID = clientID
	f.replaced = append([]uuid.UUID(nil), tagIDs...)
	return nil
}

type fakeClientQuotes struct {
	quote     *domain.Quote
	setClient *uuid.UUID
}

func (f *fakeClientQuotes) GetByID(context.Context, repository.Querier, uuid.UUID, uuid.UUID,
	uuid.UUID) (*domain.Quote, error) {
	if f.quote == nil {
		return nil, domain.ErrNotFound
	}
	return f.quote, nil
}

func (f *fakeClientQuotes) GetByIDForUpdate(context.Context, repository.Querier, uuid.UUID,
	uuid.UUID, uuid.UUID) (*domain.Quote, error) {
	if f.quote == nil {
		return nil, domain.ErrNotFound
	}
	return f.quote, nil
}

func (f *fakeClientQuotes) SetClient(_ context.Context, _ repository.Querier, _, _, _ uuid.UUID,
	clientID uuid.UUID) error {
	f.setClient = &clientID
	return nil
}

type fakeClientRFQs struct {
	setClient *uuid.UUID
}

func (f *fakeClientRFQs) SetClient(_ context.Context, _ repository.Querier, _, _, _ uuid.UUID,
	clientID uuid.UUID) error {
	f.setClient = &clientID
	return nil
}

type fakeClientSends struct {
	sends []domain.QuoteSend
}

func (f *fakeClientSends) ListByQuote(
	context.Context, repository.Querier, uuid.UUID, uuid.UUID, uuid.UUID,
) ([]domain.QuoteSend, error) {
	return f.sends, nil
}

type clientServiceHarness struct {
	service *ClientService
	clients *fakeClientProfiles
	tags    *fakeClientTags
	quotes  *fakeClientQuotes
	rfqs    *fakeClientRFQs
	sends   *fakeClientSends
}

func newClientServiceHarness() *clientServiceHarness {
	clientID := uuid.New()
	h := &clientServiceHarness{
		clients: &fakeClientProfiles{clients: map[uuid.UUID]domain.Client{
			clientID: {ID: clientID, AccountID: testAccountID},
		}},
		tags: &fakeClientTags{byClient: make(map[uuid.UUID][]domain.ClientTag)},
		quotes: &fakeClientQuotes{quote: &domain.Quote{ID: testQuoteID, AccountID: testAccountID,
			BranchID: testBranchID, RFQID: testRFQID, CurrentStatus: domain.QuoteStatusQuoted}},
		rfqs:  &fakeClientRFQs{},
		sends: &fakeClientSends{},
	}
	h.service = NewClientService(&fakeDB{}, h.clients, h.tags, h.quotes, h.rfqs, h.sends)
	return h
}

func TestClientService_GetQuoteAssociation_SuggestsWithoutWriting(t *testing.T) {
	h := newClientServiceHarness()
	matchID := uuid.New()
	h.clients.matches = []domain.Client{{ID: matchID, AccountID: testAccountID}}
	h.clients.clients[matchID] = h.clients.matches[0]
	h.sends.sends = []domain.QuoteSend{
		{ChannelType: domain.ChannelTypeEmail, Destination: " Compras@Cliente.test "},
		{ChannelType: domain.ChannelTypeWhatsApp, Destination: "+54 9 11 5555-0000"},
	}

	association, err := h.service.GetQuoteAssociation(context.Background(), branchTenant(),
		testQuoteID)
	if err != nil {
		t.Fatalf("GetQuoteAssociation() = %v, want no error", err)
	}
	if association.CurrentClient != nil || len(association.Suggestions) != 1 ||
		association.Suggestions[0].Client.ID != matchID {
		t.Fatalf("association = %#v, want one suggestion and no current client", association)
	}
	if h.clients.findPhone == nil || *h.clients.findPhone != "+5491155550000" {
		t.Errorf("phone match = %v, want normalized E.164", h.clients.findPhone)
	}
	if h.clients.findEmail == nil || *h.clients.findEmail != "compras@cliente.test" {
		t.Errorf("email match = %v, want normalized lowercase address", h.clients.findEmail)
	}
	if h.quotes.setClient != nil || h.rfqs.setClient != nil || h.tags.replacedID != uuid.Nil {
		t.Fatal("reading suggestions changed the quote, RFQ, or client tags")
	}
}

func TestClientService_AssociateQuote_UpdatesBothRecordsAndTags(t *testing.T) {
	h := newClientServiceHarness()
	clientID := uuid.New()
	tagID := uuid.New()
	h.clients.clients[clientID] = domain.Client{ID: clientID, AccountID: testAccountID}
	h.tags.selected = []domain.ClientTag{{ID: tagID, AccountID: testAccountID, Name: "Recurrente"}}

	err := h.service.ConfirmForSend(context.Background(), nil, branchTenant(), *h.quotes.quote,
		&domain.AssociateQuoteClientInput{ClientID: &clientID,
			TagIDs: []uuid.UUID{tagID, tagID}})
	if err != nil {
		t.Fatalf("AssociateQuote() = %v, want no error", err)
	}
	if h.quotes.setClient == nil || *h.quotes.setClient != clientID ||
		h.rfqs.setClient == nil || *h.rfqs.setClient != clientID {
		t.Fatal("association did not update both quote and RFQ")
	}
	if h.tags.replacedID != clientID || len(h.tags.replaced) != 1 || h.tags.replaced[0] != tagID {
		t.Errorf("tag replacement = %v/%v, want %v/[%v]", h.tags.replacedID,
			h.tags.replaced, clientID, tagID)
	}
}

func TestClientService_AssociateQuote_RefusesNonAcceptedQuote(t *testing.T) {
	h := newClientServiceHarness()
	h.quotes.quote.CurrentStatus = domain.QuoteStatusSent
	clientID := uuid.New()
	h.clients.clients[clientID] = domain.Client{ID: clientID, AccountID: testAccountID}

	_, err := h.service.AssociateQuote(context.Background(), branchTenant(), testQuoteID,
		domain.AssociateQuoteClientInput{ClientID: &clientID})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("AssociateQuote() = %v, want ErrConflict", err)
	}
	if h.quotes.setClient != nil || h.rfqs.setClient != nil {
		t.Fatal("a non-accepted quote was associated")
	}
}

func TestClientService_ClientAssociation_RefusesArchivedQuote(t *testing.T) {
	h := newClientServiceHarness()
	archivedAt := time.Now()
	h.quotes.quote.ArchivedAt = &archivedAt

	_, getErr := h.service.GetQuoteAssociation(context.Background(), branchTenant(), testQuoteID)
	if domain.CodeOf(getErr) != domain.CodeQuoteArchived {
		t.Fatalf("GetQuoteAssociation() error = %v, want QUOTE_ARCHIVED", getErr)
	}

	clientID := uuid.New()
	h.clients.clients[clientID] = domain.Client{ID: clientID, AccountID: testAccountID}
	associateErr := h.service.ConfirmForSend(context.Background(), nil, branchTenant(), *h.quotes.quote,
		&domain.AssociateQuoteClientInput{ClientID: &clientID})
	if domain.CodeOf(associateErr) != domain.CodeQuoteArchived {
		t.Fatalf("AssociateQuote() error = %v, want QUOTE_ARCHIVED", associateErr)
	}
	if h.quotes.setClient != nil || h.rfqs.setClient != nil {
		t.Fatal("an archived quote was associated")
	}
}

func TestClientService_AssociateQuote_NormalizesNewProfile(t *testing.T) {
	h := newClientServiceHarness()
	name := "  Obra San Martin  "
	phone := "+54 9 (11) 5555-0000"
	email := " COMPRAS@CLIENTE.TEST "

	err := h.service.ConfirmForSend(context.Background(), nil, branchTenant(), *h.quotes.quote,
		&domain.AssociateQuoteClientInput{New: &domain.NewClient{Name: &name, Phone: &phone,
			Email: &email}})
	if err != nil {
		t.Fatalf("AssociateQuote() = %v, want no error", err)
	}
	if h.clients.created == nil || *h.clients.created.Name != "Obra San Martin" ||
		*h.clients.created.Phone != "+5491155550000" ||
		*h.clients.created.Email != "compras@cliente.test" {
		t.Fatalf("created client = %#v, want normalized profile", h.clients.created)
	}
	if h.clients.created.OriginChannel == nil ||
		*h.clients.created.OriginChannel != domain.ClientOriginWhatsApp {
		t.Errorf("origin = %v, want WHATSAPP", h.clients.created.OriginChannel)
	}
}

func TestClientService_CreateTag_NormalizesReusableName(t *testing.T) {
	h := newClientServiceHarness()

	tag, err := h.service.CreateTag(context.Background(), branchTenant(), "  Obra   grande  ")
	if err != nil {
		t.Fatalf("CreateTag() = %v, want no error", err)
	}
	if h.tags.created != "Obra grande" || tag.Name != "Obra grande" {
		t.Errorf("created tag = %q/%q, want normalized name", h.tags.created, tag.Name)
	}
}

func TestClientService_ConfirmForSend_NewProfileRaisesContactMatches(t *testing.T) {
	h := newClientServiceHarness()
	name, phone, email := "Obra San Martin", "+54 11 5555-0000", "compras@cliente.test"

	err := h.service.ConfirmForSend(context.Background(), nil, branchTenant(), *h.quotes.quote,
		&domain.AssociateQuoteClientInput{New: &domain.NewClient{Name: &name, Phone: &phone, Email: &email}})
	if err != nil {
		t.Fatalf("ConfirmForSend() = %v, want no error", err)
	}
	source := *h.quotes.setClient
	want := []contactMatch{{source, domain.ChannelTypeWhatsApp, "+5491155550000"}, {source, domain.ChannelTypeEmail, email}}
	if len(h.clients.matched) != len(want) || h.clients.matched[0] != want[0] || h.clients.matched[1] != want[1] {
		t.Fatalf("matches = %v, want %v", h.clients.matched, want)
	}
}

// Decision 92: a send no longer needs a name; an unnamed profile takes the request's profile name,
// then the number, then the email.
func TestClientService_ConfirmForSend_NamesAnUnnamedProfileFromWhatTheRequestCarried(t *testing.T) {
	profileName, phone, email := "Juan Obra", "+54 11 5555-0000", "compras@cliente.test"
	for _, tc := range []struct {
		label        string
		requestName  *string
		phone, email *string
		want         *string
	}{
		{"profile name", &profileName, &phone, &email, &profileName},
		{"phone", nil, &phone, &email, ptr("+5491155550000")},
		{"email", nil, nil, &email, &email},
	} {
		t.Run(tc.label, func(t *testing.T) {
			h := newClientServiceHarness()
			h.clients.requestContact = domain.ClientContactHints{Name: tc.requestName}
			err := h.service.ConfirmForSend(context.Background(), nil, branchTenant(), *h.quotes.quote,
				&domain.AssociateQuoteClientInput{New: &domain.NewClient{Phone: tc.phone, Email: tc.email}})
			if err != nil {
				t.Fatalf("ConfirmForSend() = %v, want no error", err)
			}
			if h.clients.created == nil || h.clients.created.Name == nil || *h.clients.created.Name != *tc.want {
				t.Fatalf("created profile = %+v, want name %q", h.clients.created, *tc.want)
			}
		})
	}
}

func TestClientService_ValidateForSend_AcceptsAnUnnamedProfileWithAContact(t *testing.T) {
	h := newClientServiceHarness()
	clientID := uuid.New()
	phone := "+5491155550000"
	h.clients.clients[clientID] = domain.Client{ID: clientID, AccountID: testAccountID, Phone: &phone}
	h.quotes.quote.ClientID = &clientID

	if err := h.service.ValidateForSend(context.Background(), nil, branchTenant(), *h.quotes.quote, nil); err != nil {
		t.Fatalf("ValidateForSend() = %v, want no error for a profile without a name", err)
	}
}

func TestClientService_ConfirmForSend_ExistingProfileRaisesNoMatches(t *testing.T) {
	h := newClientServiceHarness()
	clientID := uuid.New()
	h.clients.clients[clientID] = domain.Client{ID: clientID, AccountID: testAccountID}

	if err := h.service.ConfirmForSend(context.Background(), nil, branchTenant(), *h.quotes.quote,
		&domain.AssociateQuoteClientInput{ClientID: &clientID}); err != nil {
		t.Fatalf("ConfirmForSend() = %v, want no error", err)
	}
	if len(h.clients.matched) != 0 {
		t.Fatalf("selecting an existing profile raised matches %v", h.clients.matched)
	}
}

func TestClientService_GetClient_ReportsCustomerAccount(t *testing.T) {
	for _, registered := range []bool{false, true} {
		h := newClientServiceHarness()
		clientID := uuid.New()
		cuit := "20123456786"
		h.clients.clients[clientID] = domain.Client{ID: clientID, AccountID: testAccountID, TaxID: &cuit}
		h.clients.registered = registered

		profile, err := h.service.GetClient(context.Background(), branchTenant(), clientID)
		if err != nil {
			t.Fatalf("GetClient() = %v, want no error", err)
		}
		if profile.Registered != registered {
			t.Fatalf("a CUIT profile with account=%v reads registered=%v", registered, profile.Registered)
		}
	}
}

func TestClientService_GetQuoteAssociation_RegistrationIsBatched(t *testing.T) {
	h := newClientServiceHarness()
	currentID, candidateID := uuid.New(), uuid.New()
	h.clients.clients[currentID] = domain.Client{ID: currentID, AccountID: testAccountID}
	h.quotes.quote.ClientID = &currentID
	h.clients.matches = []domain.Client{{ID: currentID, AccountID: testAccountID}, {ID: candidateID, AccountID: testAccountID}}
	h.clients.registeredIDs = map[uuid.UUID]bool{currentID: true, candidateID: false}
	association, err := h.service.GetQuoteAssociation(context.Background(), branchTenant(), testQuoteID)
	if err != nil {
		t.Fatal(err)
	}
	if association.CurrentClient == nil || !association.CurrentClient.Registered || len(association.Suggestions) != 1 || association.Suggestions[0].Registered {
		t.Fatalf("registration flags = %#v", association)
	}
	if h.clients.registrationReads != 1 || len(h.clients.registrationIDs) != 2 {
		t.Fatalf("registration reads = %d, ids = %v", h.clients.registrationReads, h.clients.registrationIDs)
	}
}

func TestClientService_GetQuoteAssociation_RegistrationFailure(t *testing.T) {
	h := newClientServiceHarness()
	want := errors.New("registration read failed")
	h.clients.matches = []domain.Client{{ID: uuid.New(), AccountID: testAccountID}}
	h.clients.registrationErr = want
	if _, err := h.service.GetQuoteAssociation(context.Background(), branchTenant(), testQuoteID); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestClientService_GetClient_ReportsPendingName(t *testing.T) {
	h := newClientServiceHarness()
	h.clients.namePending = true
	for id := range h.clients.clients {
		profile, err := h.service.GetClient(context.Background(), branchTenant(), id)
		if err != nil || !profile.NamePending {
			t.Fatalf("profile = %#v, error = %v", profile, err)
		}
	}
}
