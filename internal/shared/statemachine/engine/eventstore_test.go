package engine

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/thec1oud/billing/internal/shared/statemachine/model"
)

func TestValidateEventStore(t *testing.T) {
	bundle := model.DefinitionBundle{
		Meta: model.DefinitionMeta{DefinitionID: uuid.New()},
		Transitions: []model.Transition{{
			FromState:     "PENDING",
			EventName:     "activate",
			EmitEventType: "billing.account.activated",
		}},
	}

	err := (&Engine{}).validateEventStore(bundle)
	if err == nil {
		t.Fatal("expected validation to fail when an emitted event has no event store")
	}
	if !strings.Contains(err.Error(), "no event store is configured") {
		t.Fatalf("unexpected validation error: %v", err)
	}

	bundle.Transitions[0].EmitEventType = ""
	if err := (&Engine{}).validateEventStore(bundle); err != nil {
		t.Fatalf("definition without emitted events should not require an event store: %v", err)
	}
}
