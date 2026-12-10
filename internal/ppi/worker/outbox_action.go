package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/thec1oud/billing/internal/infra/messaging"
	invoicestatemachine "github.com/thec1oud/billing/internal/invoice/statemachine"
	attemptsvc "github.com/thec1oud/billing/internal/payment_attempt/service"
	"github.com/thec1oud/billing/internal/ppi"
	eventmodel "github.com/thec1oud/billing/internal/shared/eventstore/model"
	"github.com/thec1oud/billing/internal/shared/sqlcgen"
	sm_model "github.com/thec1oud/billing/internal/shared/statemachine/model"
	"github.com/thec1oud/billing/internal/shared/statemachine/repository"
)

type PublishWebhookPayload struct {
	RoutingKey         string          `json:"routing_key"`
	Payload            json.RawMessage `json:"payload,omitempty"`
	PayloadFromContext bool            `json:"payload_from_context,omitempty"`
}

type PublishWebhookAction struct {
	broker messaging.Broker
}

func NewPublishWebhookAction(broker messaging.Broker) *PublishWebhookAction {
	return &PublishWebhookAction{broker: broker}
}

func NewWebhookOutboxEnqueuer(
	attempts *attemptsvc.Service,
	smRepo *repository.PostgresRepository,
) func(context.Context, ppi.DBTX, string, json.RawMessage) error {
	return func(ctx context.Context, tx ppi.DBTX, actionName string, params json.RawMessage) error {
		var publishPayload PublishWebhookPayload
		if err := json.Unmarshal(params, &publishPayload); err != nil {
			return fmt.Errorf("decode webhook outbox payload: %w", err)
		}
		var webhookPayload ppi.ProviderWebhookPayload
		if err := json.Unmarshal(publishPayload.Payload, &webhookPayload); err != nil {
			return fmt.Errorf("decode provider webhook payload: %w", err)
		}
		attempt, err := attempts.GetAttemptByInternalTxID(ctx, tx, webhookPayload.InternalTxID)
		if err != nil {
			return fmt.Errorf("find payment attempt for webhook outbox: %w", err)
		}
		instance, err := smRepo.GetInstanceBySubject(
			ctx,
			tx,
			eventmodel.AggregateInvoice.String(),
			strconv.FormatInt(attempt.InvoiceID, 10),
			sm_model.MachineType(invoicestatemachine.InvoiceMachineType),
		)
		if err != nil {
			return fmt.Errorf("find invoice state machine for webhook outbox: %w", err)
		}
		if err := smRepo.InsertOutboxRow(ctx, tx, instance.InstanceID, nil, nil, actionName, params); err != nil {
			return fmt.Errorf("enqueue webhook publish action: %w", err)
		}
		return nil
	}
}

func (a *PublishWebhookAction) Name() string {
	return "PublishWebhook"
}

func (a *PublishWebhookAction) Execute(ctx context.Context, db sqlcgen.DBTX, ec *sm_model.ExecutionContext, params json.RawMessage) error {
	var p PublishWebhookPayload
	if err := json.Unmarshal(params, &p); err != nil {
		return fmt.Errorf("failed to unmarshal publish webhook params: %w", err)
	}
	if p.RoutingKey == "" {
		return fmt.Errorf("publish webhook routing key is required")
	}
	if a.broker == nil {
		return fmt.Errorf("publish webhook broker is not configured")
	}
	if p.PayloadFromContext {
		if ec == nil || !json.Valid(ec.Context) {
			return fmt.Errorf("publish webhook execution context is missing valid JSON")
		}
		p.Payload = ec.Context
	} else if !json.Valid(p.Payload) {
		return fmt.Errorf("publish webhook payload must be valid JSON")
	}

	if err := a.broker.PublishEvent(ctx, p.RoutingKey, p.Payload); err != nil {
		return fmt.Errorf("failed to publish webhook to broker: %w", err)
	}

	return nil
}
