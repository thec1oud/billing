package subscriber

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thec1oud/billing/internal/infra/logger"
	invoicemodel "github.com/thec1oud/billing/internal/invoice/model"
	invoicesvc "github.com/thec1oud/billing/internal/invoice/service"
	attemptsvc "github.com/thec1oud/billing/internal/payment_attempt/service"
	"github.com/thec1oud/billing/internal/ppi"
	eventmodel "github.com/thec1oud/billing/internal/shared/eventstore/model"
	"github.com/thec1oud/billing/internal/shared/money"
)

type InvoiceSubscriber struct {
	db         *pgxpool.Pool
	invoiceSvc *invoicesvc.Service
	attemptSvc *attemptsvc.Service
	log        *slog.Logger
}

func NewInvoiceSubscriber(
	db *pgxpool.Pool,
	invoiceSvc *invoicesvc.Service,
	attemptSvc *attemptsvc.Service,
) *InvoiceSubscriber {
	return &InvoiceSubscriber{
		db:         db,
		invoiceSvc: invoiceSvc,
		attemptSvc: attemptSvc,
		log:        logger.ForComponent("invoice_subscriber"),
	}
}

// HandlePaymentWebhook is designed to be registered via ppi/subscriber.RegisterModuleSubscriber
func (s *InvoiceSubscriber) HandlePaymentWebhook(ctx context.Context, payload ppi.ProviderWebhookPayload) error {
	// We only care about successful payments to transition the invoice to paid.
	if payload.Status != ppi.WebhookPaymentSucceeded {
		return nil
	}

	// 1. Find the PaymentAttempt to get the associated InvoiceID
	attempt, err := s.attemptSvc.GetAttemptByInternalTxID(ctx, s.db, payload.InternalTxID)
	if err != nil {
		s.log.Error("Failed to fetch payment attempt for webhook", logger.Err(err))
		return fmt.Errorf("fetch payment attempt: %w", err)
	}

	invoice, err := s.invoiceSvc.GetInvoice(ctx, attempt.InvoiceID)
	if err != nil {
		return fmt.Errorf("fetch invoice for payment webhook: %w", err)
	}
	amountPaid, amountDue, err := calculatePaymentBalances(invoice, payload.Amount)
	if err != nil {
		return err
	}

	// We use the actor "system" since this is triggered by an automated webhook.
	actor := eventmodel.Actor{Type: "system", ID: "ppi_webhook"}

	err = s.invoiceSvc.PayInvoice(
		ctx,
		actor,
		attempt.InvoiceID,
		amountPaid,
		amountDue,
		payload.OccurredAt,
	)
	if err != nil {
		s.log.Error("Failed to trigger PayInvoice transition", logger.Err(err))
		return fmt.Errorf("trigger invoice payment: %w", err)
	}

	s.log.Info("Successfully triggered invoice payment via webhook", slog.Int64("invoice_id", attempt.InvoiceID))
	return nil
}

func calculatePaymentBalances(invoice invoicemodel.Invoice, payment money.Money) (money.Money, money.Money, error) {
	if payment.Currency != invoice.Currency {
		return money.Money{}, money.Money{}, fmt.Errorf(
			"payment webhook currency %s does not match invoice currency %s",
			payment.Currency,
			invoice.Currency,
		)
	}
	if payment.AmountMinor != invoice.AmountDue.AmountMinor {
		return money.Money{}, money.Money{}, fmt.Errorf(
			"payment webhook amount %d does not match invoice amount due %d",
			payment.AmountMinor,
			invoice.AmountDue.AmountMinor,
		)
	}

	amountPaid, err := invoice.AmountPaid.Add(payment)
	if err != nil {
		return money.Money{}, money.Money{}, fmt.Errorf("calculate invoice amount paid: %w", err)
	}
	amountDue, err := invoice.AmountDue.Subtract(payment)
	if err != nil {
		return money.Money{}, money.Money{}, fmt.Errorf("calculate invoice amount due: %w", err)
	}
	return amountPaid, amountDue, nil
}
