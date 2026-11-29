package integration

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Subscription status values.
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
)

// Delivery outcome values recorded on a subscription.
const (
	DeliverySucceeded = "succeeded"
	DeliveryFailed    = "failed"
)

// Subscription is one outbound webhook target bound to webhook_subscriptions.
type Subscription struct {
	TenantID         uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID               uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	Name             string     `gorm:"column:name;size:128;not null"`
	TargetURL        string     `gorm:"column:target_url;size:512;not null"`
	SecretCiphertext []byte     `gorm:"column:secret_ciphertext"`
	EventTypesJSON   types.JSON `gorm:"column:event_types_json;type:text"`
	Status           string     `gorm:"column:status;size:24;not null;default:active"`
	LastEventAt      *time.Time `gorm:"column:last_event_at"`
	LastPublishedAt  *time.Time `gorm:"column:last_published_at"`
	LastOutboxID     uint64     `gorm:"column:last_outbox_id;not null;default:0"`
	LastStatus       *string    `gorm:"column:last_status;size:24"`
	LastError        *string    `gorm:"column:last_error;size:512"`
	LastDeliveredAt  *time.Time `gorm:"column:last_delivered_at"`
	Version          uint64     `gorm:"column:version;not null;default:1"`
	CreatedAt        time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt        time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Subscription) TableName() string { return "webhook_subscriptions" }

// Event is the delivered payload shape.
type Event struct {
	EventID       string `json:"eventId"`
	EventType     string `json:"eventType"`
	EventVersion  int    `json:"eventVersion"`
	AggregateType string `json:"aggregateType"`
	AggregateID   string `json:"aggregateId"`
	OccurredAt    string `json:"occurredAt"`
	Payload       string `json:"payload"`
}

// Models returns the models owned by this package.
func Models() []any { return []any{&Subscription{}} }
