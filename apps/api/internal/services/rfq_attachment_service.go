package services

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"mime"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/utils/spreadsheet"
)

// rfqAttachmentRepo is the persistence this service needs.
type rfqAttachmentRepo interface {
	ListByRFQ(ctx context.Context, q repository.Querier, accountID, branchID, rfqID uuid.UUID) ([]domain.RFQAttachment, error)
	Create(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, in domain.NewRFQAttachment) (*domain.RFQAttachment, error)
	MarkProcessed(ctx context.Context, q repository.Querier, accountID, attachmentID uuid.UUID, extractedText *string, status domain.AttachmentProcessingStatus, processedAt time.Time) error
	MarkPending(ctx context.Context, q repository.Querier, accountID, attachmentID uuid.UUID) error
}

// RFQAttachmentService stores the files an RFQ arrived with and hands back links to them.
type RFQAttachmentService struct {
	db          *repository.DB
	attachments rfqAttachmentRepo
	storage     domain.ObjectStorage
	cfg         config.StorageConfig
	now         func() time.Time
	// These are only needed by the sweep that reads stored files, so they arrive through
	// WithStoredReading rather than the constructor every caller uses.
	transcriber        domain.Transcriber
	maxTextCharacters  int
	maxSpreadsheetRows int
	media              whatsAppMediaMaterializer
	vocabulary         func(ctx context.Context, accountID uuid.UUID) string
}

// NewRFQAttachmentService builds an RFQAttachmentService. A nil now means time.Now.
func NewRFQAttachmentService(
	db *repository.DB, attachments rfqAttachmentRepo, storage domain.ObjectStorage,
	cfg config.StorageConfig, now func() time.Time,
) *RFQAttachmentService {
	if now == nil {
		now = time.Now
	}
	return &RFQAttachmentService{db: db, attachments: attachments, storage: storage, cfg: cfg, now: now}
}

// List returns the RFQ's attachments, each with a link that serves it until the link expires.
func (s *RFQAttachmentService) List(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID,
) ([]domain.AttachmentLink, error) {
	if err := requireBranch(tenant, "an RFQ's attachments"); err != nil {
		return nil, err
	}

	var stored []domain.RFQAttachment
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var listErr error
		stored, listErr = s.readForLinks(ctx, q, tenant, rfqID)
		return listErr
	})
	if err != nil {
		return nil, err
	}

	return s.signLinks(ctx, stored)
}

func (s *RFQAttachmentService) readForLinks(ctx context.Context, q repository.Querier, tenant domain.Tenant, rfqID uuid.UUID) ([]domain.RFQAttachment, error) {
	return s.attachments.ListByRFQ(ctx, q, tenant.AccountID, tenant.BranchID, rfqID)
}

func (s *RFQAttachmentService) signLinks(ctx context.Context, stored []domain.RFQAttachment) ([]domain.AttachmentLink, error) {
	// Signing runs outside the transaction: the local adapter touches the filesystem and the
	// bucket one signs in memory, and neither belongs inside a database transaction.
	links := make([]domain.AttachmentLink, 0, len(stored))
	for _, attachment := range stored {
		// A file never stored, or one WhatsApp still holds, is listed without a link rather than
		// failing the whole order's list: the seller still sees it arrived and how it ended.
		if attachment.StorageKey == nil || *attachment.StorageKey == "" ||
			strings.HasPrefix(*attachment.StorageKey, domain.WhatsAppMediaKeyPrefix) {
			links = append(links, domain.AttachmentLink{Attachment: attachment})
			continue
		}
		link, err := s.linkFor(ctx, attachment)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, nil
}

// Upload stores one file for an RFQ and records the reference. The file is refused for its type
// or its size before anything is stored; the object key leads with the account, so one account's
// file is not addressable from another. Returns domain.ErrNotFound when the RFQ is not this
// caller's.
func (s *RFQAttachmentService) Upload(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, file domain.AttachmentUpload,
) (*domain.AttachmentLink, error) {
	if err := requireBranch(tenant, "an RFQ's attachments"); err != nil {
		return nil, err
	}
	// Normalized once, so the format lookup and the type the object is stored with agree.
	file.ContentType = normalizeContentType(file.ContentType)
	format, err := s.acceptedFormat(file)
	if err != nil {
		return nil, err
	}
	content := bufio.NewReader(file.Content)
	head, _ := content.Peek(spreadsheet.SniffLength)
	if err := refuseLegacyExcel(format, head); err != nil {
		return nil, err
	}
	file.Content = content

	attachmentID := uuid.New()
	key := attachmentKey(tenant.AccountID, rfqID, attachmentID, format.Extension)
	// The object first, the row second: a failed insert then leaves an unreferenced object,
	// which is invisible, where the reverse leaves a link a screen renders with nothing behind it.
	if err := s.storage.Upload(ctx, key, file.ContentType, file.Content); err != nil {
		return nil, err
	}

	var stored *domain.RFQAttachment
	err = s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var createErr error
		stored, createErr = s.attachments.Create(ctx, q, tenant.AccountID, tenant.BranchID,
			domain.NewRFQAttachment{
				ID:         attachmentID,
				RFQID:      rfqID,
				Type:       format.Type,
				StorageKey: key,
			})
		return createErr
	})
	if err != nil {
		return nil, err
	}

	link, err := s.linkFor(ctx, *stored)
	if err != nil {
		return nil, err
	}
	return &link, nil
}

/*
 * StoreForRFQ keeps the file an order arrived as, already read into memory by the intake, and
 * records what was read out of it. The intake has validated the type and the size and needs
 * the same bytes for the model, so this takes the buffer rather than a reader and skips the
 * checks Upload makes for a file arriving on its own.
 */
