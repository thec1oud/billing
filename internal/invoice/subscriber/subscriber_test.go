package subscriber

import (
	"testing"

	invoicemodel "github.com/thec1oud/billing/internal/invoice/model"
	"github.com/thec1oud/billing/internal/shared/money"
)

func TestCalculatePaymentBalances(t *testing.T) {
	invoice := invoicemodel.Invoice{
		Currency:   "ETB",
		AmountPaid: money.MustNew(100, "ETB"),
		AmountDue:  money.MustNew(900, "ETB"),
	}

	amountPaid, amountDue, err := calculatePaymentBalances(invoice, money.MustNew(900, "ETB"))
	if err != nil {
		t.Fatal(err)
	}
	if amountPaid.AmountMinor != 1000 {
		t.Fatalf("expected amount paid 1000, got %d", amountPaid.AmountMinor)
	}
	if amountDue.AmountMinor != 0 {
		t.Fatalf("expected amount due 0, got %d", amountDue.AmountMinor)
	}
}

func TestCalculatePaymentBalancesRejectsMismatchedPayment(t *testing.T) {
	invoice := invoicemodel.Invoice{
		Currency:   "ETB",
		AmountPaid: money.MustZero("ETB"),
		AmountDue:  money.MustNew(900, "ETB"),
	}

	tests := []struct {
		name    string
		payment money.Money
	}{
		{name: "amount", payment: money.MustNew(899, "ETB")},
		{name: "currency", payment: money.MustNew(900, "USD")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := calculatePaymentBalances(invoice, tt.payment); err == nil {
				t.Fatal("expected mismatched webhook payment to be rejected")
			}
		})
	}
}
