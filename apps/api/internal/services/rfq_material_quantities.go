package services

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

var materialAddition = regexp.MustCompile(`^(?:y\s+)?(?:agrega(?:me|le)?|sum(?:a|ale|ame)|anadi(?:me|le)?|otros?|otras?)(?:\s|:)`)
var materialReplacement = regexp.MustCompile(`^(?:dej(?:alo|ala|alos|alas|ame)\s+en|en total(?:\s+(?:quiero|necesito))?)\s+[0-9]+(?:[.,][0-9]+)?\b`)
var materialConditions = regexp.MustCompile(`\b(?:precio|descuento|bonificacion|oferta|promocion|contado|credito|barato|barata|economico|economica|caro|cara)\b`)
var materialUncertainty = regexp.MustCompile(`\b(?:no|pero|mejor|sino|quizas|tal vez|en vez)\b`)

type materialQuantityWriter interface {
	ApplyMaterialQuantities(context.Context, repository.Querier, uuid.UUID, uuid.UUID, []domain.IntakeQuantityChange) error
}

func materialQuantityIntent(description, text string, single bool) string {
	if single {
		description = text
	}
	text = strings.Join(strings.Fields(accentFolder.Replace(strings.ToLower(description))), " ")
	if strings.ContainsAny(text, "?¿") || materialConditions.MatchString(text) || materialUncertainty.MatchString(text) {
		return ""
	}
	if materialAddition.MatchString(text) {
		return "ADD"
	}
	if materialReplacement.MatchString(text) {
		return "SET"
	}
	return ""
}

func sameMaterialUnit(a, b *string) bool {
	if a == nil || b == nil {
		return false
	}
	x, knownX := normalizedCommercialUnit(*a)
	y, knownY := normalizedCommercialUnit(*b)
	return knownX && knownY && x == y
}

// consolidateMaterialQuantities changes only uniquely matched, compatible, unedited material lines.
func consolidateMaterialQuantities(existing []domain.QuoteItem, incoming []domain.NewQuoteItem,
	text string, blocked map[uuid.UUID]bool,
) ([]domain.NewQuoteItem, []domain.IntakeQuantityChange, error) {
	current := slices.Clone(existing)
	created := make([]domain.NewQuoteItem, 0, len(incoming))
	changes := map[uuid.UUID]domain.IntakeQuantityChange{}
	for _, item := range incoming {
		candidates := []int{}
		if item.ProductID != nil {
			for i, old := range current {
				if old.ProductID != nil && *old.ProductID == *item.ProductID {
					candidates = append(candidates, i)
				}
			}
		}
		if len(candidates) == 0 {
			created = append(created, item)
			current = append(current, materialQuoteItem(item))
			continue
		}
		intent := materialQuantityIntent(item.RequestedDescription, text, len(incoming) == 1)
		index := candidates[0]
		old := current[index]
		if len(candidates) != 1 || intent == "" || blocked[item.ID] || blocked[old.ID] ||
			materialConditions.MatchString(accentFolder.Replace(strings.ToLower(old.RequestedDescription))) || item.MatchStatus != domain.ItemMatchStatusMatched ||
			old.MatchStatus != domain.ItemMatchStatusMatched || !sameMaterialUnit(old.Unit, item.Unit) ||
			old.QuantityRationale == nil || !old.ConfidenceScore.Valid || !item.ConfidenceScore.Valid || !item.Quantity.IsPositive() || !old.Quantity.IsPositive() {
			item.MatchStatus = domain.ItemMatchStatusAmbiguous
			created = append(created, item)
			current = append(current, materialQuoteItem(item))
			continue
		}
		quantity := item.Quantity
		if intent == "ADD" {
			quantity = old.Quantity.Add(item.Quantity)
		}
		if err := validateAmount(quantity, "material.quantity"); err != nil {
			return nil, nil, err
		}
		rationale := "= " + quantity.String()
		if intent == "ADD" {
			rationale = old.Quantity.String() + " + " + item.Quantity.String() + " = " + quantity.String()
		}
		change, found := changes[old.ID]
		if !found {
			change = domain.IntakeQuantityChange{ItemID: old.ID, ProductID: *old.ProductID, Unit: old.Unit,
				Description: old.RequestedDescription, BeforeQuantity: old.Quantity, BeforeRationale: old.QuantityRationale, UnitPrice: old.UnitPriceSnapshot}
		}
		change.AfterQuantity, change.AfterRationale = quantity, &rationale
		changes[old.ID] = change
		current[index].Quantity, current[index].QuantityRationale = quantity, &rationale
		for i := range created {
			if created[i].ID == old.ID {
				created[i].Quantity, created[i].QuantityRationale = quantity, &rationale
				delete(changes, old.ID)
			}
		}
	}
	updates := make([]domain.IntakeQuantityChange, 0, len(changes))
	for _, old := range existing {
		if change, found := changes[old.ID]; found {
			updates = append(updates, change)
		}
	}
	return created, updates, nil
}

