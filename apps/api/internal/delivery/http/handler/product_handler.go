package handler

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/delivery/http/dto"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// ProductService is the catalog surface the handler needs.
type ProductService interface {
	ListProducts(ctx context.Context, tenant domain.Tenant, filter domain.ProductFilter) (domain.ProductPage, error)
	GetProduct(ctx context.Context, tenant domain.Tenant, id uuid.UUID) (*domain.Product, error)
	CreateProduct(ctx context.Context, tenant domain.Tenant, in domain.NewProduct) (*domain.Product, error)
	UpdateProduct(ctx context.Context, tenant domain.Tenant, id uuid.UUID, in domain.ProductUpdate) (*domain.Product, error)
	DeleteProduct(ctx context.Context, tenant domain.Tenant, id uuid.UUID) error
	UploadImage(ctx context.Context, tenant domain.Tenant, productID uuid.UUID, file domain.ProductImageUpload) (*domain.Product, error)
	DownloadImage(ctx context.Context, accountID, productID, imageID uuid.UUID) (*domain.StoredObject, error)
	ListSynonyms(ctx context.Context, tenant domain.Tenant, productID uuid.UUID) ([]domain.ProductSynonym, error)
	AddSynonym(ctx context.Context, tenant domain.Tenant, productID uuid.UUID, term string, source domain.SynonymSource) (*domain.ProductSynonym, error)
	RemoveSynonym(ctx context.Context, tenant domain.Tenant, productID, synonymID uuid.UUID) error
	ListAlternatives(ctx context.Context, tenant domain.Tenant, productID uuid.UUID, direction domain.AlternativeDirection) ([]domain.ProductAlternativeView, error)
	AddAlternative(ctx context.Context, tenant domain.Tenant, baseProductID, alternativeProductID uuid.UUID, alternativeType domain.ProductAlternativeType) (*domain.ProductAlternative, error)
	SetRecommendation(ctx context.Context, tenant domain.Tenant, baseProductID, alternativeProductID uuid.UUID, alternativeType domain.ProductAlternativeType) (*domain.ProductAlternative, error)
	RemoveAlternative(ctx context.Context, tenant domain.Tenant, productID, alternativeID uuid.UUID) error
}

// ProductHandler serves the account-level catalog: products, synonyms, and alternatives.
type ProductHandler struct {
	products      ProductService
	maxImageBytes int64
}

// NewProductHandler builds a ProductHandler.
func NewProductHandler(products ProductService, maxImageBytes int64) *ProductHandler {
	return &ProductHandler{products: products, maxImageBytes: maxImageBytes}
}

// GetImage streams one public product image.
//
//	@Summary		Get a product image
//	@Description	Serves one product image by its public, unguessable identifier.
//	@Tags			catalog
//	@Produce		png
//	@Param			accountId	path		string	true	"Account id"
//	@Param			productId	path		string	true	"Product id"
//	@Param			imageId		path		string	true	"Image id"
//	@Success		200			{file}		binary
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Router			/v1/public/product-images/{accountId}/{productId}/{imageId} [get]
func (h *ProductHandler) GetImage(c *gin.Context) {
	accountID, ok := pathUUID(c, "accountId")
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}
	imageID, ok := pathUUID(c, "imageId")
	if !ok {
		return
	}
	image, err := h.products.DownloadImage(c.Request.Context(), accountID, productID, imageID)
	if err != nil {
		Respond(c, err)
		return
	}
	defer image.Body.Close()

	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", "inline")
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.DataFromReader(http.StatusOK, image.Size, image.ContentType, image.Body, nil)
}

