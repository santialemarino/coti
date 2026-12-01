package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// foldHarness is an rfqHarness with the order row the sweep reads before anything else.
func foldHarness(status domain.RFQStatus) *rfqHarness {
	h := newRFQHarness([]domain.ExtractedRFQLine{
		explicitLine("20 bolsas de cemento", "20", "bolsa", "lo pidió así"),
	})
	h.rfqs.rfqRow = &domain.RFQ{ID: testRFQID, AccountID: testAccountID, BranchID: testBranchID,
		ChannelID: testChannelID, Status: status}
	return h
}

func TestFoldAttachmentsIntoQuote_GivesTheExtractorReferenceContextWithoutPrices(t *testing.T) {
	h := foldHarness(domain.RFQStatusGenerated)
	h.quotes.quoteByID = &domain.Quote{ID: testQuoteID, RFQID: testRFQID, CurrentStatus: domain.QuoteStatusDraft}
	h.quotes.currentVersionData = &domain.QuoteVersion{ID: testVersionID, QuoteID: testQuoteID}
	product, unit := uuid.New(), "balde"
	h.quotes.itemsByVersionID = []domain.QuoteItem{{ID: uuid.New(), ProductID: &product, RequestedDescription: "Hidrofugo 20 kg", Quantity: decimal.NewFromInt(2), Unit: &unit, UnitPriceSnapshot: decimal.NewNullDecimal(decimal.RequireFromString("98765.43"))}}
	if _, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(), testRFQID, materialBlocks(), "20 bolsas de cemento", 0); err != nil {
		t.Fatal(err)
	}
	blocks := h.extractor.blocks
	if len(blocks) != 2 || !strings.Contains(blocks[0].Text, "Existing draft materials (context only)") || !strings.Contains(blocks[0].Text, "Hidrofugo 20 kg") || strings.Contains(blocks[0].Text, "98765") || blocks[1].Text != "20 bolsas de cemento" {
		t.Fatalf("extractor blocks=%+v", blocks)
	}
}

func materialBlocks() []domain.Content {
	return []domain.Content{domain.TextContent("20 bolsas de cemento")}
}

/*
 * The closed rule: the engine never rewrites a quote a seller has reviewed. From QUOTED on, a file
 * arriving late is stored and surfaced and folding it in is the seller's own action — and if the
 * quote is SENT, rewriting it would change what the client is reading at a public URL right now.
 *
 * The model must not even run: deciding this costs one query, and an extraction nobody may use is
 * paid for either way.
 */
func TestFoldAttachmentsIntoQuote_DoesNotRewriteAQuotePastReview(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.QuoteStatus{domain.QuoteStatusQuoted, domain.QuoteStatusSent,
		domain.QuoteStatusAccepted, domain.QuoteStatusRejected,
		domain.QuoteStatusChangeRequested} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			h := foldHarness(domain.RFQStatusGenerated)
			h.quotes.quoteByID = &domain.Quote{ID: testQuoteID, RFQID: testRFQID,
				CurrentStatus: status}

			outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
				testRFQID, materialBlocks(), "20 bolsas de cemento", 0)
			if err != nil {
				t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
			}
			if outcome != domain.AttachmentHeldForSeller {
				t.Errorf("outcome = %q, want the file held for the seller", outcome)
			}
			if h.extractor.calls != 0 {
				t.Errorf("extractor ran %d times, want none for a reviewed quote",
					h.extractor.calls)
			}
			if len(h.quotes.versions) != 0 {
				t.Errorf("wrote %d versions, want none", len(h.quotes.versions))
			}
		})
	}
}

// Archiving is something the seller did, so an archived draft is not fed either — a background
// write that reopened it would be the sweep overruling them.
func TestFoldAttachmentsIntoQuote_DoesNotWriteIntoAnArchivedDraft(t *testing.T) {
	t.Parallel()
	h := foldHarness(domain.RFQStatusGenerated)
	archived := time.Now()
	h.quotes.quoteByID = &domain.Quote{ID: testQuoteID, RFQID: testRFQID,
		CurrentStatus: domain.QuoteStatusDraft, ArchivedAt: &archived}

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
		testRFQID, materialBlocks(), "20 bolsas de cemento", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
	}
	if outcome != domain.AttachmentHeldForSeller {
		t.Errorf("outcome = %q, want the file held for the seller", outcome)
	}
	if len(h.quotes.versions) != 0 {
		t.Errorf("wrote %d versions into an archived quote, want none", len(h.quotes.versions))
	}
}

