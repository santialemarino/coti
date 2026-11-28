package services

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type rfqIntakeWindows interface {
	Get(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (*domain.IntakeWindow, error)
}

type rfqIntakeAttachments interface {
	DeleteTextOnly(ctx context.Context, q repository.Querier, accountID, rfqID uuid.UUID) (bool, error)
}

// rfqIntake is what the RFQ engine needs of the WhatsApp intake window.
type rfqIntake struct {
	windows     rfqIntakeWindows
	attachments rfqIntakeAttachments
}

// WithIntakeWindows lets the engine file a gathered order that named no material as a message that
// is not an order.
func (s *RFQService) WithIntakeWindows(windows rfqIntakeWindows,
	attachments rfqIntakeAttachments,
) *RFQService {
	s.intake = &rfqIntake{windows: windows, attachments: attachments}
	return s
}

// fileIntakeNonOrder keeps what a gathered WhatsApp order's sender wrote as messages that are not
// an order, and removes the order, when it named no material and carried no file: a greeting or a
// question, not a failed order. It reports false, changing nothing, for any other order.
func (s *RFQService) fileIntakeNonOrder(ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
	kind domain.RFQMessageKind,
) (bool, error) {
	store, storeOK := s.inboundMessages.(rfqNonOrderStore)
	deleter, deleterOK := s.rfqs.(rfqUnworkedDeleter)
	if s.intake == nil || !storeOK || !deleterOK {
		return false, nil
	}
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		window, err := s.intake.windows.Get(ctx, q, tenant.AccountID, rfqID)
		if err != nil || window == nil {
			return errOrderNotFiled(err)
		}
		textOnly, err := s.intake.attachments.DeleteTextOnly(ctx, q, tenant.AccountID, rfqID)
		if err != nil || !textOnly {
			return errOrderNotFiled(err)
		}
		message, err := store.DetachNonOrder(ctx, q, tenant.AccountID, tenant.BranchID, rfqID,
			domain.InboundMessageKindFor(kind))
		if err != nil || message == nil {
			return errOrderNotFiled(err)
		}
		deleted, err := deleter.DeleteUnworked(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
		if err != nil || !deleted {
			return errOrderNotFiled(err)
		}
		return nil
	})
	if errors.Is(err, errRFQAlreadyWorked) {
		return false, nil
	}
	return err == nil, err
}

// errOrderNotFiled rolls the filing back: with err, as a failure; without, as an order to keep.
func errOrderNotFiled(err error) error {
	if err != nil {
		return err
	}
	return errRFQAlreadyWorked
}
