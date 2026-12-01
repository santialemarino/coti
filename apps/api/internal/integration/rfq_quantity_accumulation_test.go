//go:build integration

package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type quantityContentExtractor struct{ stagedExtractor }

func (s quantityContentExtractor) ExtractFromContent(ctx context.Context, _ []domain.Content, _ []domain.RFQInterpretationExample) (*domain.RFQExtraction, error) {
	return s.Extract(ctx, "")
}

func TestRFQQuantityAccumulation_RetriesSplitAndSellerEdits(t *testing.T) {
	for _, tc := range []struct {
		name, text, quantity, want string
		editBefore, editAfter      bool
		discount                   bool
	}{
		{name: "add", text: "Agregá otros 2 baldes de hidrofugo de 20 kg", quantity: "2", want: "4.00"},
		{name: "set", text: "Dejalo en 3 baldes de hidrofugo de 20 kg", quantity: "3", want: "3.00"},
		{name: "seller quantity", text: "Agregá otros 2 baldes de hidrofugo de 20 kg", quantity: "2", want: "7.00", editBefore: true},
		{name: "seller edited after accumulation", text: "Agregá otros 2 baldes de hidrofugo de 20 kg", quantity: "2", want: "4.00", editAfter: true},
		{name: "quantity discount", text: "Agregá otros 2 baldes de hidrofugo de 20 kg", quantity: "2", want: "4.00", discount: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			account, branch := e.seedAccount(t, "Material split")
			channel := e.seedIntakeChannel(t, account, branch)
			seller := e.seedUser(t, account, domain.UserRoleAdmin)
			tenant := domain.Tenant{AccountID: account, BranchID: branch, UserID: seller.ID, Role: domain.UserRoleAdmin}
			product := e.seedProduct(t, account, "Hidrofugo 20 kg", "HID-20")
			e.stock(t, account, branch, product)
			e.embedOn(t, product, 0, 1)
			unit := "balde"
			first := "2 baldes de hidrofugo de 20 kg"
			line := func(text, quantity string) domain.ExtractedRFQLine {
				return domain.ExtractedRFQLine{RequestedDescription: text, Quantity: decimal.RequireFromString(quantity), Unit: &unit, Source: domain.QuantitySourceExplicit, QuantityRationale: "Cantidad explícita del cliente"}
			}
			axes := map[string]int{first: 0, tc.text: 0}
			draft, err := e.pipeline(t, stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(first, "2")}}, axes).
				CreateTextDraft(ctx, tenant, domain.TextRFQDraftInput{ChannelID: channel, RawText: first})
			if err != nil {
				t.Fatal(err)
			}
			e.dropDraft(t, draft.RFQ.ID)
			cleanupMaterial := func() {
				e.mustCleanup(t, `DELETE FROM rfq_intake_window WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM inbound_channel_message WHERE account_id=$1`, account)
				e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1`, account)
			}
			t.Cleanup(cleanupMaterial)
			windows, attachments, messages := repository.NewRFQIntakeWindowRepository(), repository.NewRFQAttachmentRepository(), repository.NewInboundChannelMessageRepository()
			at := time.Now().Add(-5 * time.Second)
			if err := windows.MarkAppended(ctx, e.db.CrossAccount(), domain.NewIntakeWindow{AccountID: account, BranchID: branch, RFQID: draft.RFQ.ID, ChannelID: channel, SenderID: conversationSender, OpenedAt: at, ClosesAt: at}); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE rfq_intake_window SET appended_at=$3 WHERE account_id=$1 AND rfq_id=$2`, account, draft.RFQ.ID, at); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.CrossAccount().Exec(ctx, `UPDATE quote_item SET unit_price_snapshot=100, subtotal=quantity*100 WHERE account_id=$1 AND id=$2`, account, draft.Items[0].ID); err != nil {
				t.Fatal(err)
			}
			alt := e.seedProduct(t, account, "Hidrofugo alternativo", "HID-ALT")
			t.Cleanup(func() { e.mustCleanup(t, `DELETE FROM quote_item_alternative WHERE account_id=$1`, account) })
			if err := repository.NewQuoteRepository().CreateAlternatives(ctx, e.db.CrossAccount(), account, []domain.NewQuoteItemAlternative{{QuoteItemID: draft.Items[0].ID, ProductID: &alt, Type: domain.QuoteItemAlternativeTypeProduct, Origin: domain.QuoteItemAlternativeOriginAI, Rank: 1}}); err != nil {
				t.Fatal(err)
			}
			if tc.editBefore {
				if _, err := repository.NewQuoteRepository().UpdateItem(ctx, e.db.CrossAccount(), account, draft.Version.ID, draft.Items[0].ID, domain.QuoteItemUpdate{Quantity: ptrDecimal("7")}); err != nil {
					t.Fatal(err)
				}
			}
			source := uuid.New()
			if err := attachments.CreateInboundBatch(ctx, e.db.CrossAccount(), account, branch, draft.RFQ.ID, []domain.NewRetainedAttachment{{ID: source, Type: domain.AttachmentTypeText, StorageKey: "qa/material.txt", Status: domain.AttachmentProcessingDone}}); err != nil {
				t.Fatal(err)
			}
			if _, err := messages.Reserve(ctx, e.db.CrossAccount(), account, branch, channel, domain.NewInboundChannelMessage{ID: uuid.New(), RFQID: &draft.RFQ.ID, ExternalMessageID: uuid.NewString(), SenderID: conversationSender, Body: tc.text, Payload: []byte(`{}`), ProviderReceivedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			pipeline := e.pipeline(t, quantityContentExtractor{stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(tc.text, tc.quantity)}}}, axes).
				WithIntakeWindows(windows, attachments, messages, nil)
			if tc.discount {
				e.dropDiscounts(t, account)
				e.createPromotion(t, e.tokenFor(t, seller), map[string]any{
					"name": "Four buckets", "condition_type": "QUANTITY_TIERED", "action_type": "PERCENTAGE",
					"conditions": []map[string]any{{"product_id": product, "min_quantity": "4"}},
					"tiers":      []map[string]any{{"from_quantity": "4", "value": "10"}},
				})
				pipeline.WithDiscounts(repository.NewQuoteDiscountRepository()).WithPromotions(repository.NewPromotionRepository())
			}
			fold := func() error {
				_, err := pipeline.FoldAttachmentBatch(ctx, tenant, draft.RFQ.ID, []domain.Content{domain.TextContent(first), domain.TextContent(tc.text)}, first+"\n"+tc.text, 1, []uuid.UUID{source})
				return err
			}
			var wg sync.WaitGroup
			errs := make(chan error, 3)
			for range 3 {
				wg.Add(1)
				go func() { defer wg.Done(); errs <- fold() }()
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			var quantity, total string
			var count, candidates int
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT quantity::text FROM quote_item WHERE account_id=$1 AND id=$2`, account, draft.Items[0].ID).Scan(&quantity); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_item WHERE account_id=$1 AND version_id=$2`, account, draft.Version.ID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT total::text FROM quote_version WHERE account_id=$1 AND id=$2`, account, draft.Version.ID).Scan(&total); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_item_alternative WHERE account_id=$1 AND quote_item_id=$2`, account, draft.Items[0].ID).Scan(&candidates); err != nil {
				t.Fatal(err)
			}
			wantCount := 1
			if tc.editBefore {
				wantCount = 2
			}
			wantTotal := decimal.RequireFromString(tc.want).Mul(decimal.NewFromInt(100))
			if tc.discount {
				wantTotal = wantTotal.Mul(decimal.RequireFromString("0.9"))
			}
			if quantity != tc.want || count != wantCount || candidates != 1 || total != wantTotal.StringFixed(2) {
				t.Fatalf("quantity/items/alternatives/total=%s/%d/%d/%s", quantity, count, candidates, total)
			}
			if tc.editAfter {
				if _, err := repository.NewQuoteRepository().UpdateItem(ctx, e.db.CrossAccount(), account, draft.Version.ID, draft.Items[0].ID, domain.QuoteItemUpdate{Quantity: ptrDecimal("9")}); err != nil {
					t.Fatal(err)
				}
				if _, err := pipeline.SplitAppended(ctx, tenant, draft.RFQ.ID); !errors.Is(err, domain.ErrConflict) {
					t.Fatalf("split after seller edit = %v; want conflict", err)
				}
				var orderCount int
				var sourceOrder uuid.UUID
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM rfq WHERE account_id=$1`, account).Scan(&orderCount); err != nil {
					t.Fatal(err)
				}
				if err := e.db.CrossAccount().QueryRow(ctx, `SELECT rfq_id FROM rfq_attachment WHERE account_id=$1 AND id=$2`, account, source).Scan(&sourceOrder); err != nil {
					t.Fatal(err)
				}
				if orderCount != 1 || sourceOrder != draft.RFQ.ID {
					t.Fatal("conflicting split did not roll back its new order and source movement")
				}
				return
			}
			split, err := pipeline.SplitAppended(ctx, tenant, draft.RFQ.ID)
			if err != nil {
				t.Fatal(err)
			}
			e.dropDraft(t, split.ID)
			t.Cleanup(cleanupMaterial)
			splitWindow, err := windows.Get(ctx, e.db.CrossAccount(), account, split.ID)
			if err != nil || splitWindow == nil || !splitWindow.SellerSplit {
				t.Fatalf("split processing window=%+v, %v", splitWindow, err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT quantity::text FROM quote_item WHERE account_id=$1 AND id=$2`, account, draft.Items[0].ID).Scan(&quantity); err != nil {
				t.Fatal(err)
			}
			want := "2.00"
			if tc.editBefore {
				want = "7.00"
			}
			if quantity != want {
				t.Fatalf("original quantity after split=%s, want %s", quantity, want)
			}
			if tc.discount {
				requireTotal(t, e, draft.Version.ID, "200")
				if len(e.storedDiscounts(t, draft.Version.ID)) != 0 {
					t.Fatal("quantity discount survived after split reduced the quantity")
				}
			}
			if _, err := pipeline.FoldAttachmentBatch(ctx, tenant, split.ID, []domain.Content{domain.TextContent(tc.text)}, tc.text, 0, []uuid.UUID{source}); err != nil {
				t.Fatal(err)
			}
			if err := e.db.CrossAccount().QueryRow(ctx, `SELECT i.quantity::text FROM quote_item i JOIN quote_version v ON v.id=i.version_id JOIN quote q ON q.id=v.quote_id WHERE q.account_id=$1 AND q.rfq_id=$2`, account, split.ID).Scan(&quantity); err != nil {
				t.Fatal(err)
			}
			if quantity != decimal.RequireFromString(tc.quantity).StringFixed(2) {
				t.Fatalf("split quantity=%s", quantity)
			}
		})
	}
}

