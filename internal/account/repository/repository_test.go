package repository

import (
	"errors"
	"testing"

	"github.com/thec1oud/billing/internal/account/model"
)

func TestAddPaymentMethod_ValidatesInputBeforeDatabaseAccess(t *testing.T) {
	r := New(nil)
	cases := []struct {
		name      string
		accountID int64
		in        model.AddPaymentMethodInput
	}{
		{
			name:      "zero account id",
			accountID: 0,
			in: model.AddPaymentMethodInput{
				PaymentMethodID: "pm_live_1",
				ProviderCode:    "chapa",
				PaymentTypeCode: "mobile_money",
			},
		},
		{
			name:      "missing payment method id",
			accountID: 1,
			in: model.AddPaymentMethodInput{
				ProviderCode:    "chapa",
				PaymentTypeCode: "mobile_money",
			},
		},
		{
			name:      "missing provider code",
			accountID: 1,
			in: model.AddPaymentMethodInput{
				PaymentMethodID: "pm_live_1",
				PaymentTypeCode: "card",
			},
		},
		{
			name:      "unsupported payment type",
			accountID: 1,
			in: model.AddPaymentMethodInput{
				PaymentMethodID: "pm_live_1",
				ProviderCode:    "stripe",
				PaymentTypeCode: "crypto",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := r.AddPaymentMethod(t.Context(), nil, tc.accountID, tc.in)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if tc.accountID > 0 && !errors.Is(err, model.ErrInvalidPaymentMethod) {
				t.Fatalf("expected ErrInvalidPaymentMethod, got %v", err)
			}
		})
	}
}

func TestLockAccountForUpdate_InvalidAccountID(t *testing.T) {
	r := New(nil)
	_, err := r.LockAccountForUpdate(t.Context(), nil, 0)
	if err == nil {
		t.Fatal("expected error for account ID <= 0, got nil")
	}
}