// An order whose pipeline never produced a quote gets one from what its files carried — the
// ordinary case for a file that arrived after a failed ingest.
func TestFoldAttachmentsIntoQuote_DraftsAQuoteForAnOrderThatHasNone(t *testing.T) {
	t.Parallel()
	h := foldHarness(domain.RFQStatusReceived)

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
		testRFQID, materialBlocks(), "20 bolsas de cemento", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
	}
	if outcome != domain.AttachmentFoldedIntoDraft {
		t.Errorf("outcome = %q, want the material folded into a draft", outcome)
	}
	if scope := h.extractor.scope; scope.AccountID != testAccountID ||
		scope.RFQID == nil || *scope.RFQID != testRFQID {
		t.Errorf("extraction scope = %+v, want it under the order being folded", scope)
	}
	if len(h.quotes.created) != 1 {
		t.Fatalf("created %d quotes, want one", len(h.quotes.created))
	}
	if h.quotes.created[0].CurrentStatus != domain.QuoteStatusDraft {
		t.Errorf("quote status = %q, want DRAFT", h.quotes.created[0].CurrentStatus)
	}
	// A sweep is not a person, so nothing it writes is attributed to the seller who owns the order.
	if h.quotes.created[0].SellerID != nil {
		t.Errorf("seller = %v, want none recorded for a background sweep",
			h.quotes.created[0].SellerID)
	}
}

/*
 * An order that already has an unreviewed draft gets the new material's lines added to that draft,
 * never a second quote nor a second draft version: rfq → quote is one to one and a quote keeps a
 * single draft. Only the material after the earlier readings is extracted, since the draft's lines
 * came from those already.
 */
func TestFoldAttachmentsIntoQuote_AddsTheNewLinesToTheExistingDraft(t *testing.T) {
	t.Parallel()
	h := foldHarness(domain.RFQStatusGenerated)
	h.quotes.quoteByID = &domain.Quote{ID: testQuoteID, RFQID: testRFQID,
		CurrentStatus: domain.QuoteStatusDraft}
	h.quotes.currentVersionData = &domain.QuoteVersion{ID: testVersionID, QuoteID: testQuoteID,
		VersionNumber: 1, Currency: domain.DefaultCurrency}
	blocks := []domain.Content{domain.TextContent("10 bolsas de cal"),
		domain.TextContent("20 bolsas de cemento")}

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
		testRFQID, blocks, "10 bolsas de cal\n\n20 bolsas de cemento", 1)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
	}
	if outcome != domain.AttachmentFoldedIntoDraft {
		t.Errorf("outcome = %q, want the material folded into the draft", outcome)
	}
	if len(h.quotes.created) != 0 || len(h.quotes.versions) != 0 {
		t.Fatalf("created %d quotes and %d versions, want none — the draft takes the lines",
			len(h.quotes.created), len(h.quotes.versions))
	}
	if len(h.quotes.itemBatches) != 1 || len(h.quotes.itemBatches[0]) != 1 {
		t.Fatalf("item batches = %v, want the new line added once", h.quotes.itemBatches)
	}
	if got := h.extractor.blocks; len(got) != 1 || got[0].Text != "20 bolsas de cemento" {
		t.Errorf("extracted from %#v, want only the new material", got)
	}
}

/*
 * An order whose files were all unreadable never reaches the model, and the order stops looking
 * like it is still being worked: FAILED is what tells a seller to load it by hand.
 */
func TestFoldAttachmentsIntoQuote_FailsAnOrderItCouldReadNothingFor(t *testing.T) {
	t.Parallel()
	h := foldHarness(domain.RFQStatusReceived)

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
		testRFQID, nil, "", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
	}
	if outcome != domain.AttachmentUnreadable {
		t.Errorf("outcome = %q, want the order reported unreadable", outcome)
	}
	if h.extractor.calls != 0 {
		t.Errorf("extractor ran %d times, want none with nothing to read", h.extractor.calls)
	}
	if len(h.rfqs.updatedStatus) != 1 || h.rfqs.updatedStatus[0] != domain.RFQStatusFailed {
		t.Errorf("rfq statuses = %v, want the order moved to FAILED", h.rfqs.updatedStatus)
	}
}

