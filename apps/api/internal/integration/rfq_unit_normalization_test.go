//go:build integration

package integration

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/pdf"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/services"
	"github.com/santialemarino/coti/apps/api/internal/storage"
)

func TestRFQUnits_PersistsNormalizedQuantitiesBeforeAutomaticPricing(t *testing.T) {
	for _, tc := range []struct {
		unit, quantity, wantUnit, wantQuantity string
		quoted                                 bool
	}{
		{"volsas", "3", "bolsa", "3", true},
		{"kgs", "100", "bolsa", "2", true},
		{"kg", "75", "kg", "75", false},
		{"unknown", "3", "unknown", "3", false},
		{"bolsas", "0", "bolsa", "0", false},
	} {
		t.Run(tc.unit+tc.quantity, func(t *testing.T) {
			ctx := context.Background()
			e := newEnv(t)
			account, branch := e.seedAccount(t, "Normalized units")
			user := e.seedUser(t, account, domain.UserRoleAdmin)
			product := e.seedProduct(t, account, "Cemento Portland 50kg", "bolsa de cemento")
			e.stock(t, account, branch, product)
			e.embedOn(t, product, 0, 1)
			catalogUnit := "bolsa"
			if tc.unit == "kgs" {
				catalogUnit = "Bolsa de 50 kg"
			}
			if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE product SET unit=$3 WHERE account_id=$1 AND id=$2`, account, product, catalogUnit); err != nil {
				t.Fatal(err)
			}
			e.openPricePeriod(t, account, branch, product, "1200.50", nil)
			channel := e.seedIntakeChannel(t, account, branch)
			raw := tc.quantity + " " + tc.unit + " cemento portland 50kg"
			line := domain.ExtractedRFQLine{RequestedDescription: raw, SearchDescription: "cemento portland 50kg", Quantity: decimal.RequireFromString(tc.quantity), Unit: &tc.unit, Source: domain.QuantitySourceExplicit, QuantityRationale: "Quantity from the request"}
			if tc.quantity == "0" {
				line.Source = domain.QuantitySourceUnresolved
			}
			extractor := stagedExtractor{lines: []domain.ExtractedRFQLine{line}}
			quotes := repository.NewQuoteRepository()
			quoter := services.NewQuoteService(e.db, quotes, repository.NewProductPriceRepository(), domain.ARCAEnvironmentHomologation, nil).
				WithAutomaticQuoteInputs(repository.NewProductPriceRepository()).
				WithRecommendationProducts(repository.NewProductRepository()).
				WithDiscountEngine(repository.NewQuoteDiscountRepository(), repository.NewPromotionRepository(), quotes)
			pipeline := e.pipeline(t, extractor, map[string]int{raw: 0, "cemento portland 50kg": 0}).WithAutomaticQuoting(quoter)
			tenant := domain.Tenant{AccountID: account, BranchID: branch, UserID: user.ID, Role: domain.UserRoleAdmin}
			draft, err := pipeline.CreateTextDraft(ctx, tenant, domain.TextRFQDraftInput{ChannelID: channel, RawText: raw})
			if err != nil {
				t.Fatal(err)
			}
			e.dropDraft(t, draft.RFQ.ID)
			var quantity decimal.Decimal
			var unit, description string
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT quantity, unit, requested_description FROM quote_item WHERE account_id=$1 AND version_id=$2`, account, draft.Version.ID).Scan(&quantity, &unit, &description); err != nil {
				t.Fatal(err)
			}
			if quantity.String() != tc.wantQuantity || unit != tc.wantUnit || description != raw || draft.RFQ.RawText == nil || *draft.RFQ.RawText != raw {
				t.Fatalf("stored %s %s, original=%s; want %s %s", quantity, unit, description, tc.wantQuantity, tc.wantUnit)
			}
			wantStatus := domain.QuoteStatusDraft
			if tc.quoted {
				wantStatus = domain.QuoteStatusQuoted
			}
			if draft.Quote.CurrentStatus != wantStatus {
				t.Fatalf("status=%s, want %s; items=%+v", draft.Quote.CurrentStatus, wantStatus, draft.Items)
			}
			if tc.quoted && !draft.Version.Total.Equal(quantity.Mul(decimal.RequireFromString("1200.50"))) {
				t.Fatalf("incorrect total %s", draft.Version.Total)
			}
			var sends int
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_send WHERE account_id=$1 AND version_id=$2`, account, draft.Version.ID).Scan(&sends); err != nil {
				t.Fatal(err)
			}
			if sends != 0 || draft.Version.IsImmutable {
				t.Fatal("normalization sent or froze the quote")
			}
			if tc.quoted {
				baseURL, _ := url.Parse("https://files.test")
				objects, err := storage.NewLocalStorage(t.TempDir(), baseURL, storage.NewURLSigner([]byte("unit-test-representation-secret-at-least-32-chars"), nil))
				if err != nil {
					t.Fatal(err)
				}
				representations := services.NewQuoteRepresentationService(e.db, repository.NewQuoteRepresentationRepository(), quotes, objects, nil, pdf.NewQuoteRenderer(), 15*time.Minute, nil, nil)
				bundle, err := representations.Ensure(ctx, tenant, draft.Quote.ID)
				if err != nil {
					t.Fatal(err)
				}
				payload := bundle.Representation.Payload.Items[0]
				if payload.Quantity != quantity.StringFixed(2) || payload.Unit == nil || *payload.Unit != tc.wantUnit || payload.RequestedDescription != raw {
					t.Fatalf("PDF/portal payload=%+v", payload)
				}
				content, err := representations.LoadPDF(ctx, bundle.Representation)
				if err != nil || len(content) == 0 {
					t.Fatalf("PDF generation failed: %v", err)
				}
			}
		})
	}
}
