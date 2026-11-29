package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/delivery/http/middleware"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

type missingQuantityQuoteService struct {
	QuoteService
	tenant  domain.Tenant
	quoteID uuid.UUID
}

func (s *missingQuantityQuoteService) AcceptMaterials(_ context.Context, tenant domain.Tenant, quoteID uuid.UUID) (*domain.PricedQuote, error) {
	s.tenant, s.quoteID = tenant, quoteID
	return nil, domain.WithCode(domain.CodeQuoteItemQuantityMissing,
		fmt.Errorf("%w: 2 lines have no quantity", domain.ErrInvalidInput))
}

func TestQuoteHandler_AcceptMaterials_MissingQuantityAnswers422(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := domain.Tenant{AccountID: uuid.New(), BranchID: uuid.New(), UserID: uuid.New(), Role: domain.UserRoleSeller}
	quoteID := uuid.New()
	service := &missingQuantityQuoteService{}
	handler := NewQuoteHandler(service, nil, nil, decimal.RequireFromString("0.9"))
	router := gin.New()
	router.Use(func(c *gin.Context) { middleware.SetTenant(c, tenant); c.Next() })
	router.POST("/quotes/:quoteId/accept-materials", handler.AcceptMaterials)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/quotes/"+quoteID.String()+"/accept-materials", nil))
	var body dto.ErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusUnprocessableEntity || body.Code != string(domain.CodeQuoteItemQuantityMissing) {
		t.Fatalf("response=%d %s", response.Code, response.Body.String())
	}
	if !equalTenant(service.tenant, tenant) || service.quoteID != quoteID {
		t.Fatal("approval lost the tenant or quote scope")
	}
}
