package services

import (
	"strings"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

var commercialCountAliases = map[string][]string{
	"unidad": {"u", "un", "uni", "unid", "ud", "uds", "unidad", "unidades"},
	"bolsa":  {"bol", "bolsa", "bolsas", "bolsita", "bolsitas", "bag", "bags"},
	"bolson": {"bolson", "bolsones"}, "balde": {"balde", "baldes"},
	"barra": {"barra", "barras"}, "rollo": {"rollo", "rollos"},
	"caja": {"caja", "cajas"}, "lata": {"lata", "latas"},
	"paquete": {"paquete", "paquetes"}, "tira": {"tira", "tiras"},
	"pallet": {"pallet", "pallets", "palet", "palets"},
	"placa":  {"placa", "placas"}, "panel": {"panel", "paneles"},
	"pieza": {"pieza", "piezas"}, "par": {"par", "pares"}, "viaje": {"viaje", "viajes"},
}

func normalizedCommercialUnit(unit string) (string, bool) {
	unit = strings.Trim(strings.TrimSpace(accentFolder.Replace(strings.ToLower(unit))), ".")
	if unit == "mm2" || unit == "cm2" || unit == "cm3" {
		return unit, true
	}
	if unit == "ml" {
		return "m", true
	}
	if unit == "t" || unit == "tn" || unit == "tonelada" || unit == "toneladas" {
		return "tn", true
	}
	if canonical, ok := unitWords[unit]; ok {
		return canonical, true
	}
	for canonical, aliases := range commercialCountAliases {
		for _, alias := range aliases {
			if unit == alias || (len(alias) > 3 && phoneticKey(unit) == phoneticKey(alias)) {
				return canonical, true
			}
		}
	}
	return unit, false
}

// normalizeMatchedUnit normalizes commercial units and reports whether conversion needs review.
func normalizeMatchedUnit(item *domain.NewQuoteItem, match domain.LineMatch) bool {
	if item.Unit == nil {
		return false
	}
	requested, known := normalizedCommercialUnit(*item.Unit)
	if known {
		item.Unit = &requested
	}
	if match.ProductID == nil {
		return !known
	}
	for _, candidate := range match.Candidates {
		if candidate.ProductID != *match.ProductID {
			continue
		}
		if candidate.Unit == nil {
			return !known
		}
		sold, soldKnown := normalizedCommercialUnit(*candidate.Unit)
		if !known && sold == "unidad" {
			words := strings.Fields(accentFolder.Replace(strings.ToLower(candidate.CanonicalName)))
			if len(words) > 0 && (requested == words[0] || requested == words[0]+"s" || requested+"s" == words[0]) {
				item.Unit = &sold
				return false
			}
		}
		if !known || !soldKnown {
			return true
		}
		if requested == sold {
			return false
		}
		return true
	}
	return !known
}