// List returns one page of the account's catalog.
//
//	@Summary		List products
//	@Description	Ordered by name. Soft-deleted items are hidden unless include_inactive is set.
//	@Tags			catalog
//	@Produce		json
//	@Security		BearerAuth
//	@Param			search				query		string	false	"Case-insensitive match on canonical name or code"
//	@Param			family_id			query		string	false	"Exact family id"
//	@Param			subgroup_id		query		string	false	"Exact subgroup id"
//	@Param			include_inactive	query		boolean	false	"Include deactivated items"
//	@Param			limit				query		integer	false	"Page size; defaults to CATALOG_DEFAULT_PAGE_SIZE and is capped at CATALOG_MAX_PAGE_SIZE"
//	@Param			offset				query		integer	false	"Rows to skip"
//	@Success		200					{object}	dto.ProductListResponse
//	@Failure		400					{object}	dto.ErrorResponse
//	@Failure		401					{object}	dto.ErrorResponse
//	@Router			/v1/products [get]
func (h *ProductHandler) List(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}

	var query dto.ListProductsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		RespondBindError(c, err)
		return
	}

	page, err := h.products.ListProducts(c.Request.Context(), tenant, domain.ProductFilter{
		Search:          query.Search,
		FamilyID:        query.FamilyID,
		SubgroupID:      query.SubgroupID,
		IncludeInactive: query.IncludeInactive,
		Limit:           query.Limit,
		Offset:          query.Offset,
	})
	if err != nil {
		Respond(c, err)
		return
	}

	items := make([]dto.ProductResponse, 0, len(page.Items))
	for _, p := range page.Items {
		items = append(items, toProductResponse(p))
	}
	c.JSON(http.StatusOK, dto.ProductListResponse{
		Items:  items,
		Total:  page.Total,
		Limit:  page.Limit,
		Offset: page.Offset,
	})
}

// Get returns one catalog item.
//
//	@Summary	Get a product
//	@Tags		catalog
//	@Produce	json
//	@Security	BearerAuth
//	@Param		productId	path		string	true	"Product id"
//	@Success	200			{object}	dto.ProductResponse
//	@Failure	400			{object}	dto.ErrorResponse
//	@Failure	401			{object}	dto.ErrorResponse
//	@Failure	404			{object}	dto.ErrorResponse
//	@Router		/v1/products/{productId} [get]
func (h *ProductHandler) Get(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	product, err := h.products.GetProduct(c.Request.Context(), tenant, productID)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toProductResponse(*product))
}

// Create adds a catalog item to the account.
//
//	@Summary		Create a product
//	@Description	Makes the product available at every active branch and, when price is sent, prices it at each of them.
//	@Tags			catalog
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			body	body		dto.CreateProductRequest	true	"Product to create"
//	@Success		201		{object}	dto.ProductResponse
//	@Failure		400		{object}	dto.ErrorResponse
//	@Failure		401		{object}	dto.ErrorResponse
//	@Failure		409		{object}	dto.ErrorResponse	"The account already has a product with that code"
//	@Failure		422		{object}	dto.ErrorResponse
//	@Router			/v1/products [post]
func (h *ProductHandler) Create(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}

	var body dto.CreateProductRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	in := domain.NewProduct{
		Code:          body.Code,
		CanonicalName: body.CanonicalName,
		Description:   body.Description,
		Unit:          body.Unit,
		FamilyID:      body.FamilyID,
		SubgroupID:    body.SubgroupID,
		VATRate:       vatRatePtr(body.VATRate),
	}
	if body.Price != nil {
		price, err := decimal.NewFromString(*body.Price)
		if err != nil {
			RespondBindError(c, fmt.Errorf("price is not a decimal: %w", err))
			return
		}
		minPrice, err := parseNullableAmount(body.MinPrice, "min_price")
		if err != nil {
			RespondBindError(c, err)
			return
		}
		in.InitialPrice = &domain.NewProductPrice{Price: price, MinPrice: minPrice}
	}

	product, err := h.products.CreateProduct(c.Request.Context(), tenant, in)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, toProductResponse(*product))
}

