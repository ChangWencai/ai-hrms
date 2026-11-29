package iam

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AddTenantUsage increments the tenant's monthly AI usage rollup.
//
// tenant_usage_monthly 归平台用量域所有:账单生成(计费)与平台用量接口都读它。
// AI 域通过 ai.UsageRollup 接口调用本方法,而不是直接写这张表;单条
// ai_usage_records 仍是唯一事实来源,本表只是可快速读取的月度汇总。
func (s *Service) AddTenantUsage(ctx context.Context, tenantID uint64, occurredAt time.Time, inputTokens, outputTokens uint64) error {
	if tenantID == 0 {
		return apperr.Validation(apperr.FieldError{Field: "tenantId", Code: "REQUIRED", Message: "租户标识不能为空。"})
	}
	utc := occurredAt.UTC()
	periodStart := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
	id, err := s.store.NewID()
	if err != nil {
		return apperr.Internal
	}
	row := TenantUsageMonthly{
		TenantID: tenantID, ID: id, PeriodStart: periodStart,
		AIRuns: 1, AIInputTokens: int64(inputTokens), AIOutputTokens: int64(outputTokens),
	}
	err = s.store.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "period_start"}},
		DoUpdates: clause.Assignments(map[string]any{
			"ai_runs":          gorm.Expr("ai_runs + 1"),
			"ai_input_tokens":  gorm.Expr("ai_input_tokens + ?", int64(inputTokens)),
			"ai_output_tokens": gorm.Expr("ai_output_tokens + ?", int64(outputTokens)),
		}),
	}).Create(&row).Error
	if err != nil {
		return apperr.Internal
	}
	return nil
}