func ptrDecimal(value string) *decimal.Decimal {
	quantity := decimal.RequireFromString(value)
	return &quantity
}

func TestRFQQuantityAccumulation_ConsecutiveMessagesAndPartialRetry(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Consecutive materials")
	channel := e.seedIntakeChannel(t, account, branch)
	tenant := domain.Tenant{AccountID: account, BranchID: branch}
	rfqID := uuid.New()
	if _, err := repository.NewRFQRepository().Create(ctx, e.db.CrossAccount(), account, domain.NewRFQ{ID: &rfqID, BranchID: branch, ChannelID: channel, Status: domain.RFQStatusReceived}); err != nil {
		t.Fatal(err)
	}
	product := e.seedProduct(t, account, "Hidrofugo 20 kg", "HID-20")
	e.stock(t, account, branch, product)
	e.embedOn(t, product, 0, 1)
	// Product teardown must follow the generated quote's teardown.
	e.dropDraft(t, rfqID)
	t.Cleanup(func() {
		e.mustCleanup(t, `DELETE FROM rfq_intake_window WHERE account_id=$1`, account)
		e.mustCleanup(t, `DELETE FROM rfq_attachment WHERE account_id=$1`, account)
	})
	texts := []string{"2 baldes de hidrofugo de 20 kg", "Agregá otros 2 baldes de hidrofugo de 20 kg", "Sumale 1 balde de hidrofugo de 20 kg"}
	unit := "balde"
	line := func(index int, qty string) domain.ExtractedRFQLine {
		return domain.ExtractedRFQLine{RequestedDescription: texts[index], Quantity: decimal.RequireFromString(qty), Unit: &unit, Source: domain.QuantitySourceExplicit, QuantityRationale: "Explicit quantity"}
	}
	windows, attachments := repository.NewRFQIntakeWindowRepository(), repository.NewRFQAttachmentRepository()
	at := time.Now().Add(-time.Minute)
	if err := windows.Open(ctx, e.db.CrossAccount(), domain.NewIntakeWindow{AccountID: account, BranchID: branch, RFQID: rfqID, ChannelID: channel, SenderID: conversationSender, OpenedAt: at, ClosesAt: at}); err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, id := range ids {
		if err := attachments.CreateInboundBatch(ctx, e.db.CrossAccount(), account, branch, rfqID, []domain.NewRetainedAttachment{{ID: id, Type: domain.AttachmentTypeText, StorageKey: "qa/" + id.String(), Status: domain.AttachmentProcessingDone}}); err != nil {
			t.Fatal(err)
		}
	}
	axes := map[string]int{texts[0]: 0, texts[1]: 0, texts[2]: 0}
	pipeline := e.pipeline(t, quantityContentExtractor{stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(0, "2"), line(1, "2")}}}, axes).
		WithIntakeWindows(windows, attachments, repository.NewInboundChannelMessageRepository(), nil)
	blocks := []domain.Content{domain.TextContent(texts[0]), domain.TextContent(texts[1])}
	for range 2 {
		if _, err := pipeline.FoldAttachmentBatch(ctx, tenant, rfqID, blocks, texts[0]+"\n"+texts[1], 0, ids[:2]); err != nil {
			t.Fatal(err)
		}
	}
	assertQuantity := func(want string) {
		t.Helper()
		var count int
		var quantity string
		if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*), sum(i.quantity)::text FROM quote_item i JOIN quote_version v ON v.id=i.version_id JOIN quote q ON q.id=v.quote_id WHERE q.account_id=$1 AND q.rfq_id=$2`, account, rfqID).Scan(&count, &quantity); err != nil {
			t.Fatal(err)
		}
		if count != 1 || quantity != want {
			t.Fatalf("items/quantity=%d/%s, want 1/%s", count, quantity, want)
		}
	}
	assertQuantity("4.00")
	var originalLines int
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*) FROM quote_ai_generation_item WHERE account_id=$1`, account).Scan(&originalLines); err != nil {
		t.Fatal(err)
	}
	if originalLines != 2 {
		t.Fatalf("original AI lines=%d; want both proposals preserved", originalLines)
	}
	pipeline = e.pipeline(t, quantityContentExtractor{stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(2, "1")}}}, axes).
		WithIntakeWindows(windows, attachments, repository.NewInboundChannelMessageRepository(), nil)
	blocks = []domain.Content{domain.TextContent(texts[1]), domain.TextContent(texts[2])}
	for range 2 {
		if _, err := pipeline.FoldAttachmentBatch(ctx, tenant, rfqID, blocks, texts[1]+"\n"+texts[2], 0, ids[1:]); err != nil {
			t.Fatal(err)
		}
	}
	assertQuantity("5.00")
	foreignAccount, foreignBranch := e.seedAccount(t, "Foreign material owner")
	for _, other := range []domain.Tenant{{AccountID: foreignAccount, BranchID: foreignBranch}, {AccountID: account, BranchID: foreignBranch}} {
		if _, err := pipeline.FoldAttachmentBatch(ctx, other, rfqID, blocks, "", 0, ids[1:]); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("foreign scope fold=%v", err)
		}
	}
}

