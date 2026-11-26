package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Message is a delivered broker message.
type Message struct {
	Subject    string
	Type       string
	EventID    types.UUID
	Envelope   Envelope
	RawPayload []byte
}

// Handler consumes one message. Returning an error triggers redelivery.
type Handler func(ctx context.Context, message Message) error

// Broker publishes and consumes domain events.
type Broker interface {
	Publish(ctx context.Context, envelope Envelope) error
	Subscribe(ctx context.Context, subject, durable, consumer string, handler Handler) error
	Close() error
}

// MemoryBroker is an in-process Broker used by tests and embedded local runs.
// Delivery is synchronous and handler errors are returned to the publisher.
type MemoryBroker struct {
	mu          sync.RWMutex
	subscribers map[string][]memorySubscription
	closed      bool
}

type memorySubscription struct {
	durable string
	handler Handler
}

// NewMemoryBroker builds an in-process broker.
func NewMemoryBroker() *MemoryBroker {
	return &MemoryBroker{subscribers: map[string][]memorySubscription{}}
}

// Publish delivers the event to matching subscriptions.
func (b *MemoryBroker) Publish(ctx context.Context, envelope Envelope) error {
	if err := envelope.Validate(); err != nil {
		return err
	}
	subject := envelope.Subject
	if subject == "" {
		subject = SubjectForType(envelope.Type)
	}
	raw, err := envelope.ToCloudEvent().Marshal()
	if err != nil {
		return errors.New("could not encode event")
	}
	message := Message{Subject: subject, Type: envelope.Type, EventID: envelope.EventID, Envelope: envelope, RawPayload: raw}

	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return errors.New("broker is closed")
	}
	subscriptions := append([]memorySubscription(nil), b.subscribers[subject]...)
	for pattern, matched := range b.subscribers {
		if pattern == subject {
			continue
		}
		if matchesSubject(pattern, subject) {
			subscriptions = append(subscriptions, matched...)
		}
	}
	b.mu.RUnlock()

	for _, subscription := range subscriptions {
		if err := subscription.handler(ctx, message); err != nil {
			return err
		}
	}
	return nil
}

// matchesSubject supports NATS-style trailing wildcards (">" matches any
// remaining tokens, "hr.v1.*" matches a single token) and the legacy exact
// "hr.v1." group prefix.
func matchesSubject(pattern, subject string) bool {
	if pattern == "" {
		return false
	}
	if strings.HasSuffix(pattern, ".>") {
		return strings.HasPrefix(subject, strings.TrimSuffix(pattern, ">"))
	}
	if strings.HasSuffix(pattern, ".*") {
		prefix := strings.TrimSuffix(pattern, "*")
		if !strings.HasPrefix(subject, prefix) {
			return false
		}
		return !strings.Contains(strings.TrimPrefix(subject, prefix), ".")
	}
	if pattern == "hr.v1." {
		return strings.HasPrefix(subject, "hr.v1.")
	}
	return false
}

// Subscribe registers an in-process subscription.
func (b *MemoryBroker) Subscribe(_ context.Context, subject, durable, _ string, handler Handler) error {
	if handler == nil {
		return errors.New("handler is required")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errors.New("broker is closed")
	}
	b.subscribers[subject] = append(b.subscribers[subject], memorySubscription{durable: durable, handler: handler})
	return nil
}

// Close releases broker resources.
func (b *MemoryBroker) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	b.subscribers = map[string][]memorySubscription{}
	return nil
}

// ParseCloudEvent decodes a wire payload into an envelope for consumers.
func ParseCloudEvent(raw []byte) (Envelope, error) {
	var event CloudEvent
	if err := json.Unmarshal(raw, &event); err != nil {
		return Envelope{}, errors.New("event payload is not valid CloudEvents JSON")
	}
	if event.SpecVersion != CloudEventsSpecVersion || event.ID == "" || event.Type == "" {
		return Envelope{}, errors.New("event is missing required CloudEvents attributes")
	}
	eventID, err := types.ParseUUID(event.ID)
	if err != nil {
		return Envelope{}, errors.New("event ID is malformed")
	}
	tenantID, err := parseTenant(event.TenantID)
	if err != nil {
		return Envelope{}, err
	}
	var correlationID, causationID types.UUID
	if event.CorrelationID != "" {
		if correlationID, err = types.ParseUUID(event.CorrelationID); err != nil {
			return Envelope{}, errors.New("event correlation ID is malformed")
		}
	}
	if event.CausationID != "" {
		if causationID, err = types.ParseUUID(event.CausationID); err != nil {
			return Envelope{}, errors.New("event causation ID is malformed")
		}
	}
	occurredAt, err := time.Parse(time.RFC3339Nano, event.Time)
	if err != nil {
		return Envelope{}, errors.New("event time is malformed")
	}
	return Envelope{
		TenantID:         tenantID,
		EventID:          eventID,
		Source:           event.Source,
		Type:             event.Type,
		Subject:          event.Subject,
		Time:             occurredAt.UTC(),
		CorrelationID:    correlationID,
		CausationID:      causationID,
		AggregateVersion: event.AggregateVersion,
		EventVersion:     event.EventVersion,
		Data:             event.Data,
	}, nil
}

func parseTenant(encoded string) (uint64, error) {
	const prefix = "t_"
	if len(encoded) <= len(prefix) || encoded[:len(prefix)] != prefix {
		return 0, errors.New("event tenant is malformed")
	}
	value, err := strconv.ParseUint(encoded[len(prefix):], 36, 64)
	if err != nil || value == 0 {
		return 0, errors.New("event tenant is malformed")
	}
	return value, nil
}
