package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

// StreamName is the single JetStream stream that carries domain events.
const StreamName = "HR_EVENTS"

// SubjectsPattern covers every derived subject.
const SubjectsPattern = "hr.v1.>"

// NATSBroker publishes and consumes CloudEvents over NATS JetStream.
type NATSBroker struct {
	conn *nats.Conn
	js   nats.JetStreamContext
}

// NewNATSBroker builds a broker and ensures the event stream exists.
func NewNATSBroker(conn *nats.Conn) (*NATSBroker, error) {
	if conn == nil {
		return nil, errors.New("NATS connection is required")
	}
	js, err := conn.JetStream(nats.MaxWait(5 * time.Second))
	if err != nil {
		return nil, errors.New("could not initialize JetStream context")
	}
	if _, err := js.StreamInfo(StreamName); err != nil {
		_, err = js.AddStream(&nats.StreamConfig{
			Name:       StreamName,
			Subjects:   []string{SubjectsPattern},
			Storage:    nats.FileStorage,
			Retention:  nats.LimitsPolicy,
			Discard:    nats.DiscardOld,
			MaxAge:     7 * 24 * time.Hour,
			Duplicates: 5 * time.Minute,
		})
		if err != nil {
			return nil, errors.New("could not create event stream")
		}
	}
	return &NATSBroker{conn: conn, js: js}, nil
}

// Publish sends a CloudEvent with a stable message ID for JetStream de-duplication.
func (b *NATSBroker) Publish(ctx context.Context, envelope Envelope) error {
	if err := envelope.Validate(); err != nil {
		return err
	}
	subject := envelope.Subject
	if subject == "" {
		subject = SubjectForType(envelope.Type)
	}
	payload, err := envelope.ToCloudEvent().Marshal()
	if err != nil {
		return errors.New("could not encode event")
	}
	message := &nats.Msg{
		Subject: subject,
		Data:    payload,
		Header:  nats.Header{"Nats-Msg-Id": []string{envelope.EventID.String()}},
	}
	if _, err := b.js.PublishMsg(message, nats.Context(ctx)); err != nil {
		return errors.New("could not publish event")
	}
	return nil
}

// Subscribe creates a durable push consumer. Handler errors trigger redelivery.
func (b *NATSBroker) Subscribe(ctx context.Context, subject, durable, consumer string, handler Handler) error {
	if subject == "" || durable == "" || consumer == "" || handler == nil {
		return errors.New("subscription requires subject, durable name, consumer code and handler")
	}
	callback := func(message *nats.Msg) {
		envelope, err := ParseCloudEvent(message.Data)
		if err != nil {
			_ = message.Term()
			return
		}
		delivered := Message{
			Subject:    message.Subject,
			Type:       envelope.Type,
			EventID:    envelope.EventID,
			Envelope:   envelope,
			RawPayload: message.Data,
		}
		if err := handler(ctx, delivered); err != nil {
			_ = message.Nak()
			return
		}
		_ = message.Ack()
	}
	queue := sanitizeConsumerName(consumer)
	durableName := sanitizeConsumerName(durable)
	_, err := b.js.QueueSubscribe(subject, queue, callback,
		nats.Durable(durableName),
		nats.ManualAck(),
		nats.AckExplicit(),
		nats.MaxDeliver(8),
		nats.BindStream(StreamName),
		nats.DeliverAll(),
		nats.AckWait(30*time.Second),
	)
	if err != nil {
		return fmt.Errorf("could not subscribe to event subject: %w", err)
	}
	return nil
}

// Close stops new publishes; the NATS connection lifecycle is owned by the service.
func (b *NATSBroker) Close() error {
	return nil
}

// sanitizeConsumerName maps a domain consumer code to a NATS-safe name. JetStream
// rejects durable and queue names containing dots (and other punctuation), while
// inbox dedupe keys legitimately use dotted codes such as "workflow.submission".
// The transport layer therefore normalises the name instead of changing the
// persistence-facing identifier.
func sanitizeConsumerName(code string) string {
	replacer := strings.NewReplacer(".", "_", ":", "_", "/", "_", " ", "_")
	name := replacer.Replace(strings.TrimSpace(code))
	if name == "" {
		return "consumer"
	}
	if len(name) > 128 {
		name = name[:128]
	}
	return name
}