// Update replaces a catalog item's editable attributes.
//
//	@Summary		Update a product
//	@Description	Replaces the editable attributes, so an omitted nullable field clears the column. is_active is the exception.
//	@Tags			catalog
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path		string						true	"Product id"
//	@Param			body		body		dto.UpdateProductRequest	true	"Product as it should end up"
//	@Success		200			{object}	dto.ProductResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse	"The account already has a product with that code"
//	@Failure		422			{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId} [put]
func (h *ProductHandler) Update(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	var body dto.UpdateProductRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	product, err := h.products.UpdateProduct(c.Request.Context(), tenant, productID, domain.ProductUpdate{
		Code:          body.Code,
		CanonicalName: body.CanonicalName,
		Description:   body.Description,
		Unit:          body.Unit,
		FamilyID:      body.FamilyID,
		SubgroupID:    body.SubgroupID,
		IsActive:      body.IsActive,
		VATRate:       vatRatePtr(body.VATRate),
	})
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toProductResponse(*product))
}

// UploadImage stores and assigns a product's primary image.
//
//	@Summary		Upload a product image
//	@Description	Stores one PNG, JPEG, or WebP image and assigns it as the product's primary photo.
//	@Tags			catalog
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path		string	true	"Product id"
//	@Param			file		formData	file	true	"PNG, JPEG, or WebP image"
//	@Success		200			{object}	dto.ProductResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		403			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		413			{object}	dto.ErrorResponse
//	@Failure		422			{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId}/image [post]
func (h *ProductHandler) UploadImage(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}
	file, header, ok := openUpload(c, h.maxImageBytes)
	if !ok {
		return
	}
	defer file.Close()

	product, err := h.products.UploadImage(c.Request.Context(), tenant, productID,
		domain.ProductImageUpload{ContentType: header.Header.Get("Content-Type"), Size: header.Size, Content: file})
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, toProductResponse(*product))
}

// Delete deactivates a catalog item.
//
//	@Summary		Deactivate a product
//	@Description	Soft delete: the row survives because quote and price history point at it. Repeating is harmless.
//	@Tags			catalog
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path	string	true	"Product id"
//	@Success		204			"Deactivated"
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId} [delete]
func (h *ProductHandler) Delete(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	if err := h.products.DeleteProduct(c.Request.Context(), tenant, productID); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListSynonyms returns the colloquial terms attached to a product.
//
//	@Summary		List product synonyms
//	@Description	Trade vocabulary that improves lexical catalog matching.
//	@Tags			catalog
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path		string	true	"Product id"
//	@Success		200			{object}	dto.SynonymListResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId}/synonyms [get]
func (h *ProductHandler) ListSynonyms(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	synonyms, err := h.products.ListSynonyms(c.Request.Context(), tenant, productID)
	if err != nil {
		Respond(c, err)
		return
	}

	items := make([]dto.SynonymResponse, 0, len(synonyms))
	for _, s := range synonyms {
		items = append(items, toSynonymResponse(s))
	}
	c.JSON(http.StatusOK, dto.SynonymListResponse{Items: items})
}

// AddSynonym attaches a colloquial term to a product.
//
//	@Summary		Add a product synonym
//	@Description	source is MANUAL for a term a person loaded or LEARNED for one the pipeline proposed. Defaults to MANUAL.
//	@Tags			catalog
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path		string					true	"Product id"
//	@Param			body		body		dto.AddSynonymRequest	true	"Term to attach"
//	@Success		201			{object}	dto.SynonymResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Failure		409			{object}	dto.ErrorResponse	"The product already carries that term"
//	@Failure		422			{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId}/synonyms [post]
func (h *ProductHandler) AddSynonym(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	var body dto.AddSynonymRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	synonym, err := h.products.AddSynonym(c.Request.Context(), tenant, productID, body.Term,
		domain.SynonymSource(body.Source))
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, toSynonymResponse(*synonym))
}

