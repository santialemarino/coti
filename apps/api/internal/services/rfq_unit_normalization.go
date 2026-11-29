package services

import (
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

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

// packageWeightPattern reads a package's weight from a catalog name; a figure after a slash is the
// second half of a fraction ("1/2 kg"), so it is never read as a weight of its own.
var packageWeightPattern = regexp.MustCompile(`(?i)(?:^|[^0-9a-z.,+\-/])([0-9]+(?:[.,][0-9]+)?)\s*(kilogramos?|kilos?|kgs?|gramos?|grs?|g)\b`)
var multiplePackagePattern = regexp.MustCompile(`(?i)\d\s*[x×]\s*\d|\b[x×]\s*\d|\b(?:packs?|combos?|kits?|pallets?|palets?)\b`)
var commercialPackagePattern = regexp.MustCompile(`^([a-z]+)\s+(?:de\s+)?[0-9]+(?:[.,][0-9]+)?\s*(?:kilogramos?|kilos?|kgs?|gramos?|grs?|g)$`)

func catalogCommercialUnit(unit string) (string, bool) {
	canonical, known := normalizedCommercialUnit(unit)
	if known {
		return canonical, true
	}
	parts := commercialPackagePattern.FindStringSubmatch(canonical)
	if len(parts) == 2 {
		container, ok := normalizedCommercialUnit(parts[1])
		if ok && (container == "bolsa" || container == "balde") {
			return container, true
		}
	}
	return canonical, false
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
		sold, soldKnown := catalogCommercialUnit(*candidate.Unit)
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
		if match.MatchStatus != domain.ItemMatchStatusMatched || (sold != "bolsa" && sold != "balde") {
			return true
		}
		factor, ok := weightInKilograms(requested)
		weight, weightKnown := catalogPackageWeight(candidate.CanonicalName, *candidate.Unit)
		if !ok || !weightKnown || !item.Quantity.IsPositive() {
			return true
		}
		packages, remainder := item.Quantity.Mul(factor).QuoRem(weight, 0)
		if !remainder.IsZero() || !packages.IsPositive() || validateAmount(packages, "quantity") != nil {
			return true
		}
		item.Quantity, item.Unit = packages, &sold
		return false
	}
	return !known
}

func catalogPackageWeight(name, unit string) (decimal.Decimal, bool) {
	weight := decimal.Zero
	for _, text := range []string{name, unit} {
		if multiplePackagePattern.MatchString(text) {
			return decimal.Zero, false
		}
		matches := packageWeightPattern.FindAllStringSubmatch(text, -1)
		if len(matches) > 1 {
			return decimal.Zero, false
		}
		if len(matches) == 0 {
			continue
		}
		// "1.000 kg" groups thousands, which a decimal read would take as one: left to the seller.
		if thousandsFigure.MatchString(matches[0][1]) {
			return decimal.Zero, false
		}
		amount, err := decimal.NewFromString(strings.ReplaceAll(matches[0][1], ",", "."))
		canonical, known := normalizedCommercialUnit(matches[0][2])
		factor, ok := weightInKilograms(canonical)
		if err != nil || !known || !ok || !amount.IsPositive() {
			return decimal.Zero, false
		}
		kilograms := amount.Mul(factor)
		if weight.IsPositive() && !weight.Equal(kilograms) {
			return decimal.Zero, false
		}
		weight = kilograms
	}
	return weight, weight.IsPositive()
}

func weightInKilograms(unit string) (decimal.Decimal, bool) {
	switch unit {
	case "kg":
		return decimal.NewFromInt(1), true
	case "g":
		return decimal.New(1, -3), true
	case "tn":
		return decimal.NewFromInt(1000), true
	default:
		return decimal.Zero, false
	}
}
