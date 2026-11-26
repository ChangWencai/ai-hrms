package ai

import "time"

// UsageRecord is one model invocation record used for cost and quota reporting.
type UsageRecord struct {
	TenantID      uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID            uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	AgentRunID    *uint64   `gorm:"column:agent_run_id"`
	ProviderCode  string    `gorm:"column:provider_code;size:64;not null"`
	ModelCode     string    `gorm:"column:model_code;size:96;not null"`
	InputTokens   uint64    `gorm:"column:input_tokens;not null;default:0"`
	OutputTokens  uint64    `gorm:"column:output_tokens;not null;default:0"`
	CachedTokens  uint64    `gorm:"column:cached_tokens;not null;default:0"`
	EstimatedCost *float64  `gorm:"column:estimated_cost;type:decimal(18,8)"`
	DurationMS    *uint32   `gorm:"column:duration_ms"`
	Status        string    `gorm:"column:status;size:24;not null"`
	OccurredAt    time.Time `gorm:"column:occurred_at;not null"`
	CreatedAt     time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (UsageRecord) TableName() string { return "ai_usage_records" }
