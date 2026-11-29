package iam

import (
	"context"
	"errors"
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
	periodStart := monthStart(occurredAt)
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

// ActiveEmployeeUsageSource is the workforce domain's tenant-wide seat projection.
type ActiveEmployeeUsageSource interface {
	CountActiveEmployees(ctx context.Context, tenantID uint64, asOf time.Time) (int64, error)
}

// DocumentUsageSource is the knowledge domain's metering projection.
type DocumentUsageSource interface {
	CountSuccessfulDocumentParses(ctx context.Context, tenantID uint64, from, to time.Time) (int64, error)
	SumStoredFileBytes(ctx context.Context, tenantID uint64) (int64, error)
}

// SetMonthlyUsageSources must be called during application construction. The
// platform usage read then refreshes the current UTC month before returning it.
func (s *Service) SetMonthlyUsageSources(workforce ActiveEmployeeUsageSource, documents DocumentUsageSource) {
	s.usageWorkforce = workforce
	s.usageDocuments = documents
}

// BackfillMonthlyDocumentParses repairs the parse count of an existing row
// for one closed UTC month. It is an internal maintenance operation, not a
// period close: the source only accounts for retained indexed versions. A
// missing row is not created, because the other historical totals are unknown.
func (s *Service) BackfillMonthlyDocumentParses(ctx context.Context, tenantID uint64, periodStart time.Time) error {
	start := monthStart(periodStart)
	if tenantID == 0 || periodStart.IsZero() || !periodStart.Equal(start) || !start.Before(monthStart(s.now())) {
		return apperr.BadRequest.WithDetail("backfill requires a tenant and a closed UTC month start")
	}
	if s.usageDocuments == nil {
		return apperr.Internal.WithDetail("monthly document usage source is unavailable")
	}

	var usage TenantUsageMonthly
	if err := s.store.db.WithContext(ctx).
		Where("tenant_id = ? AND period_start = ?", tenantID, start).Take(&usage).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperr.NotFound
		}
		return apperr.Internal.WithDetail("could not read historical monthly tenant usage")
	}
	parsed, err := s.usageDocuments.CountSuccessfulDocumentParses(ctx, tenantID, start, start.AddDate(0, 1, 0))
	if err != nil {
		return err
	}
	if err := s.store.db.WithContext(ctx).Model(&TenantUsageMonthly{}).
		Where("tenant_id = ? AND period_start = ? AND parsed_documents <> ?", tenantID, start, parsed).
		Update("parsed_documents", parsed).Error; err != nil {
		return apperr.Internal.WithDetail("could not backfill monthly document parses")
	}
	return nil
}

func (s *Service) platformMonthlyUsage(ctx context.Context, tenantID uint64) (*TenantUsageMonthly, error) {
	if s.usageWorkforce == nil && s.usageDocuments == nil {
		return s.store.LatestUsage(ctx, tenantID)
	}
	if s.usageWorkforce == nil || s.usageDocuments == nil {
		return nil, apperr.Internal.WithDetail("monthly usage sources are incomplete")
	}
	now := s.now().UTC()
	start := monthStart(now)
	active, err := s.usageWorkforce.CountActiveEmployees(ctx, tenantID, now)
	if err != nil {
		return nil, err
	}
	parsed, err := s.usageDocuments.CountSuccessfulDocumentParses(ctx, tenantID, start, start.AddDate(0, 1, 0))
	if err != nil {
		return nil, err
	}
	stored, err := s.usageDocuments.SumStoredFileBytes(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	id, err := s.store.NewID()
	if err != nil {
		return nil, apperr.Internal
	}
	row := TenantUsageMonthly{
		TenantID: tenantID, ID: id, PeriodStart: start,
		ActiveEmployees: active, ParsedDocuments: parsed, FileBytes: stored,
	}
	if err := s.store.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "period_start"}},
		DoUpdates: clause.AssignmentColumns([]string{"active_employees", "parsed_documents", "file_bytes", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return nil, apperr.Internal.WithDetail("could not save monthly tenant usage")
	}
	// Read the exact month so a later-period row cannot replace this response.
	// This read also picks up any AI usage committed during the refresh.
	row = TenantUsageMonthly{}
	if err := s.store.db.WithContext(ctx).Where("tenant_id = ? AND period_start = ?", tenantID, start).Take(&row).Error; err != nil {
		return nil, apperr.Internal.WithDetail("could not read current monthly tenant usage")
	}
	return &row, nil
}

func monthStart(value time.Time) time.Time {
	utc := value.UTC()
	return time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
}
