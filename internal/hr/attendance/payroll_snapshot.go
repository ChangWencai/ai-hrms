package attendance

import (
	"context"
	"slices"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// PayrollMonthlyInput is the minimum attendance evidence used for payroll.
// Status is preserved: a draft summary is not an approved pay adjustment.
type PayrollMonthlyInput struct {
	SummaryID       uint64    `json:"summaryId"`
	SourceVersion   uint32    `json:"sourceVersion"`
	WorkedMinutes   uint32    `json:"workedMinutes"`
	OvertimeMinutes uint32    `json:"overtimeMinutes"`
	LeaveMinutes    uint32    `json:"leaveMinutes"`
	ExceptionDays   uint16    `json:"exceptionDays"`
	Status          string    `json:"status"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// PayrollMonthlyInputs reads the latest monthly summary for each requested
// employment in the caller's tenant. The payroll domain owns the employee
// selection; this boundary never returns a record for a non-requested ID.
func (s *Service) PayrollMonthlyInputs(ctx context.Context, year, month int, employmentIDs []uint64) (map[uint64]PayrollMonthlyInput, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		return nil, apperr.Validation(apperr.FieldError{Field: "month", Code: "INVALID_PERIOD", Message: "月份不合法。"})
	}
	result := make(map[uint64]PayrollMonthlyInput)
	for batch := range slices.Chunk(employmentIDs, 500) {
		var rows []AttendanceMonthlySummary
		err := s.store.DB().WithContext(ctx).Table("attendance_monthly_summaries AS summary").
			Select("summary.*").
			Where("summary.tenant_id = ? AND summary.year_no = ? AND summary.month_no = ? AND summary.employment_id IN ?", actor.TenantID, year, month, batch).
			Where(`NOT EXISTS (SELECT 1 FROM attendance_monthly_summaries AS newer
				WHERE newer.tenant_id = summary.tenant_id AND newer.employment_id = summary.employment_id
				AND newer.year_no = summary.year_no AND newer.month_no = summary.month_no AND newer.source_version > summary.source_version)`).Find(&rows).Error
		if err != nil {
			return nil, apperr.Internal.WithDetail("暂时无法读取当期考勤汇总。")
		}
		for _, row := range rows {
			result[row.EmploymentID] = PayrollMonthlyInput{
				SummaryID: row.ID, SourceVersion: row.SourceVersion, WorkedMinutes: row.WorkedMinutes, OvertimeMinutes: row.OvertimeMinutes,
				LeaveMinutes: row.LeaveMinutes, ExceptionDays: row.ExceptionDays, Status: row.Status, UpdatedAt: row.UpdatedAt,
			}
		}
	}
	return result, nil
}
