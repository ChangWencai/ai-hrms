package ai

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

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

// UsageDailyPoint is one day of model token consumption.
type UsageDailyPoint struct {
	Date          string
	InputTokens   int64
	OutputTokens  int64
	EstimatedCost float64
}

// UsageStats summarises model token consumption over a period.
type UsageStats struct {
	InputTokens   int64
	OutputTokens  int64
	CachedTokens  int64
	EstimatedCost float64
	Daily         []UsageDailyPoint
}

// UsageStats aggregates ai_usage_records for the caller's tenant in [from, to).
// PRD SAAS-004 requires token usage reporting, but the records were only written.
func (s *Service) UsageStats(ctx context.Context, from, to time.Time) (UsageStats, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return UsageStats{}, err
	}
	type dailyRow struct {
		Day          string
		InputTokens  int64
		OutputTokens int64
		CachedTokens int64
		Cost         float64
	}
	var rows []dailyRow
	err = s.store.DB().WithContext(ctx).Model(&UsageRecord{}).
		Where("tenant_id = ? AND occurred_at >= ? AND occurred_at < ?", actor.TenantID, from, to).
		Select("DATE(occurred_at) AS day, SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens, SUM(cached_tokens) AS cached_tokens, COALESCE(SUM(estimated_cost), 0) AS cost").
		Group("DATE(occurred_at)").
		Order("day ASC").
		Scan(&rows).Error
	if err != nil {
		return UsageStats{}, apperr.Internal
	}
	stats := UsageStats{Daily: make([]UsageDailyPoint, 0, len(rows))}
	for _, row := range rows {
		stats.InputTokens += row.InputTokens
		stats.OutputTokens += row.OutputTokens
		stats.CachedTokens += row.CachedTokens
		stats.EstimatedCost += row.Cost
		stats.Daily = append(stats.Daily, UsageDailyPoint{
			Date:          row.Day,
			InputTokens:   row.InputTokens,
			OutputTokens:  row.OutputTokens,
			EstimatedCost: row.Cost,
		})
	}
	return stats, nil
}
