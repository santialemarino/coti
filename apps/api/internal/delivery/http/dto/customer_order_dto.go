package dto

import (
	"github.com/google/uuid"
	"time"
)

// CustomerOrderResponse is an authorized request with its latest published delivery reference.
type CustomerOrderResponse struct {
	ID            uuid.UUID `json:"id"`
	BranchName    string    `json:"branch_name"`
	ReceivedAt    time.Time `json:"received_at"`
	Status        string    `json:"status"`
	OriginalText  string    `json:"original_text"`
	DeliveryToken *string   `json:"delivery_token"`
	// Reference, Total, Currency and ExpiresAt describe the quote sent, null until there is one.
	Reference *int       `json:"reference"`
	Total     *string    `json:"total"`
	Currency  *string    `json:"currency"`
	ExpiresAt *time.Time `json:"expires_at"`
	// BranchWhatsApp and BranchEmail are where the customer writes to the branch; null when it has none.
	BranchWhatsApp *string `json:"branch_whatsapp"`
	BranchEmail    *string `json:"branch_email"`
}
