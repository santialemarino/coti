package domain

import (
	"io"
	"slices"
	"time"

	"github.com/google/uuid"
)

// AttachmentType is the kind of file an RFQ arrived with. The multi-format engine reads each
// kind differently, which is why the kind is stored rather than derived on the way out.
type AttachmentType string

const (
	AttachmentTypeImage       AttachmentType = "IMAGE"
	AttachmentTypePDF         AttachmentType = "PDF"
	AttachmentTypeSpreadsheet AttachmentType = "SPREADSHEET"
	AttachmentTypeAudio       AttachmentType = "AUDIO"
	AttachmentTypeText        AttachmentType = "TEXT"
	AttachmentTypeOther       AttachmentType = "OTHER"
)

// AttachmentProcessingStatus is how far the multi-format engine has got with one attachment.
// Storing a file leaves it PENDING; nothing in the storage layer advances it.
type AttachmentProcessingStatus string

const (
	AttachmentProcessingPending    AttachmentProcessingStatus = "PENDING"
	AttachmentProcessingProcessing AttachmentProcessingStatus = "PROCESSING"
	AttachmentProcessingDone       AttachmentProcessingStatus = "DONE"
	AttachmentProcessingFailed     AttachmentProcessingStatus = "FAILED"
)

// AttachmentFormat is one accepted upload format: the kind it is stored as and the extension
// the object key ends in. The extension comes from here and never from the client's filename.
type AttachmentFormat struct {
	Type      AttachmentType
	Extension string
}

// attachmentFormats is the closed set of formats an RFQ attachment may be. A content type
// outside it is refused before any byte is stored.
var attachmentFormats = map[string]AttachmentFormat{
	"image/jpeg":      {AttachmentTypeImage, "jpg"},
	"image/png":       {AttachmentTypeImage, "png"},
	"image/webp":      {AttachmentTypeImage, "webp"},
	"image/heic":      {AttachmentTypeImage, "heic"},
	"application/pdf": {AttachmentTypePDF, "pdf"},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": {AttachmentTypeSpreadsheet, "xlsx"},
	// Windows labels a .csv with the legacy Excel type; a real .xls is refused by its bytes.
	"application/vnd.ms-excel": {AttachmentTypeSpreadsheet, "csv"},
	"text/csv":                 {AttachmentTypeSpreadsheet, "csv"},
	"audio/mpeg":               {AttachmentTypeAudio, "mp3"},
	"audio/mp4":                {AttachmentTypeAudio, "m4a"},
	"audio/ogg":                {AttachmentTypeAudio, "ogg"},
	"audio/wav":                {AttachmentTypeAudio, "wav"},
	"audio/webm":               {AttachmentTypeAudio, "webm"},
	"text/plain":               {AttachmentTypeText, "txt"},
}

// AttachmentFormatFor resolves a content type to the format it is stored as, reporting false
// for anything outside the accepted set. The parameters a browser appends — "; charset=utf-8"
// — are the caller's to strip.
func AttachmentFormatFor(contentType string) (AttachmentFormat, bool) {
	format, ok := attachmentFormats[contentType]
	return format, ok
}

// AcceptedAttachmentContentTypes lists every accepted content type, for an error a client can
// act on rather than a bare refusal. Sorted, because map order would reword the same refusal on
// every request.
func AcceptedAttachmentContentTypes() []string {
	types := make([]string, 0, len(attachmentFormats))
	for contentType := range attachmentFormats {
		types = append(types, contentType)
	}
	slices.Sort(types)
	return types
}

// RFQAttachment is one file an RFQ arrived with. The bytes live in object storage; this row
// holds the reference and what the engine has made of it.
type RFQAttachment struct {
	ID        uuid.UUID
	AccountID uuid.UUID
	RFQID     uuid.UUID
	Type      AttachmentType
	// StorageKey is the object key, held in the file_url column. A key rather than a URL
	// because every link this layer hands out expires, and the reference must not.
	StorageKey       *string
	ExtractedText    *string
	ProcessingStatus AttachmentProcessingStatus
	CreatedAt        time.Time
	ProcessedAt      *time.Time
	OriginalFilename *string
}

// ClaimedAttachment is one attachment the sweep has taken for processing. It carries the branch
// its RFQ belongs to, which the attachment row does not hold and the work downstream needs: a job
// runs as the owner across every account, and everything it calls is still branch-scoped.
type ClaimedAttachment struct {
	ID        uuid.UUID
	AccountID uuid.UUID
	BranchID  uuid.UUID
	// ChannelID is the channel the order arrived through, whose credentials fetch a file a
	// provider still holds.
	ChannelID uuid.UUID
	RFQID     uuid.UUID
	Type      AttachmentType
	// StorageKey is empty on a row whose file never landed, which the sweep fails rather than
	// retries — there is nothing to read and no later run will find one.
	StorageKey string
	// CreatedAt orders the material of an order that arrived with several files, so the model
	// reads a photo and the recording explaining it in the order they were sent.
	CreatedAt time.Time
}

// AttachmentFoldOutcome is what the sweep did with the material an order's files carried, once it
// had read them. It is a report, not a state: nothing is stored under these names.
type AttachmentFoldOutcome string

const (
	// AttachmentFoldedIntoDraft means the material reached a draft nobody had reviewed yet.
	AttachmentFoldedIntoDraft AttachmentFoldOutcome = "FOLDED_INTO_DRAFT"
	// AttachmentHeldForSeller means the quote was already past review, so the file is stored and
	// surfaced and folding it in is the seller's own action.
	AttachmentHeldForSeller AttachmentFoldOutcome = "HELD_FOR_SELLER"
	// AttachmentReadNoMaterials means the model read the material and found no lines in it.
	AttachmentReadNoMaterials AttachmentFoldOutcome = "READ_NO_MATERIALS"
	// AttachmentUnreadable means nothing the order carried could be read at all, so no model ran.
	AttachmentUnreadable AttachmentFoldOutcome = "UNREADABLE"
	// AttachmentFiledAsNonOrder means what a WhatsApp sender wrote named no material, so it was kept
	// as a message that is not an order and the order it opened was removed.
	AttachmentFiledAsNonOrder AttachmentFoldOutcome = "FILED_AS_NON_ORDER"
)

// NewRFQAttachment is the input for recording a stored file against an RFQ.
type NewRFQAttachment struct {
	ID               uuid.UUID
	RFQID            uuid.UUID
	Type             AttachmentType
	StorageKey       string
	OriginalFilename *string
}

// NewRetainedAttachment is one original file retained during an inbound message transaction.
type NewRetainedAttachment struct {
	ID               uuid.UUID                  `json:"id"`
	Type             AttachmentType             `json:"type"`
	StorageKey       string                     `json:"storage_key"`
	OriginalFilename *string                    `json:"original_filename"`
	Status           AttachmentProcessingStatus `json:"status"`
	ExtractedText    *string                    `json:"extracted_text"`
}

// AttachmentUpload is one file offered for an RFQ. Size is what the transport reported, so it
// is checked before a single byte reaches storage.
type AttachmentUpload struct {
	ContentType string
	Size        int64
	Content     io.Reader
}

// AttachmentLink is one attachment paired with a link that serves it until the link expires.
type AttachmentLink struct {
	Attachment RFQAttachment
	URL        string
	ExpiresAt  time.Time
}