func (s *RFQAttachmentService) StoreForRFQ(
	ctx context.Context, tenant domain.Tenant, rfqID uuid.UUID, file domain.AttachmentUpload,
	data []byte, extractedText string,
) (uuid.UUID, error) {
	return s.storeForRFQ(ctx, tenant, rfqID, file, data, extractedText, false)
}

// StorePendingForRFQ durably queues a validated public upload for the attachment sweep.
func (s *RFQAttachmentService) StorePendingForRFQ(ctx context.Context, tenant domain.Tenant,
	rfqID uuid.UUID, file domain.AttachmentUpload, data []byte,
) (uuid.UUID, error) {
	return s.storeForRFQ(ctx, tenant, rfqID, file, data, "", true)
}

func (s *RFQAttachmentService) storeForRFQ(ctx context.Context, tenant domain.Tenant,
	rfqID uuid.UUID, file domain.AttachmentUpload, data []byte, extractedText string, pending bool,
) (uuid.UUID, error) {
	format, ok := domain.AttachmentFormatFor(normalizeContentType(file.ContentType))
	if !ok {
		return uuid.Nil, domain.WithCode(domain.CodeUnsupportedFileType, fmt.Errorf(
			"%w: %q is not an accepted file type", domain.ErrInvalidInput, file.ContentType))
	}

	attachmentID := uuid.New()
	key := attachmentKey(tenant.AccountID, rfqID, attachmentID, format.Extension)
	if err := s.storage.Upload(ctx, key, file.ContentType, bytes.NewReader(data)); err != nil {
		return uuid.Nil, err
	}

	var text *string
	if trimmed := strings.TrimSpace(extractedText); trimmed != "" {
		text = &trimmed
	}
	err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		if _, err := s.attachments.Create(ctx, q, tenant.AccountID, tenant.BranchID,
			domain.NewRFQAttachment{
				ID:         attachmentID,
				RFQID:      rfqID,
				Type:       format.Type,
				StorageKey: key,
			}); err != nil {
			return err
		}
		if pending {
			return nil
		}
		return s.attachments.MarkProcessed(ctx, q, tenant.AccountID, attachmentID, text,
			domain.AttachmentProcessingDone, s.now())
	})
	if err != nil {
		return uuid.Nil, err
	}
	return attachmentID, nil
}

/*
 * ReturnToQueue hands a stored attachment back to the sweep. The intake closes a file out as read
 * the moment it stores it, which is right when the request goes on to interpret it — and wrong
 * when the request runs out of budget first. The file is stored and readable either way, so the
 * order is not failed: it waits for the sweep, which has the longer budget and no caller holding
 * a connection open.
 */
func (s *RFQAttachmentService) ReturnToQueue(
	ctx context.Context, tenant domain.Tenant, attachmentID uuid.UUID,
) error {
	return s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		return s.attachments.MarkPending(ctx, q, tenant.AccountID, attachmentID)
	})
}

// acceptedFormat refuses a file whose type is not accepted or whose size is over the limit,
// before any of it is stored.
func (s *RFQAttachmentService) acceptedFormat(file domain.AttachmentUpload) (domain.AttachmentFormat, error) {
	if file.Size <= 0 {
		return domain.AttachmentFormat{}, fmt.Errorf("%w: the file is empty", domain.ErrInvalidInput)
	}
	if file.Size > s.cfg.MaxFileSize {
		return domain.AttachmentFormat{}, fmt.Errorf(
			"%w: the file is %d bytes and the limit is %d",
			domain.ErrTooLarge, file.Size, s.cfg.MaxFileSize)
	}
	format, ok := domain.AttachmentFormatFor(file.ContentType)
	if !ok {
		return domain.AttachmentFormat{}, domain.WithCode(domain.CodeUnsupportedFileType, fmt.Errorf(
			"%w: %q is not an accepted file type, which are: %s",
			domain.ErrInvalidInput, file.ContentType,
			strings.Join(domain.AcceptedAttachmentContentTypes(), ", ")))
	}
	return format, nil
}

// linkFor signs a link for one stored attachment.
func (s *RFQAttachmentService) linkFor(
	ctx context.Context, attachment domain.RFQAttachment,
) (domain.AttachmentLink, error) {
	if attachment.StorageKey == nil {
		return domain.AttachmentLink{}, fmt.Errorf("%w: attachment %s has no stored file",
			domain.ErrNotFound, attachment.ID)
	}
	// Read before signing, so the deadline reported is never later than the one signed into
	// the link: a client refreshing early costs nothing, one refreshing late gets a 403.
	expiresAt := s.now().Add(s.cfg.SignedURLExpiry)
	url, err := s.storage.GenerateSignedURL(ctx, *attachment.StorageKey, s.cfg.SignedURLExpiry)
	if err != nil {
		return domain.AttachmentLink{}, err
	}
	return domain.AttachmentLink{Attachment: attachment, URL: url, ExpiresAt: expiresAt}, nil
}

// attachmentKey puts the account at the front of the object key, so tenant isolation is visible
// in the file's own path and a key built for one account cannot name another's.
func attachmentKey(accountID, rfqID, attachmentID uuid.UUID, extension string) string {
	return path.Join("accounts", accountID.String(), "rfqs", rfqID.String(),
		attachmentID.String()+"."+extension)
}

// normalizeContentType drops the parameters a browser appends, so "text/csv; charset=utf-8"
// resolves to the same format as "text/csv".
func normalizeContentType(raw string) string {
	parsed, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return strings.TrimSpace(strings.ToLower(raw))
	}
	return parsed
}
