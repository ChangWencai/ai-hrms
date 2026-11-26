package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

func testEnvelope(t *testing.T) Envelope {
	t.Helper()
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatalf("NewUUID() error = %v", err)
	}
	return Envelope{
		TenantID:         7,
		EventID:          eventID,
		Source:           SourceForType("com.aihr.attendance.leave_application.submitted.v1"),
		Type:             "com.aihr.attendance.leave_application.submitted.v1",
		AggregateVersion: 3,
		EventVersion:     1,
		Time:             time.Date(2026, 11, 26, 8, 30, 0, 0, time.UTC),
		Data:             types.JSON([]byte("{\"leaveApplicationId\":\"la_1\"}")),
	}
}

func TestSubjectAndSourceDerivation(t *testing.T) {
	eventType := "com.aihr.workflow.task.completed.v1"
	if got := SubjectForType(eventType); got != "hr.v1.workflow.task.completed" {
		t.Fatalf("SubjectForType() = %q", got)
	}
	if got := SourceForType(eventType); got != "urn:aihr:workflow" {
		t.Fatalf("SourceForType() = %q", got)
	}
}

func TestCloudEventRoundTrip(t *testing.T) {
	envelope := testEnvelope(t)
	event := envelope.ToCloudEvent()
	if event.SpecVersion != "1.0" || event.DataContentType != "application/json" {
		t.Fatalf("unexpected cloud event attributes: %+v", event)
	}
	if event.TenantID != "t_7" {
		t.Fatalf("tenant attribute = %q, want t_7", event.TenantID)
	}
	if event.Subject != "hr.v1.attendance.leave_application.submitted" {
		t.Fatalf("subject = %q", event.Subject)
	}
	raw, err := event.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	parsed, err := ParseCloudEvent(raw)
	if err != nil {
		t.Fatalf("ParseCloudEvent() error = %v", err)
	}
	if parsed.TenantID != envelope.TenantID || parsed.EventID != envelope.EventID || parsed.Type != envelope.Type {
		t.Fatalf("round trip mismatch: %+v", parsed)
	}
	if parsed.AggregateVersion != 3 {
		t.Fatalf("aggregateVersion = %d", parsed.AggregateVersion)
	}
}

func TestValidateRejectsIncompleteEnvelope(t *testing.T) {
	cases := []Envelope{
		{},
		{TenantID: 1, Type: "x", AggregateVersion: 1, Data: types.JSON([]byte("{}"))},
		{TenantID: 1, EventID: mustUUID(t), Source: "urn:aihr:x", Type: "x", AggregateVersion: 1},
	}
	for _, envelope := range cases {
		if err := envelope.Validate(); err == nil {
			t.Fatalf("Validate(%+v) accepted an incomplete envelope", envelope)
		}
	}
}

func TestMemoryBrokerDeliversAndPropagatesErrors(t *testing.T) {
	broker := NewMemoryBroker()
	defer func() { _ = broker.Close() }()
	envelope := testEnvelope(t)
	typeof := envelope.Type
	var received []string
	if err := broker.Subscribe(context.Background(), SubjectForType(typeof), "notification", "notification", func(_ context.Context, message Message) error {
		received = append(received, message.Subject)
		return nil
	}); err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	if err := broker.Publish(context.Background(), envelope); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	if len(received) != 1 {
		t.Fatalf("received %d messages, want 1", len(received))
	}

	handlerErr := errors.New("consumer failed")
	if err := broker.Subscribe(context.Background(), SubjectForType(typeof), "ai", "ai", func(context.Context, Message) error {
		return handlerErr
	}); err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	if err := broker.Publish(context.Background(), envelope); !errors.Is(err, handlerErr) {
		t.Fatalf("Publish() error = %v, want consumer error", err)
	}
}

func mustUUID(t *testing.T) types.UUID {
	t.Helper()
	value, err := types.NewUUID()
	if err != nil {
		t.Fatalf("NewUUID() error = %v", err)
	}
	return value
}

func TestCloudEventJSONShape(t *testing.T) {
	event := testEnvelope(t).ToCloudEvent()
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	for _, key := range []string{"specversion", "id", "source", "type", "time", "datacontenttype", "tenantid", "aggregateversion", "eventversion", "data"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("cloud event is missing %q", key)
		}
	}
}