func blockedMaterialIDs(items []domain.NewQuoteItem, alternatives []domain.NewQuoteItemAlternative, lines []domain.ExtractedRFQLine) map[uuid.UUID]bool {
	protected := map[uuid.UUID]bool{}
	for _, alternative := range alternatives {
		protected[alternative.QuoteItemID] = true
	}
	for i := range items {
		if i < len(lines) && lines[i].SelectionPreference != "" && lines[i].SelectionPreference != domain.RFQSelectionNone {
			protected[items[i].ID] = true
		}
	}
	return protected
}

func materialQuoteItem(item domain.NewQuoteItem) domain.QuoteItem {
	return domain.QuoteItem{ID: item.ID, ProductID: item.ProductID, RequestedDescription: item.RequestedDescription,
		Quantity: item.Quantity, Unit: item.Unit, MatchStatus: item.MatchStatus, ConfidenceScore: item.ConfidenceScore,
		QuantityRationale: item.QuantityRationale, UnitPriceSnapshot: item.UnitPriceSnapshot}
}

func mergeIntakeQuantityChanges(previous, added []domain.IntakeQuantityChange) []domain.IntakeQuantityChange {
	merged := slices.Clone(previous)
	for _, change := range added {
		index := slices.IndexFunc(merged, func(old domain.IntakeQuantityChange) bool { return old.ItemID == change.ItemID })
		if index < 0 {
			merged = append(merged, change)
			continue
		}
		merged[index].AfterQuantity, merged[index].AfterRationale = change.AfterQuantity, change.AfterRationale
	}
	return merged
}

func (s *RFQService) materialWindow(ctx context.Context, q repository.Querier, tenant domain.Tenant,
	rfqID uuid.UUID, locked bool,
) (*domain.IntakeWindow, error) {
	if s.intake == nil {
		return nil, nil
	}
	var window *domain.IntakeWindow
	var err error
	if locked {
		window, err = s.intake.windows.GetForUpdate(ctx, q, tenant.AccountID, rfqID)
	} else {
		window, err = s.intake.windows.Get(ctx, q, tenant.AccountID, rfqID)
	}
	if window != nil && (window.BranchID != tenant.BranchID && window.BranchID != uuid.Nil) {
		return nil, domain.ErrNotFound
	}
	return window, err
}

func (s *RFQService) saveMaterialProgress(ctx context.Context, q repository.Querier, tenant domain.Tenant,
	window *domain.IntakeWindow, ids []uuid.UUID, changes []domain.IntakeQuantityChange,
) error {
	if window == nil {
		return nil
	}
	if window.AppendedAt == nil {
		changes = nil
	}
	return s.intake.windows.SaveMaterialProgress(ctx, q, tenant.AccountID, window.RFQID,
		append(slices.Clone(window.AppliedAttachmentIDs), ids...), mergeIntakeQuantityChanges(window.AppendedQuantityChanges, changes))
}

func appliedMaterialCount(window *domain.IntakeWindow, ids []uuid.UUID) int {
	if window == nil {
		return 0
	}
	count := 0
	for _, id := range ids {
		if slices.Contains(window.AppliedAttachmentIDs, id) {
			count++
		}
	}
	return count
}

func materialReplay(window *domain.IntakeWindow, ids []uuid.UUID) (bool, error) {
	count := appliedMaterialCount(window, ids)
	if count == 0 {
		return false, nil
	}
	if count == len(ids) {
		return true, nil
	}
	return false, fmt.Errorf("%w: material batch changed during extraction", domain.ErrConflict)
}

func matchingMaterialSnapshot(item domain.QuoteItem, change domain.IntakeQuantityChange) bool {
	return item.ProductID != nil && *item.ProductID == change.ProductID && item.RequestedDescription == change.Description &&
		sameMaterialUnit(item.Unit, change.Unit) && item.Quantity.Equal(change.AfterQuantity) &&
		sameOptionalString(item.QuantityRationale, change.AfterRationale) &&
		item.UnitPriceSnapshot.Valid == change.UnitPrice.Valid && (!item.UnitPriceSnapshot.Valid || item.UnitPriceSnapshot.Decimal.Equal(change.UnitPrice.Decimal))
}

func sameOptionalString(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func reverseMaterialQuantity(change domain.IntakeQuantityChange) domain.IntakeQuantityChange {
	change.AfterQuantity, change.AfterRationale = change.BeforeQuantity, change.BeforeRationale
	return change
}