// A file nobody could read does not undo a quote that already exists, so an order that has one is
// left exactly where it was.
func TestFoldAttachmentsIntoQuote_LeavesAnOrderThatAlreadyHasAQuoteAlone(t *testing.T) {
	t.Parallel()
	h := foldHarness(domain.RFQStatusGenerated)
	h.quotes.quoteByID = &domain.Quote{ID: testQuoteID, RFQID: testRFQID,
		CurrentStatus: domain.QuoteStatusDraft}

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
		testRFQID, nil, "", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
	}
	if outcome != domain.AttachmentUnreadable {
		t.Errorf("outcome = %q, want the order reported unreadable", outcome)
	}
	if len(h.rfqs.updatedStatus) != 0 {
		t.Errorf("rfq statuses = %v, want the order left where it was", h.rfqs.updatedStatus)
	}
}

// The order is read before the model runs, and an order that does not belong to this tenant is
// refused there rather than after an extraction has been paid for.
func TestFoldAttachmentsIntoQuote_RefusesAnOrderItCannotRead(t *testing.T) {
	t.Parallel()
	h := newRFQHarness(nil)
	h.rfqs.rfqRowErr = domain.ErrNotFound

	if _, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(), uuid.New(),
		materialBlocks(), "cemento", 0); err == nil {
		t.Fatal("FoldAttachmentsIntoQuote() = nil, want the order lookup refused")
	}
	if h.extractor.calls != 0 {
		t.Errorf("extractor ran %d times, want none", h.extractor.calls)
	}
}

/*
 * The same "sin descarte silencioso" rule seen from the sweep: a line the catalog cannot answer
 * for reaches the draft flagged. A file that arrives on its own is the case where nobody is
 * watching the request, so a line dropped here is a line nobody ever learns was asked for.
 */
func TestFoldAttachmentsIntoQuote_FlagsAnAmbiguousLineRatherThanDroppingIt(t *testing.T) {
	t.Parallel()
	h := newRFQHarness([]domain.ExtractedRFQLine{
		explicitLine("cemento portland 50kg", "20", "bolsa", "lo pidió así"),
		explicitLine("lo de siempre para el contrapiso", "1", "", "no lo aclaró"),
	})
	h.rfqs.rfqRow = &domain.RFQ{ID: testRFQID, AccountID: testAccountID, BranchID: testBranchID,
		ChannelID: testChannelID, Status: domain.RFQStatusReceived}
	matched := testProductID
	h.matcher.matches = []domain.LineMatch{
		{ProductID: &matched, MatchStatus: domain.ItemMatchStatusMatched,
			Confidence: decimal.RequireFromString("0.9100")},
		{MatchStatus: domain.ItemMatchStatusNoMatch, Confidence: decimal.Zero},
	}

	outcome, err := h.service.FoldAttachmentsIntoQuote(context.Background(), rfqTenant(),
		testRFQID, materialBlocks(), "20 bolsas de cemento", 0)
	if err != nil {
		t.Fatalf("FoldAttachmentsIntoQuote() = %v, want no error", err)
	}
	if outcome != domain.AttachmentFoldedIntoDraft {
		t.Errorf("outcome = %q, want the material folded into a draft", outcome)
	}
	if len(h.quotes.itemBatches) != 1 || len(h.quotes.itemBatches[0]) != 2 {
		t.Fatalf("wrote %v item batches, want both lines kept", h.quotes.itemBatches)
	}
	// NO_MATCH is what every line is built as, so the matched line is what proves matching ran
	// and applied its decisions rather than leaving both at the default.
	if answered := h.quotes.itemBatches[0][0]; answered.MatchStatus != domain.ItemMatchStatusMatched ||
		answered.ProductID == nil || *answered.ProductID != testProductID {
		t.Fatalf("answered line = %q/%v, want MATCHED against the catalog product",
			answered.MatchStatus, answered.ProductID)
	}
	flagged := h.quotes.itemBatches[0][1]
	if flagged.MatchStatus != domain.ItemMatchStatusNoMatch || flagged.ProductID != nil {
		t.Errorf("ambiguous line = %q/%v, want NO_MATCH with nothing behind it",
			flagged.MatchStatus, flagged.ProductID)
	}
	if flagged.RequestedDescription != "lo de siempre para el contrapiso" {
		t.Errorf("ambiguous line = %q, want the client's own words kept",
			flagged.RequestedDescription)
	}
}
