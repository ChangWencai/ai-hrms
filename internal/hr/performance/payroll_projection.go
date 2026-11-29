package performance

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// PayrollReviewGrade identifies the source of one normalized overall grade.
// Grade is one of S, A, B, C, or D; it does not specify a bonus or pay amount.
type PayrollReviewGrade struct {
	ReviewID uint64
	CycleID  uint64
	Grade    string
}

// PayrollReviewGrades returns grades keyed by employment ID, using the tenant
// from the verified context. This is an internal projection: the payroll caller
// must authorize the run and supply its already selected employment IDs.
//
// An eligible review is an acknowledged manager review in a closed monthly
// cycle whose inclusive dates exactly match the payroll calendar month. Missing
// results are omitted. Multiple eligible reviews or an invalid grade fail the
// entire projection; no result is selected by timestamp or reviewer.
func (s *Service) PayrollReviewGrades(ctx context.Context, employmentIDs []uint64, year int, month time.Month) (map[uint64]PayrollReviewGrade, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if year < 2000 || year > 2100 || month < time.January || month > time.December {
		return nil, apperr.Validation(apperr.FieldError{Field: "month", Code: "INVALID_PERIOD", Message: "薪酬月份不合法。"})
	}
	for _, id := range employmentIDs {
		if id == 0 {
			return nil, apperr.Validation(apperr.FieldError{Field: "employmentIds", Code: "INVALID_ID", Message: "用工关系标识不能为空。"})
		}
	}
	results := make(map[uint64]PayrollReviewGrade)
	if len(employmentIDs) == 0 {
		return results, nil
	}

	start := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	rows, err := s.store.payrollGradeCandidates(ctx, actor.TenantID, employmentIDs, start)
	if err != nil {
		return nil, apperr.From(err)
	}
	for _, row := range rows {
		if _, exists := results[row.EmploymentID]; exists {
			return nil, apperr.New(409, "PERFORMANCE_PAYROLL_REVIEW_AMBIGUOUS", "Ambiguous payroll review", "同一用工关系在该薪酬月份有多条符合条件的主管评价。")
		}
		results[row.EmploymentID] = PayrollReviewGrade{ReviewID: row.ReviewID, CycleID: row.CycleID}
	}
	for _, row := range rows {
		plain, err := s.cipher.DecryptString(row.GradeCiphertext)
		grade, valid := ratingLevels[strings.ToLower(strings.TrimSpace(plain))]
		if err != nil || !valid {
			return nil, apperr.New(409, "PERFORMANCE_PAYROLL_GRADE_INVALID", "Invalid payroll review grade", "符合条件的主管评价缺少可用的总体等级。")
		}
		result := results[row.EmploymentID]
		result.Grade = grade
		results[row.EmploymentID] = result
	}
	return results, nil
}

type payrollGradeCandidate struct {
	EmploymentID    uint64
	ReviewID        uint64
	CycleID         uint64
	GradeCiphertext []byte
}

func (s *Store) payrollGradeCandidates(ctx context.Context, tenantID uint64, employmentIDs []uint64, monthStart time.Time) ([]payrollGradeCandidate, error) {
	nextMonth := monthStart.AddDate(0, 1, 0)
	// Day windows match MySQL DATE values and SQLite's serialized timestamps.
	date := func(t time.Time) string { return t.Format("2006-01-02") }
	var rows []payrollGradeCandidate
	err := s.db.WithContext(ctx).Table("performance_reviews AS r").
		Select("r.subject_employment_id AS employment_id, r.id AS review_id, r.cycle_id, r.overall_rating_ciphertext AS grade_ciphertext").
		Joins("JOIN performance_cycles AS c ON c.tenant_id = r.tenant_id AND c.id = r.cycle_id").
		Where("r.tenant_id = ? AND r.subject_employment_id IN ?", tenantID, employmentIDs).
		Where("r.review_type = ? AND r.status = ?", ReviewManager, ReviewAcknowledged).
		Where("c.status = ? AND c.cycle_type = ?", CycleClosed, "monthly").
		Where("c.starts_on >= ? AND c.starts_on < ?", date(monthStart), date(monthStart.AddDate(0, 0, 1))).
		Where("c.ends_on >= ? AND c.ends_on < ?", date(nextMonth.AddDate(0, 0, -1)), date(nextMonth)).
		Scan(&rows).Error
	return rows, err
}
