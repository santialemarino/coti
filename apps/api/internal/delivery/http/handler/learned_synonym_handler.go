package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// LearnedSynonymService proposes synonyms from repeated seller corrections and settles them.
type LearnedSynonymService interface {
	List(ctx context.Context, tenant domain.Tenant) ([]domain.LearnedSynonymSuggestion, error)
	Approve(ctx context.Context, tenant domain.Tenant, memoryID uuid.UUID) (*domain.ProductSynonym, error)
	Dismiss(ctx context.Context, tenant domain.Tenant, memoryID uuid.UUID) error
}

// LearnedSynonymHandler serves «Coti aprendió».
type LearnedSynonymHandler struct {
	synonyms LearnedSynonymService
}

// NewLearnedSynonymHandler builds a LearnedSynonymHandler.
func NewLearnedSynonymHandler(synonyms LearnedSynonymService) *LearnedSynonymHandler {
	return &LearnedSynonymHandler{synonyms: synonyms}
}

// List returns the catalog corrections sellers repeated enough to propose as synonyms.
//
//	@Summary		List «Coti aprendió» suggestions
//	@Description	Returns the account's catalog corrections that sellers made at least QUOTE_CORRECTION_SYNONYM_MIN_SUPPORT times, to an active product, that are neither its name nor already its synonym and that nobody dismissed, the most repeated first. Nothing becomes a synonym until approved.
//	@Tags			products
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	dto.LearnedSynonymSuggestionListResponse
//	@Failure		401	{object}	dto.ErrorResponse
//	@Failure		403	{object}	dto.ErrorResponse
//	@Router			/v1/products/learned-synonyms [get]
func (h *LearnedSynonymHandler) List(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	suggestions, err := h.synonyms.List(c.Request.Context(), tenant)
	if err != nil {
		Respond(c, err)
		return
	}
	items := make([]dto.LearnedSynonymSuggestionResponse, 0, len(suggestions))
	for _, s := range suggestions {
		items = append(items, dto.LearnedSynonymSuggestionResponse{ID: s.MemoryID, Term: s.Term,
			Support: s.Support, ProductID: s.ProductID, ProductCode: s.ProductCode,
			ProductName: s.ProductName, LastSeenAt: s.LastSeenAt})
	}
	c.JSON(http.StatusOK, dto.LearnedSynonymSuggestionListResponse{Items: items})
}

// Approve stores a suggestion as a learned synonym of its product.
//
//	@Summary		Approve a «Coti aprendió» suggestion
//	@Description	Adds the corrected phrase as a LEARNED synonym of its product, recording how many corrections backed it. 404 when it is no longer a suggestion.
//	@Tags			products
//	@Produce		json
//	@Security		BearerAuth
//	@Param			suggestionId	path		string	true	"Suggestion ID"
//	@Success		201				{object}	dto.SynonymResponse
//	@Failure		401				{object}	dto.ErrorResponse
//	@Failure		403				{object}	dto.ErrorResponse
//	@Failure		404				{object}	dto.ErrorResponse
//	@Failure		409				{object}	dto.ErrorResponse	"The product already carries the term"
//	@Router			/v1/products/learned-synonyms/{suggestionId}/approve [post]
func (h *LearnedSynonymHandler) Approve(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	id, ok := pathUUID(c, "suggestionId")
	if !ok {
		return
	}
	synonym, err := h.synonyms.Approve(c.Request.Context(), tenant, id)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, toSynonymResponse(*synonym))
}

// Dismiss keeps a suggestion from being proposed again.
//
//	@Summary		Dismiss a «Coti aprendió» suggestion
//	@Tags			products
//	@Security		BearerAuth
//	@Param			suggestionId	path	string	true	"Suggestion ID"
//	@Success		204
//	@Failure		401	{object}	dto.ErrorResponse
//	@Failure		403	{object}	dto.ErrorResponse
//	@Failure		404	{object}	dto.ErrorResponse
//	@Router			/v1/products/learned-synonyms/{suggestionId}/dismiss [post]
func (h *LearnedSynonymHandler) Dismiss(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	id, ok := pathUUID(c, "suggestionId")
	if !ok {
		return
	}
	if err := h.synonyms.Dismiss(c.Request.Context(), tenant, id); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
