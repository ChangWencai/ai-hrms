// Package notification owns the in-app notification inbox: delivery of workflow
// task and outcome notifications, unread tracking and read receipts.
package notification

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Channel and status values.
const (
	ChannelInApp = "in_app"
	StatusQueued = "queued"
	StatusSent   = "sent"
)

// Template codes.
const (
	TemplateTaskAssigned      = "workflow.task.assigned"
	TemplateInstanceApproved  = "workflow.instance.approved"
	TemplateInstanceRejected  = "workflow.instance.rejected"
	TemplateInstanceCancelled = "workflow.instance.cancelled"
)

// Notification is one in-app message for a membership.
type Notification struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	RecipientMembershipID uint64     `gorm:"column:recipient_membership_id;not null"`
	ChannelCode           string     `gorm:"column:channel_code;size:24;not null;default:in_app"`
	TemplateCode          *string    `gorm:"column:template_code;size:64"`
	TitleCiphertext       []byte     `gorm:"column:title_ciphertext;type:varbinary(1024)"`
	BodyCiphertext        []byte     `gorm:"column:body_ciphertext;type:mediumblob"`
	BusinessRefType       *string    `gorm:"column:business_ref_type;size:48"`
	BusinessRefID         *uint64    `gorm:"column:business_ref_id"`
	Status                string     `gorm:"column:status;size:24;not null;default:queued"`
	ScheduledAt           *time.Time `gorm:"column:scheduled_at"`
	SentAt                *time.Time `gorm:"column:sent_at"`
	ReadAt                *time.Time `gorm:"column:read_at"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Notification) TableName() string { return "notifications" }

var _ = types.JSON{}

// Models returns the notification models for the embedded development schema.
func Models() []any { return []any{&Notification{}, &NotificationSetting{}} }