// RemoveSynonym detaches a term from a product.
//
//	@Summary	Remove a product synonym
//	@Tags		catalog
//	@Produce	json
//	@Security	BearerAuth
//	@Param		productId	path	string	true	"Product id"
//	@Param		synonymId	path	string	true	"Synonym id"
//	@Success	204			"Removed"
//	@Failure	400			{object}	dto.ErrorResponse
//	@Failure	401			{object}	dto.ErrorResponse
//	@Failure	404			{object}	dto.ErrorResponse
//	@Router		/v1/products/{productId}/synonyms/{synonymId} [delete]
func (h *ProductHandler) RemoveSynonym(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}
	synonymID, ok := pathUUID(c, "synonymId")
	if !ok {
		return
	}

	if err := h.products.RemoveSynonym(c.Request.Context(), tenant, productID, synonymID); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListAlternatives returns the products linked to this one as alternatives.
//
//	@Summary		List product alternatives
//	@Description	direction picks the end to read: OUTGOING what can replace this product, INCOMING what it replaces. Defaults to OUTGOING.
//	@Tags			catalog
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path		string	true	"Product id"
//	@Param			direction	query		string	false	"OUTGOING or INCOMING"	Enums(OUTGOING, INCOMING)
//	@Success		200			{object}	dto.AlternativeListResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId}/alternatives [get]
func (h *ProductHandler) ListAlternatives(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	var query dto.ListAlternativesQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		RespondBindError(c, err)
		return
	}
	direction := domain.AlternativeDirection(query.Direction)
	if direction == "" {
		direction = domain.AlternativeDirectionOutgoing
	}

	views, err := h.products.ListAlternatives(c.Request.Context(), tenant, productID, direction)
	if err != nil {
		Respond(c, err)
		return
	}

	items := make([]dto.AlternativeResponse, 0, len(views))
	for _, v := range views {
		product := toProductResponse(v.Product)
		items = append(items, dto.AlternativeResponse{
			ID:                   v.Link.ID,
			BaseProductID:        v.Link.BaseProductID,
			AlternativeProductID: v.Link.AlternativeProductID,
			Type:                 string(v.Link.Type),
			Product:              &product,
			CreatedAt:            v.Link.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, dto.AlternativeListResponse{Items: items, Direction: string(direction)})
}

// AddAlternative links a product to another that can stand in for it.
//
//	@Summary		Add a product alternative
//	@Description	The product in the path is the base; type is EQUIVALENT, PREMIUM or ECONOMY.
//	@Tags			catalog
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId	path		string						true	"Base product id"
//	@Param			body		body		dto.AddAlternativeRequest	true	"Alternative to link"
//	@Success		201			{object}	dto.AlternativeResponse
//	@Failure		400			{object}	dto.ErrorResponse
//	@Failure		401			{object}	dto.ErrorResponse
//	@Failure		404			{object}	dto.ErrorResponse	"Either product is unknown to the account"
//	@Failure		409			{object}	dto.ErrorResponse	"The pair is already linked"
//	@Failure		422			{object}	dto.ErrorResponse	"A product cannot be its own alternative"
//	@Router			/v1/products/{productId}/alternatives [post]
func (h *ProductHandler) AddAlternative(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}

	var body dto.AddAlternativeRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	link, err := h.products.AddAlternative(c.Request.Context(), tenant, productID,
		body.AlternativeProductID, domain.ProductAlternativeType(body.Type))
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.AlternativeResponse{
		ID:                   link.ID,
		BaseProductID:        link.BaseProductID,
		AlternativeProductID: link.AlternativeProductID,
		Type:                 string(link.Type),
		CreatedAt:            link.CreatedAt,
	})
}

