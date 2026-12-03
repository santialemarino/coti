package services

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type rfqDetailReader interface {
	ReadHeader(context.Context, repository.Querier, uuid.UUID, domain.RfqListItem, *domain.RfqDetail) error
	ReadQuote(context.Context, repository.Querier, *domain.RfqDetail, bool, bool, bool) error
}

// WithDetailReader configures batched reads for the seller detail.
func (s *RFQService) WithDetailReader(reader rfqDetailReader) *RFQService {
	s.detailReader = reader
	return s
}

func (s *RFQService) readDetailHeader(ctx context.Context, q repository.Querier, tenant domain.Tenant, detail *domain.RfqDetail) error {
	order := detail.Rfq
	if s.detailReader != nil {
		return s.detailReader.ReadHeader(ctx, q, tenant.AccountID, order, detail)
	}
	quote, err := s.quotes.GetByRFQID(ctx, q, tenant.AccountID, order.ID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	detail.Quote = quote
	source, err := s.rfqs.GetByID(ctx, q, tenant.AccountID, order.BranchID, order.ID)
	if err != nil {
		return err
	}
	detail.OriginalText = source.RawText
	detail.RFQStatusChanges, err = s.rfqs.ListStatusChanges(ctx, q, tenant.AccountID, order.BranchID, order.ID)
	return err
}

func (s *RFQService) readQuoteDetail(ctx context.Context, q repository.Querier, tenant domain.Tenant, detail *domain.RfqDetail) error {
	if s.detailReader == nil {
		if err := s.readQuoteDetailSerial(ctx, q, tenant, detail); err != nil {
			return err
		}
	} else if err := s.detailReader.ReadQuote(ctx, q, detail, s.sends != nil, s.clientActions != nil, s.discounts != nil); err != nil {
		return err
	}
	if detail.Version != nil && s.discounts == nil {
		detail.Discounts = []domain.QuoteDiscount{}
	}
	return nil
}

func (s *RFQService) readQuoteDetailSerial(ctx context.Context, q repository.Querier, tenant domain.Tenant, detail *domain.RfqDetail) error {
	quote := detail.Quote
	var err error
	detail.QuoteStatusChanges, err = s.quotes.ListStatusChanges(ctx, q, tenant.AccountID, quote.BranchID, quote.ID)
	if err != nil {
		return err
	}
	if s.sends != nil {
		detail.Deliveries, err = s.sends.ListByQuote(ctx, q, tenant.AccountID, quote.BranchID, quote.ID)
		if err != nil {
			return err
		}
	}
	if s.clientActions != nil {
		detail.ClientActions, err = s.clientActions.ListByQuote(ctx, q, tenant.AccountID, quote.BranchID, quote.ID)
		if err != nil {
			return err
		}
	}
	if quote.CurrentVersionID == nil {
		return nil
	}
	version, err := s.quotes.ReadCurrentVersion(ctx, q, tenant.AccountID, quote.BranchID, quote.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || version == nil {
		return err
	}
	detail.Version = version
	detail.Items, err = s.quotes.ListItemsWithProduct(ctx, q, tenant.AccountID, version.ID)
	if err != nil {
		return err
	}
	itemIDs := make([]uuid.UUID, 0, len(detail.Items))
	for _, item := range detail.Items {
		itemIDs = append(itemIDs, item.ID)
	}
	detail.Alternatives, err = s.quotes.ListAlternativesByItemIDs(ctx, q, tenant.AccountID, itemIDs)
	if err != nil {
		return err
	}
	if s.discounts != nil {
		detail.Discounts, err = s.discounts.ListByVersionID(ctx, q, tenant.AccountID, version.ID)
	}
	return err
}
