// Package messaging defines the CloudEvents envelope used on NATS JetStream and
// a broker abstraction so tests and embedded local development can run without
// infrastructure.
package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

const (
	// CloudEventsSpecVersion is the only supported CloudEvents version.
	CloudEventsSpecVersion = "1.0"
	// dataContentType is the JSON content type used for event data.
	dataContentType = "application/json"
	// subjectPrefix is prepended to every derived NATS subject.
	subjectPrefix = "hr.v1."
)

// Envelope is a domain event ready for publication.
type Envelope struct {
	TenantID         uint64
	EventID          types.UUID
	Source           string
	Type             string
	Subject          string
	Time             time.Time
	CorrelationID    types.UUID
	CausationID      types.UUID
	AggregateVersion uint64
	EventVersion     int
	Data             types.JSON
}

// Validate checks the envelope invariants required by consumers.
func (e Envelope) Validate() error {
	switch {
	case e.TenantID == 0:
		return errors.New("event tenant is required")
	case e.EventID.IsZero():
		return errors.New("event ID is required")
	case e.Source == "" || e.Type == "":
		return errors.New("event source and type are required")
	case e.AggregateVersion == 0:
		return errors.New("event aggregate version is required")
	case len(e.Data) == 0:
		return errors.New("event data is required")
	}
	return nil
}

// CloudEvent is the JSON representation published to the broker.
type CloudEvent struct {
	SpecVersion      string     `json:"specversion"`
	ID               string     `json:"id"`
	Source           string     `json:"source"`
	Type             string     `json:"type"`
	Subject          string     `json:"subject,omitempty"`
	Time             string     `json:"time"`
	DataContentType  string     `json:"datacontenttype"`
	TenantID         string     `json:"tenantid"`
	CorrelationID    string     `json:"correlationid,omitempty"`
	CausationID      string     `json:"causationid,omitempty"`
	AggregateVersion uint64     `json:"aggregateversion"`
	EventVersion     int        `json:"eventversion"`
	Data             types.JSON `json:"data"`
}

// ToCloudEvent converts the internal envelope into its wire representation.
func (e Envelope) ToCloudEvent() CloudEvent {
	eventVersion := e.EventVersion
	if eventVersion <= 0 {
		eventVersion = 1
	}
	subject := e.Subject
	if subject == "" {
		subject = SubjectForType(e.Type)
	}
	return CloudEvent{
		SpecVersion:      CloudEventsSpecVersion,
		ID:               e.EventID.String(),
		Source:           e.Source,
		Type:             e.Type,
		Subject:          subject,
		Time:             e.Time.UTC().Format(time.RFC3339Nano),
		DataContentType:  dataContentType,
		TenantID:         encodeTenant(e.TenantID),
		CorrelationID:    optionalUUID(e.CorrelationID),
		CausationID:      optionalUUID(e.CausationID),
		AggregateVersion: e.AggregateVersion,
		EventVersion:     eventVersion,
		Data:             e.Data,
	}
}

func optionalUUID(value types.UUID) string {
	if value.IsZero() {
		return ""
	}
	return value.String()
}

func encodeTenant(tenantID uint64) string {
	return "t_" + formatBase36(tenantID)
}

func formatBase36(value uint64) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	if value == 0 {
		return "0"
	}
	buffer := make([]byte, 0, 13)
	for value > 0 {
		buffer = append(buffer, alphabet[value%36])
		value /= 36
	}
	for left, right := 0, len(buffer)-1; left < right; left, right = left+1, right-1 {
		buffer[left], buffer[right] = buffer[right], buffer[left]
	}
	return string(buffer)
}

// SubjectForType derives the low-cardinality NATS subject for an event type.
// Example: com.aihr.attendance.leave_application.submitted.v1 becomes
// hr.v1.attendance.leave_application.submitted.
func SubjectForType(eventType string) string {
	trimmed := strings.TrimPrefix(eventType, "com.aihr.") + "."
	if index := strings.LastIndex(trimmed, ".v"); index > 0 && isVersionSuffix(strings.TrimSuffix(trimmed[index+2:], ".")) {
		trimmed = trimmed[:index]
	}
	return subjectPrefix + strings.TrimSuffix(trimmed, ".")
}

func isVersionSuffix(raw string) bool {
	if raw == "" {
		return false
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// SourceForType derives the CloudEvents source for an event type.
func SourceForType(eventType string) string {
	trimmed := strings.TrimPrefix(eventType, "com.aihr.")
	domain := trimmed
	if index := strings.Index(trimmed, "."); index > 0 {
		domain = trimmed[:index]
	}
	if domain == "" || domain == trimmed && strings.Contains(trimmed, " ") {
		domain = "platform"
	}
	return "urn:aihr:" + domain
}

// Marshal encodes the CloudEvent for the wire.
func (e CloudEvent) Marshal() ([]byte, error) {
	return json.Marshal(e)
}

// Publisher publishes a domain event to the broker.
type Publisher interface {
	Publish(ctx context.Context, envelope Envelope) error
}