// SetRecommendation replaces a product's premium or economical recommendation.
//
//	@Summary		Set a product recommendation
//	@Description	Replaces the base product's ECONOMY or PREMIUM relation with the requested catalog product.
//	@Tags			catalog
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId			path	string	true	"Base product id"
//	@Param			recommendationType	path	string	true	"ECONOMY or PREMIUM"
//	@Param			body				body	dto.SetProductRecommendationRequest	true	"Recommendation product"
//	@Success		200	{object}	dto.AlternativeResponse
//	@Failure		400,401,404,422	{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId}/recommendations/{recommendationType} [put]
func (h *ProductHandler) SetRecommendation(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}
	recommendationType, err := parseRecommendationType(c.Param("recommendationType"))
	if err != nil {
		Respond(c, err)
		return
	}
	var body dto.SetProductRecommendationRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondBindError(c, err)
		return
	}

	link, err := h.products.SetRecommendation(c.Request.Context(), tenant, productID,
		body.AlternativeProductID, recommendationType)
	if err != nil {
		Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.AlternativeResponse{
		ID: link.ID, BaseProductID: link.BaseProductID, AlternativeProductID: link.AlternativeProductID,
		Type: string(link.Type), CreatedAt: link.CreatedAt,
	})
}

// RemoveAlternative drops one alternative link.
//
//	@Summary		Remove a product alternative
//	@Description	The link is addressable from either of the two products it joins.
//	@Tags			catalog
//	@Produce		json
//	@Security		BearerAuth
//	@Param			productId		path	string	true	"Either product in the link"
//	@Param			alternativeId	path	string	true	"Alternative link id"
//	@Success		204				"Removed"
//	@Failure		400				{object}	dto.ErrorResponse
//	@Failure		401				{object}	dto.ErrorResponse
//	@Failure		404				{object}	dto.ErrorResponse
//	@Router			/v1/products/{productId}/alternatives/{alternativeId} [delete]
func (h *ProductHandler) RemoveAlternative(c *gin.Context) {
	tenant, ok := tenantOf(c)
	if !ok {
		return
	}
	productID, ok := pathUUID(c, "productId")
	if !ok {
		return
	}
	alternativeID, ok := pathUUID(c, "alternativeId")
	if !ok {
		return
	}

	if err := h.products.RemoveAlternative(c.Request.Context(), tenant, productID, alternativeID); err != nil {
		Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func parseRecommendationType(raw string) (domain.ProductAlternativeType, error) {
	kind := domain.ProductAlternativeType(raw)
	if kind == domain.ProductAlternativeEconomy || kind == domain.ProductAlternativePremium {
		return kind, nil
	}
	return "", fmt.Errorf("%w: %q is not an ECONOMY or PREMIUM recommendation", domain.ErrInvalidInput, raw)
}

func toProductResponse(p domain.Product) dto.ProductResponse {
	response := dto.ProductResponse{
		ID:            p.ID,
		Code:          p.Code,
		CanonicalName: p.CanonicalName,
		Description:   p.Description,
		Unit:          p.Unit,
		FamilyID:      p.FamilyID,
		SubgroupID:    p.SubgroupID,
		IsActive:      p.IsActive,
		VATRate:       string(p.VATRate),
		CreatedAt:     p.CreatedAt,
		UpdatedAt:     p.UpdatedAt,
	}
	if p.ImageID != nil {
		imagePath := fmt.Sprintf("/v1/public/product-images/%s/%s/%s", p.AccountID, p.ID, *p.ImageID)
		response.ImagePath = &imagePath
	}
	return response
}

func toSynonymResponse(s domain.ProductSynonym) dto.SynonymResponse {
	return dto.SynonymResponse{
		ID:        s.ID,
		ProductID: s.ProductID,
		Term:      s.Term,
		Source:    string(s.Source),
		CreatedAt: s.CreatedAt,

		LearnedSupport: s.LearnedSupport,
	}
}

// vatRatePtr maps an optional bound rate, already checked against the closed set, to the domain.
func vatRatePtr(value *string) *domain.VATRate {
	if value == nil {
		return nil
	}
	rate := domain.VATRate(*value)
	return &rate
}
