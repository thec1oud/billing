package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Status string

const (
	StatusPendingVerification Status = "PENDING_VERIFICATION"
	StatusActive              Status = "ACTIVE"
	StatusSuspended           Status = "SUSPENDED"
	StatusClosed              Status = "CLOSED"
)

type PaymentTypeCode string

const (
	PaymentTypeCard        PaymentTypeCode = "card"
	PaymentTypeBank        PaymentTypeCode = "bank"
	PaymentTypeMobileMoney PaymentTypeCode = "mobile_money"
)

// Valid reports whether the payment type matches a supported database payment type.
func (t PaymentTypeCode) Valid() bool {
	switch t {
	case PaymentTypeCard, PaymentTypeBank, PaymentTypeMobileMoney:
		return true
	default:
		return false
	}
}

var (
	ErrNotFound               = errors.New("account not found")
	ErrInvalidStateTransition = errors.New("invalid account state transition")
	ErrClosed                 = errors.New("account is closed")
	ErrDuplicateExternalID    = errors.New("account external id already exists")
	ErrInvalidPaymentMethod   = errors.New("invalid payment method")
	ErrDuplicatePaymentMethod = errors.New("payment method already exists")
)

// Account is a database-backed account. AccountID is a PostgreSQL BIGINT identity.
type Account struct {
	AccountID        int64           `json:"id"`
	ExternalID       string          `json:"external_id,omitempty"`
	Status           Status          `json:"status"`
	Currency         string          `json:"currency"`
	Timezone         string          `json:"timezone,omitempty"`
	Locale           string          `json:"locale,omitempty"`
	NetTerms         int16           `json:"net_terms"`
	DunningProfileID *int64          `json:"dunning_profile_id,omitempty"`
	TaxIdentifiers   json.RawMessage `json:"tax_identifiers,omitempty"`
	BillingAddress   json.RawMessage `json:"billing_address,omitempty"`
	ComplianceFlags  json.RawMessage `json:"compliance_flags,omitempty"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	PaymentMethods   []string        `json:"payment_methods,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
}

type CreateInput struct {
	ExternalID       string          `json:"external_id,omitempty"`
	Currency         string          `json:"currency"`
	Timezone         string          `json:"timezone,omitempty"`
	Locale           string          `json:"locale,omitempty"`
	NetTerms         int16           `json:"net_terms,omitempty"`
	DunningProfileID *int64          `json:"dunning_profile_id,omitempty"`
	TaxIdentifiers   json.RawMessage `json:"tax_identifiers,omitempty"`
	BillingAddress   json.RawMessage `json:"billing_address,omitempty"`
	ComplianceFlags  json.RawMessage `json:"compliance_flags,omitempty"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
}

// AddPaymentMethodInput captures validated payment method details attached to an account.
type AddPaymentMethodInput struct {
	PaymentMethodID string `json:"payment_method_id"`
	ProviderCode    string `json:"provider_code"`
	PaymentTypeCode string `json:"payment_type_code"`
}

// Validate normalizes and checks required fields for attaching a payment method.
func (in *AddPaymentMethodInput) Validate() error {
	in.PaymentMethodID = strings.TrimSpace(in.PaymentMethodID)
	in.ProviderCode = strings.ToLower(strings.TrimSpace(in.ProviderCode))
	in.PaymentTypeCode = strings.ToLower(strings.TrimSpace(in.PaymentTypeCode))

	if in.PaymentMethodID == "" {
		return fmt.Errorf("%w: payment_method_id is required", ErrInvalidPaymentMethod)
	}
	if in.ProviderCode == "" {
		return fmt.Errorf("%w: provider_code is required", ErrInvalidPaymentMethod)
	}
	if !PaymentTypeCode(in.PaymentTypeCode).Valid() {
		return fmt.Errorf("%w: payment_type_code must be card, bank, or mobile_money", ErrInvalidPaymentMethod)
	}
	return nil
}
