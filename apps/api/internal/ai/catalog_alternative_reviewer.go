package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

var _ domain.AlternativeReviewer = (*CatalogAlternativeReviewer)(nil)

// alternativeChunk is how many products one review call carries.
const alternativeChunk = 10

// CatalogAlternativeReviewer decides which compatible catalog products are the same kind of product
// as a base one, so a suggested alternative is never another material or another presentation. It
// only ever chooses among the candidates it is shown.
type CatalogAlternativeReviewer struct {
	generator domain.StructuredGenerator
}

// NewCatalogAlternativeReviewer builds a CatalogAlternativeReviewer on the bound language model.
func NewCatalogAlternativeReviewer(generator domain.StructuredGenerator) *CatalogAlternativeReviewer {
	return &CatalogAlternativeReviewer{generator: generator}
}

// Review asks for one verdict per product, alternativeChunk products to a call and the calls side
// by side. A chunk that fails leaves its products unreviewed; it errs only when no chunk came back.
func (r *CatalogAlternativeReviewer) Review(
	ctx context.Context, items []domain.AlternativeReviewItem,
) ([][]int, error) {
	ctx = domain.WithAIOperation(ctx, domain.AIOperationCatalogAlternativeReview)
	verdicts := make([][]int, len(items))
	chunks := (len(items) + alternativeChunk - 1) / alternativeChunk
	errs := make([]error, chunks)
	var wg sync.WaitGroup
	for c := range chunks {
		start, end := c*alternativeChunk, min((c+1)*alternativeChunk, len(items))
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[c] = r.reviewChunk(ctx, items[start:end], verdicts[start:end])
		}()
	}
	wg.Wait()
	if chunks > 0 && !slices.ContainsFunc(errs, func(err error) bool { return err == nil }) {
		return nil, errors.Join(errs...)
	}
	return verdicts, nil
}

// reviewChunk reviews one batch into verdicts. Candidates travel under codes numbered from 1 within
// their product, and the schema's enum is exactly those numbers; a code past the end of a shorter
// list voids that product's verdict.
func (r *CatalogAlternativeReviewer) reviewChunk(
	ctx context.Context, items []domain.AlternativeReviewItem, verdicts [][]int,
) error {
	widest := 0
	prompt := make([]alternativePromptItem, len(items))
	for i, item := range items {
		prompt[i] = alternativePromptItem{Product: i + 1, Name: item.Base.Name,
			Description: item.Base.Description, Unit: item.Base.Unit}
		for j, candidate := range item.Candidates {
			prompt[i].Candidates = append(prompt[i].Candidates, alternativePromptCandidate{
				Code: strconv.Itoa(j + 1), Name: candidate.Name, Description: candidate.Description,
				Unit: candidate.Unit,
			})
		}
		widest = max(widest, len(item.Candidates))
	}
	payload, err := json.Marshal(prompt)
	if err != nil {
		return err
	}
	codes := make([]string, widest)
	for i := range codes {
		codes[i] = strconv.Itoa(i + 1)
	}

	var answer alternativeAnswer
	if _, err := r.generator.Generate(ctx, domain.GenerationRequest{
		Instructions: alternativeInstructions,
		Input: []domain.Content{domain.TextContent(fmt.Sprintf(
			"Review all %d products:\n%s", len(items), payload))},
		Schema: alternativeSchema(len(items), codes),
	}, &answer); err != nil {
		return err
	}

	seen := make([]bool, len(items))
	for _, verdict := range answer.Products {
		i := verdict.Product - 1
		if i < 0 || i >= len(items) || seen[i] {
			continue
		}
		seen[i] = true
		kept := []int{}
		valid := true
		for _, code := range verdict.SameKind {
			j, err := strconv.Atoi(code)
			if err != nil || j < 1 || j > len(items[i].Candidates) {
				valid = false
				break
			}
			kept = append(kept, j-1)
		}
		if valid {
			verdicts[i] = kept
		}
	}
	return nil
}

// alternativeInstructions is the stable half of the prompt, ahead of the products so a provider
// that caches a prefix pays full price only for the catalog being reviewed.
const alternativeInstructions = `You help a building-materials supplier in Argentina set up its catalog. For each product you are shown, the supplier wants to offer its customers a cheaper or a better option in its place. You are shown other catalog products from the same family and unit, each under a code numbered from 1 within that product.

Answer every product exactly once, by its number: first a one-sentence reason in Argentine Spanish, then the codes of the candidates that are the same kind of product, nearest first.

A candidate is the same kind of product only when a customer who asked for the original would accept it in its place for the same job: the same material made for the same use, where one unit holds the same amount (the same bag weight, can volume, bar length or pack count), differing in brand, line, design or quality. A product sold by area or length, such as tiles per square metre, may differ in format.

It is not the same kind of product when it is a different material for a related job (lime or plaster instead of cement, mortar instead of concrete), the same thing in a unit that holds another amount (a 10 kg bag for a 25 kg one, a 4 m bar for a 12 m one), an accessory or part of the product, or a product for a different use. When none is, give no code. Choose only among the codes shown for that product.`

type alternativePromptItem struct {
	Product     int                          `json:"product"`
	Name        string                       `json:"name"`
	Description *string                      `json:"description,omitempty"`
	Unit        *string                      `json:"unit,omitempty"`
	Candidates  []alternativePromptCandidate `json:"candidates"`
}

type alternativePromptCandidate struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Unit        *string `json:"unit,omitempty"`
}

// alternativeAnswer is the shape alternativeSchema forces, every declared property included,
// because the decoder refuses an answer with a field it does not know.
type alternativeAnswer struct {
	Products []alternativeVerdict `json:"products"`
}

type alternativeVerdict struct {
	Product  int      `json:"product"`
	Reason   string   `json:"reason"`
	SameKind []string `json:"same_kind"`
}

// alternativeSchema is the forced shape of the answer: every code is one of the numbers the widest
// product's candidates were given.
func alternativeSchema(products int, codes []string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"products"},
		"properties": map[string]any{
			"products": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"product", "reason", "same_kind"},
					"properties": map[string]any{
						"product": map[string]any{
							"type":        "integer",
							"description": fmt.Sprintf("The product's number, from 1 to %d.", products),
						},
						"reason": map[string]any{
							"type":        "string",
							"description": "One short sentence in Argentine Spanish on why.",
						},
						"same_kind": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string", "enum": codes},
							"description": "Codes of the candidates that are the same kind of product. Empty when none is.",
						},
					},
				},
			},
		},
	}
}
