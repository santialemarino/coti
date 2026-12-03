package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/middleware"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

type captureQuoteDelivery struct {
	input    domain.QuoteDeliveryInput
	mode     domain.QuoteDeliveryMode
	clientID *uuid.UUID
	viewed   []string
}

func (s *captureQuoteDelivery) Send(_ context.Context, _ domain.Tenant, quoteID uuid.UUID,
	input domain.QuoteDeliveryInput) (*domain.QuoteDeliveryResult, error) {
	s.input = input
	return &domain.QuoteDeliveryResult{QuoteID: quoteID}, nil
}

func (s *captureQuoteDelivery) Preset(_ context.Context, _ domain.Tenant, _ uuid.UUID,
	mode domain.QuoteDeliveryMode, clientID *uuid.UUID) (*domain.QuoteDeliveryPreset, error) {
	s.mode, s.clientID = mode, clientID
	return &domain.QuoteDeliveryPreset{Source: domain.QuoteDeliveryPresetVersion,
		Phones: []string{"+5491100000000"}, Emails: []string{}, UsedPhones: []string{"+5491100000000"},
		UsedEmails: []string{}}, nil
}

func (*captureQuoteDelivery) ResolvePublic(context.Context, string) (*domain.PublicQuoteRepresentation, error) {
	return nil, nil
}

func (c *captureQuoteDelivery) MarkViewed(_ context.Context, token string) error {
	c.viewed = append(c.viewed, token)
	return nil
}

func (*captureQuoteDelivery) PreviewPublic(context.Context, string,
	[]domain.ClientAlternativeSelection) (*domain.PublicQuoteSelectionPreview, error) {
	return nil, nil
}

func (*captureQuoteDelivery) RespondPublic(context.Context, string,
	domain.ClientActionInput) (*domain.PublicQuoteActionResult, error) {
	return nil, nil
}

func TestQuoteHandler_SendAcceptsEmailWithoutPhone(t *testing.T) {
	service := &captureQuoteDelivery{}
	handler := NewQuoteHandler(nil, service, nil, decimal.Zero)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	quoteID := uuid.New()
	key := uuid.New()
	version := uuid.New()
	c.Params = gin.Params{{Key: "quoteId", Value: quoteID.String()}}
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/quotes/"+quoteID.String()+"/sends",
		strings.NewReader(`{"version_id":"`+version.String()+`","email_delivery":{"address":"client@example.com"}}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Idempotency-Key", key.String())
	c.Request.Header.Set("If-Match", `"42"`)
	middleware.SetTenant(c, domain.Tenant{AccountID: uuid.New(), BranchID: uuid.New(), UserID: uuid.New()})

	handler.Send(c)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", recorder.Code, recorder.Body)
	}
	if service.input.Phone != "" || service.input.Email == nil ||
		*service.input.Email != "client@example.com" || service.input.IdempotencyKey != key ||
		service.input.Review.Revision == nil || *service.input.Review.Revision != 42 ||
		service.input.Review.VersionID == nil || *service.input.Review.VersionID != version {
		t.Errorf("input = %+v, want only email and the idempotency key", service.input)
	}
}

func TestQuoteHandler_MarkViewedAnswersNoContent(t *testing.T) {
	service := &captureQuoteDelivery{}
	handler := NewQuoteHandler(nil, service, nil, decimal.Zero)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Params = gin.Params{{Key: "token", Value: "tok-1"}}
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/customer/quote-sends/tok-1/viewed", nil)

	handler.MarkViewed(c)
	c.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusNoContent || len(service.viewed) != 1 || service.viewed[0] != "tok-1" {
		t.Errorf("status %d, viewed %v; want 204 and the token recorded", recorder.Code, service.viewed)
	}
}
