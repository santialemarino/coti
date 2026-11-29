package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// AlternativeSuggestionService proposes catalog alternatives and stores the approved ones.
type AlternativeSuggestionService interface {
	Suggest(ctx context.Context, tenant domain.Tenant, after *uuid.UUID) (*domain.AlternativeSuggestionPage, error)
	Approve(ctx context.Context, tenant domain.Tenant, approvals []domain.AlternativeSuggestionApproval) (*domain.AlternativeSuggestionApprovalResult, error)
}

// AlternativeSuggestionHandler serves the catalog's alternative suggestions.
type AlternativeSuggestionHandler struct {
	suggestions AlternativeSuggestionService
}

// NewAlternativeSuggestionHandler builds an AlternativeSuggestionHandler.
func NewAlternativeSuggestionHandler(suggestions AlternativeSuggestionService) *AlternativeSuggestionHandler {
	return &AlternativeSuggestionHandler{suggestions: suggestions}
}

// List reviews the next products without an ECONOMY or PREMIUM alternative and suggests one.
//
//	@Summary		Suggest catalog alternatives
//	@Description	Reviews the next batch of products, by name after the given one, that have an empty ECONOMY or PREMIUM slot. Candidates share the product's family, subgroup and unit, cost strictly less (economy) or more (premium) at the selected branch, and are the nearest by meaning; the language model keeps only those of the same kind of product. Nothing is stored. 503 NOT_CONFIGURED when suggestions are off.
//	@Tags			products
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string	true	"Active branch"
//	@Param			after		query		string	false	"Last product of the previous page"
//	@Success		200			{object}	dto.AlternativeSuggestionPageResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		403			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Failure		503			{object}	dto.ErrorResponse	"Suggestions are off or the language model is unavailable"
//	@Router			/v1/products/alternative-suggestions [get]
func (h *AlternativeSuggestionHandler) List(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	var query dto.AlternativeSuggestionsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		RespondBindError(c, err)
		return
	}
	var after *uuid.UUID
	if query.After != "" {
		parsed := uuid.MustParse(query.After)
		after = &parsed
	}
	page, err := h.suggestions.Suggest(c.Request.Context(), tenant, after)
	if err != nil {
		Respond(c, err)
		return
	}
	items := make([]dto.AlternativeSuggestionResponse, 0, len(page.Suggestions))
	for _, suggestion := range page.Suggestions {
		items = append(items, dto.AlternativeSuggestionResponse{
			Product: toSuggestedProductResponse(suggestion.Product),
			Economy: toOptionalSuggestedProduct(suggestion.Economy),
			Premium: toOptionalSuggestedProduct(suggestion.Premium),
		})
	}
	c.JSON(http.StatusOK, dto.AlternativeSuggestionPageResponse{Items: items, Reviewed: page.Reviewed,
		NextAfter: page.NextAfter})
}

// Approve stores the approved suggestions as the products' ECONOMY or PREMIUM alternatives.
//
//	@Summary		Approve catalog alternative suggestions
//	@Description	Stores each approved suggestion in one transaction. One whose slot was filled meanwhile, whose products are already linked, or that no longer meets the alternative rule at the selected branch's prices is skipped and listed, never forced.
//	@Tags			products
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			X-Branch-Id	header		string										true	"Active branch"
//	@Param			body		body		dto.ApproveAlternativeSuggestionsRequest	true	"Approved suggestions"
//	@Success		200			{object}	dto.ApproveAlternativeSuggestionsResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		403			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse	"No active branch"
//	@Router			/v1/products/alternative-suggestions/approve [post]
func (h *AlternativeSuggestionHandler) Approve(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	var body dto.ApproveAlternativeSuggestionsRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}
	approvals := make([]domain.AlternativeSuggestionApproval, len(body.Items))
	for i, item := range body.Items {
		approvals[i] = domain.AlternativeSuggestionApproval{ProductID: item.ProductID,
			Type: domain.ProductAlternativeType(item.Type), AlternativeID: item.AlternativeID}
	}
	result, err := h.suggestions.Approve(c.Request.Context(), tenant, approvals)
	if err != nil {
		Respond(c, err)
		return
	}
	skipped := make([]dto.AlternativeSuggestionApprovalRequest, 0, len(result.Skipped))
	for _, item := range result.Skipped {
		skipped = append(skipped, dto.AlternativeSuggestionApprovalRequest{ProductID: item.ProductID,
			Type: string(item.Type), AlternativeID: item.AlternativeID})
	}
	c.JSON(http.StatusOK, dto.ApproveAlternativeSuggestionsResponse{Approved: result.Approved,
		Skipped: skipped})
}

func toSuggestedProductResponse(product domain.SuggestedProduct) dto.SuggestedProductResponse {
	return dto.SuggestedProductResponse{ID: product.ID, Code: product.Code, Name: product.Name,
		Unit: product.Unit, Price: product.Price.StringFixed(2), Currency: product.Currency}
}

func toOptionalSuggestedProduct(product *domain.SuggestedProduct) *dto.SuggestedProductResponse {
	if product == nil {
		return nil
	}
	response := toSuggestedProductResponse(*product)
	return &response
}
