package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/thec1oud/billing/internal/infra/messaging"
	invoicestatemachine "github.com/thec1oud/billing/internal/invoice/statemachine"
	"github.com/thec1oud/billing/internal/ppi"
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
	smRepo *repository.PostgresRepository,
) func(context.Context, ppi.DBTX, int64, string, json.RawMessage) error {
	return func(ctx context.Context, tx ppi.DBTX, invoiceID int64, actionName string, params json.RawMessage) error {
		instance, err := smRepo.GetInstanceBySubject(
			ctx,
			tx,
			"invoice",
			strconv.FormatInt(invoiceID, 10),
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