func TestRFQQuantityAccumulation_AddsToTheExistingProduct(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "Accumulated quantities")
	channel := e.seedIntakeChannel(t, account, branch)
	product := e.seedProduct(t, account, "Hidrofugo 20 kg", "HID-20")
	e.stock(t, account, branch, product)
	e.embedOn(t, product, 0, 1)
	unit := "balde"
	line := func(text, quantity string) domain.ExtractedRFQLine {
		return domain.ExtractedRFQLine{RequestedDescription: text, Quantity: decimal.RequireFromString(quantity), Unit: &unit,
			Source: domain.QuantitySourceExplicit, QuantityRationale: "Cantidad explícita del cliente"}
	}
	first, added := "2 baldes de hidrofugo de 20 kg", "Agregá otros 2 baldes de hidrofugo de 20 kg"
	axes := map[string]int{first: 0, added: 0}
	seller := e.seedUser(t, account, domain.UserRoleAdmin)
	tenant := domain.Tenant{AccountID: account, BranchID: branch, UserID: seller.ID, Role: domain.UserRoleAdmin}
	draft, err := e.pipeline(t, stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(first, "2")}}, axes).
		CreateTextDraft(ctx, tenant, domain.TextRFQDraftInput{ChannelID: channel, RawText: first})
	if err != nil {
		t.Fatal(err)
	}
	e.dropDraft(t, draft.RFQ.ID)
	pipeline := e.pipeline(t, quantityContentExtractor{stagedExtractor{kind: domain.RFQMessageOrder, lines: []domain.ExtractedRFQLine{line(added, "2")}}}, axes)
	if _, err := pipeline.FoldAttachmentsIntoQuote(ctx, tenant, draft.RFQ.ID,
		[]domain.Content{domain.TextContent(first), domain.TextContent(added)}, first+"\n"+added, 1); err != nil {
		t.Fatal(err)
	}
	var count int
	var quantity string
	var itemID uuid.UUID
	if err := e.db.CrossAccount().QueryRow(ctx, `SELECT count(*), sum(quantity)::text, min(id::text)::uuid FROM quote_item WHERE account_id=$1 AND version_id=$2`, account, draft.Version.ID).Scan(&count, &quantity, &itemID); err != nil {
		t.Fatal(err)
	}
	if count != 1 || quantity != "4.00" || itemID != draft.Items[0].ID {
		t.Fatalf("items/quantity/id=%d/%s/%s; want one original line with quantity 4", count, quantity, itemID)
	}
}
