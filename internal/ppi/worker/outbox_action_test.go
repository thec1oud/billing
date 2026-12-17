package worker

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/thec1oud/billing/internal/shared/statemachine/model"
)

type recordingBroker struct {
	routingKey string
	body       []byte
}

func (*recordingBroker) InitTopology(context.Context) error { return nil }
func (b *recordingBroker) PublishEvent(_ context.Context, routingKey string, body []byte) error {
	b.routingKey = routingKey
	b.body = append([]byte(nil), body...)
	return nil
}
func (*recordingBroker) RegisterConsumerGroup(
	context.Context,
	string,
	[]string,
	func(context.Context, []byte) error,
) error {
	return nil
}
func (*recordingBroker) Close() error { return nil }

func TestPublishWebhookAction_PublishesExecutionContext(t *testing.T) {
	broker := &recordingBroker{}
	action := NewPublishWebhookAction(broker)
	params := json.RawMessage(`{"routing_key":"invoice.paid","payload_from_context":true}`)
	ec := &model.ExecutionContext{Context: json.RawMessage(`{"invoice_id":42}`)}

	if err := action.Execute(context.Background(), nil, ec, params); err != nil {
		t.Fatalf("execute action: %v", err)
	}
	if broker.routingKey != "invoice.paid" {
		t.Fatalf("expected invoice.paid routing key, got %q", broker.routingKey)
	}
	if string(broker.body) != string(ec.Context) {
		t.Fatalf("expected execution context payload %s, got %s", ec.Context, broker.body)
	}
}
