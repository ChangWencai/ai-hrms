package attendance

import (
	"context"
	"math/rand"
	"sort"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// Daily result statuses.
const (
	ResultNormal     = "normal"
	ResultLate       = "late"
	ResultEarlyLeave = "early_leave"
	ResultAbsent     = "absent"
	ResultLeave      = "leave"
	ResultRestDay    = "rest_day"
)

// Monthly summary statuses.
const (
	SummaryDraft  = "draft"
	SummaryClosed = "closed"
)

// resultCalculatorVersion identifies the calculation algorithm.
const resultCalculatorVersion = "v1"

// AttendanceDailyResult is one employment-day attendance outcome.
type AttendanceDailyResult struct {
	TenantID           uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                 uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID       uint64    `gorm:"column:employment_id;not null"`
	WorkDate           time.Time `gorm:"column:work_date;type:date;not null"`
	PolicyVersionID    uint64    `gorm:"column:policy_version_id;not null"`
	ScheduledMinutes   uint32    `gorm:"column:scheduled_minutes;not null;default:0"`
	WorkedMinutes      uint32    `gorm:"column:worked_minutes;not null;default:0"`
	LateMinutes        uint32    `gorm:"column:late_minutes;not null;default:0"`
	EarlyLeaveMinutes  uint32    `gorm:"column:early_leave_minutes;not null;default:0"`
	AbsenceMinutes     uint32    `gorm:"column:absence_minutes;not null;default:0"`
	ResultStatus       string    `gorm:"column:result_status;size:24;not null"`
	CalculationVersion string    `gorm:"column:calculation_version;size:64;not null"`
	CorrectionNo       uint32    `gorm:"column:correction_no;not null;default:0"`
	CalculatedAt       time.Time `gorm:"column:calculated_at;not null"`
	CreatedAt          time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (AttendanceDailyResult) TableName() string { return "attendance_daily_results" }

// AttendanceMonthlySummary is one employment-month aggregate.
type AttendanceMonthlySummary struct {
	TenantID        uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID              uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID    uint64     `gorm:"column:employment_id;not null"`
	YearNo          uint16     `gorm:"column:year_no;not null"`
	MonthNo         uint8      `gorm:"column:month_no;not null"`
	WorkedMinutes   uint32     `gorm:"column:worked_minutes;not null;default:0"`
	OvertimeMinutes uint32     `gorm:"column:overtime_minutes;not null;default:0"`
	LeaveMinutes    uint32     `gorm:"column:leave_minutes;not null;default:0"`
	ExceptionDays   uint16     `gorm:"column:exception_days;not null;default:0"`
	SourceVersion   uint32     `gorm:"column:source_version;not null"`
	Status          string     `gorm:"column:status;size:24;not null;default:draft"`
	ClosedAt        *time.Time `gorm:"column:closed_at"`
	CreatedAt       time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (AttendanceMonthlySummary) TableName() string { return "attendance_monthly_summaries" }

// DailyResultView is the API projection of a daily result.
type DailyResultView struct {
	ResultID          string    `json:"resultId"`
	EmploymentID      string    `json:"employmentId"`
	WorkDate          string    `json:"workDate"`
	ScheduledMinutes  uint32    `json:"scheduledMinutes"`
	WorkedMinutes     uint32    `json:"workedMinutes"`
	LateMinutes       uint32    `json:"lateMinutes"`
	EarlyLeaveMinutes uint32    `json:"earlyLeaveMinutes"`
	AbsenceMinutes    uint32    `json:"absenceMinutes"`
	Status            string    `json:"status"`
	CorrectionNo      uint32    `json:"correctionNo"`
	CalculatedAt      time.Time `json:"calculatedAt"`
}

// MonthlySummaryView is the API projection of a monthly summary.
type MonthlySummaryView struct {
	SummaryID       string     `json:"summaryId"`
	EmploymentID    string     `json:"employmentId"`
	Year            int        `json:"year"`
	Month           int        `json:"month"`
	WorkedMinutes   uint32     `json:"workedMinutes"`
	OvertimeMinutes uint32     `json:"overtimeMinutes"`
	LeaveMinutes    uint32     `json:"leaveMinutes"`
	ExceptionDays   uint16     `json:"exceptionDays"`
	Status          string     `json:"status"`
	ClosedAt        *time.Time `json:"closedAt,omitempty"`
}

// CalculateDailyInput asks for one employment-day calculation.
type CalculateDailyInput struct {
	EmploymentID uint64
	WorkDate     string
}

// CalculateDaily computes (or recomputes) one employment-day result. Each
// recalculation adds a correction row so history is preserved.
func (s *Service) CalculateDaily(ctx context.Context, input CalculateDailyInput) (DailyResultView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return DailyResultView{}, err
	}
	workDate, err := parseDate(input.WorkDate)
	if err != nil {
		return DailyResultView{}, apperr.Validation(apperr.FieldError{Field: "workDate", Code: "INVALID_DATE", Message: "日期需为 YYYY-MM-DD。"})
	}
	if input.EmploymentID == 0 {
		return DailyResultView{}, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "REQUIRED", Message: "需要指定员工用工关系。"})
	}
	record, err := s.calculateDailyFor(ctx, actor.TenantID, input.EmploymentID, workDate)
	if err != nil {
		return DailyResultView{}, apperr.From(err)
	}
	return dailyResultView(record), nil
}

// calculateDailyFor computes one day inside its own transaction.
func (s *Service) calculateDailyFor(ctx context.Context, tenantID, employmentID uint64, workDate time.Time) (AttendanceDailyResult, error) {
	var result AttendanceDailyResult
	// Correction numbers come from MAX(correction_no)+1; two concurrent
	// recalculations of the same employment-day read the same maximum and the
	// loser hits the unique index. Retrying re-reads the maximum.
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		if attempt > 0 {
			// Jittered backoff: concurrent writers would otherwise retry in lockstep
			// and keep colliding on the same correction number.
			sleepWithJitter(ctx, attempt)
		}
		err = s.calculateDailyAttempt(ctx, tenantID, employmentID, workDate, &result)
		if err == nil || !isRetryableWriteError(err) {
			break
		}
	}
	if err != nil {
		s.log.Warn("debug daily calculation failed", "error", err.Error(), "employmentId", employmentID)
		return AttendanceDailyResult{}, apperr.From(err)
	}
	return result, nil
}

// calculateDailyAttempt performs one calculation attempt inside a transaction.
func (s *Service) calculateDailyAttempt(ctx context.Context, tenantID, employmentID uint64, workDate time.Time, result *AttendanceDailyResult) error {
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		record, calcErr := s.calculateDailyInTx(ctx, tx, tenantID, employmentID, workDate)
		if calcErr != nil {
			return calcErr
		}
		*result = record
		return nil
	})
}

// calculateDailyInTx performs the calculation using the tx connection only.
func (s *Service) calculateDailyInTx(ctx context.Context, tx *gorm.DB, tenantID, employmentID uint64, workDate time.Time) (AttendanceDailyResult, error) {
	policyVersion, rules, err := s.effectivePolicy(ctx, tx, tenantID, workDate)
	if err != nil {
		return AttendanceDailyResult{}, err
	}
	// The punch window spans the work date and the following day so that an
	// overnight shift (for example 20:00-04:00) sees its out-punch.
	dayStart := workDate
	dayEnd := workDate.AddDate(0, 0, 2)
	punches, err := s.store.PunchesForRangeTx(tx, tenantID, employmentID, dayStart, dayEnd)
	if err != nil {
		return AttendanceDailyResult{}, err
	}
	schedule, hasSchedule, err := s.store.ScheduleForDayTx(tx, tenantID, employmentID, workDate)
	if err != nil {
		return AttendanceDailyResult{}, err
	}
	shift, hasShift, err := s.store.ShiftForScheduleTx(tx, tenantID, schedule, hasSchedule)
	if err != nil {
		return AttendanceDailyResult{}, err
	}
	returned := s.computeDaily(policyVersion, rules, workDate, punches, shift, hasShift)
	returned.TenantID = tenantID
	returned.EmploymentID = employmentID
	returned.WorkDate = workDate
	id, idErr := s.store.NewID()
	if idErr != nil {
		return AttendanceDailyResult{}, idErr
	}
	returned.ID = id
	correction, err := s.store.NextCorrectionNoTx(tx, tenantID, employmentID, workDate)
	if err != nil {
		return AttendanceDailyResult{}, err
	}
	returned.CorrectionNo = correction
	returned.CalculatedAt = s.now().UTC()
	returned.CalculationVersion = resultCalculatorVersion
	if createErr := s.store.CreateDailyResult(tx, returned); createErr != nil {
		return AttendanceDailyResult{}, createErr
	}
	return returned, nil
}

// computeDaily derives the result fields from punches, shift and policy rules.
func (s *Service) computeDaily(version AttendancePolicyVersion, rules PolicyRules, workDate time.Time, punches []Punch, shift Shift, hasShift bool) AttendanceDailyResult {
	result := AttendanceDailyResult{PolicyVersionID: version.ID, CalculationVersion: resultCalculatorVersion}
	scheduleStart, scheduleEnd, scheduledMinutes, isWorkday := s.scheduledWindow(policyVersionForRules(rules), workDate, shift, hasShift)
	result.ScheduledMinutes = uint32(scheduledMinutes)
	if !isWorkday || scheduledMinutes <= 0 {
		result.ResultStatus = ResultRestDay
		result.WorkedMinutes = workedMinutesFromPunches(punches)
		return result
	}
	if len(punches) == 0 {
		result.ResultStatus = ResultAbsent
		result.AbsenceMinutes = uint32(scheduledMinutes)
		return result
	}
	if len(punches) == 1 {
		// A single punch cannot bound a work interval; count it as an exception.
		result.ResultStatus = ResultAbsent
		result.AbsenceMinutes = uint32(scheduledMinutes)
		return result
	}
	sort.Slice(punches, func(i, j int) bool { return punches[i].PunchedAtUTC.Before(punches[j].PunchedAtUTC) })
	firstIn := punches[0].PunchedAtUTC
	lastOut := punches[len(punches)-1].PunchedAtUTC
	if lastOut.After(firstIn) {
		result.WorkedMinutes = uint32(lastOut.Sub(firstIn).Minutes())
	}
	if firstIn.After(scheduleStart) {
		result.LateMinutes = uint32(firstIn.Sub(scheduleStart).Minutes())
	}
	if lastOut.Before(scheduleEnd) {
		result.EarlyLeaveMinutes = uint32(scheduleEnd.Sub(lastOut).Minutes())
	}
	switch {
	case result.LateMinutes > 0 && result.EarlyLeaveMinutes > 0:
		result.ResultStatus = ResultLate
	case result.LateMinutes > 0:
		result.ResultStatus = ResultLate
	case result.EarlyLeaveMinutes > 0:
		result.ResultStatus = ResultEarlyLeave
	default:
		result.ResultStatus = ResultNormal
	}
	return result
}

// policyVersionForRules keeps the signature symmetric for future rule-aware logic.
func policyVersionForRules(rules PolicyRules) PolicyRules { return rules }

// scheduledWindow resolves the working window for a date: a shift when
// scheduled, otherwise the policy workday window.
func (s *Service) scheduledWindow(rules PolicyRules, workDate time.Time, shift Shift, hasShift bool) (time.Time, time.Time, int, bool) {
	if hasShift && shift.Status == ShiftActive {
		startMinutes, startErr := parseClock(shift.StartLocalTime)
		endMinutes, endErr := parseClock(shift.EndLocalTime)
		if startErr == nil && endErr == nil {
			start := time.Date(workDate.Year(), workDate.Month(), workDate.Day(), 0, 0, 0, 0, time.UTC).Add(time.Duration(startMinutes) * time.Minute)
			end := time.Date(workDate.Year(), workDate.Month(), workDate.Day(), 0, 0, 0, 0, time.UTC).Add(time.Duration(endMinutes) * time.Minute)
			if !end.After(start) {
				end = end.AddDate(0, 0, 1)
			}
			minutes := int(end.Sub(start).Minutes()) - int(shift.BreakMinutes)
			if minutes < 0 {
				minutes = 0
			}
			return start, end, minutes, true
		}
	}
	weekday := int(workDate.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	if !containsWeekday(rules.Workdays, weekday) {
		return time.Time{}, time.Time{}, 0, false
	}
	startMinutes, _ := parseClock(rules.WorkStart)
	endMinutes, _ := parseClock(rules.WorkEnd)
	start := time.Date(workDate.Year(), workDate.Month(), workDate.Day(), 0, 0, 0, 0, time.UTC).Add(time.Duration(startMinutes) * time.Minute)
	end := time.Date(workDate.Year(), workDate.Month(), workDate.Day(), 0, 0, 0, 0, time.UTC).Add(time.Duration(endMinutes) * time.Minute)
	minutes := int(end.Sub(start).Minutes())
	if rules.BreakStart != "" && rules.BreakEnd != "" {
		breakStart, startErr := parseClock(rules.BreakStart)
		breakEnd, endErr := parseClock(rules.BreakEnd)
		if startErr == nil && endErr == nil && breakEnd > breakStart {
			minutes -= breakEnd - breakStart
		}
	}
	if minutes < 0 {
		minutes = 0
	}
	return start, end, minutes, true
}

func containsWeekday(workdays []int, weekday int) bool {
	for _, candidate := range workdays {
		if candidate == weekday {
			return true
		}
	}
	return false
}

// workedMinutesFromPunches sums consecutive in/out pairs on a rest day.
func workedMinutesFromPunches(punches []Punch) uint32 {
	if len(punches) < 2 {
		return 0
	}
	sort.Slice(punches, func(i, j int) bool { return punches[i].PunchedAtUTC.Before(punches[j].PunchedAtUTC) })
	first := punches[0].PunchedAtUTC
	last := punches[len(punches)-1].PunchedAtUTC
	if !last.After(first) {
		return 0
	}
	return uint32(last.Sub(first).Minutes())
}

// ListDailyResults lists results for an employment in a date range.
func (s *Service) ListDailyResults(ctx context.Context, employmentID uint64, fromDate, toDate string) ([]DailyResultView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	from, err := parseDate(fromDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_DATE", Message: "开始日期需为 YYYY-MM-DD。"})
	}
	to, err := parseDate(toDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "to", Code: "INVALID_DATE", Message: "结束日期需为 YYYY-MM-DD。"})
	}
	records, err := s.store.DailyResults(ctx, actor.TenantID, employmentID, from, to.AddDate(0, 0, 1))
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]DailyResultView, 0, len(records))
	for _, record := range records {
		views = append(views, dailyResultView(record))
	}
	return views, nil
}

// CalculateMonthlyInput asks for a monthly aggregation.
type CalculateMonthlyInput struct {
	Year  int
	Month int
}

// CalculateMonthly aggregates the latest daily results plus approved overtime
// and leave into one summary row per employment.
func (s *Service) CalculateMonthly(ctx context.Context, input CalculateMonthlyInput) ([]MonthlySummaryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if input.Year < 2000 || input.Year > 2100 || input.Month < 1 || input.Month > 12 {
		return nil, apperr.Validation(apperr.FieldError{Field: "month", Code: "INVALID_PERIOD", Message: "月份不合法。"})
	}
	monthStart := time.Date(input.Year, time.Month(input.Month), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, 0)
	daily, err := s.store.DailyResults(ctx, actor.TenantID, 0, monthStart, monthEnd)
	if err != nil {
		return nil, apperr.From(err)
	}
	overtime, err := s.store.OvertimeByRange(ctx, actor.TenantID, monthStart, monthEnd)
	if err != nil {
		return nil, apperr.From(err)
	}
	leaveMinutes, err := s.store.LeaveMinutesByRange(ctx, actor.TenantID, monthStart, monthEnd)
	if err != nil {
		return nil, apperr.From(err)
	}
	latest := latestDailyByEmployment(daily)
	overtimeByEmployment := map[uint64]uint32{}
	for _, record := range overtime {
		if record.Status != OvertimeApproved || record.ApprovedMinutes == nil {
			continue
		}
		overtimeByEmployment[record.EmploymentID] += *record.ApprovedMinutes
	}
	views := make([]MonthlySummaryView, 0, len(latest))
	for employmentID, results := range latest {
		summary := AttendanceMonthlySummary{
			TenantID: actor.TenantID, EmploymentID: employmentID,
			YearNo: uint16(input.Year), MonthNo: uint8(input.Month),
			OvertimeMinutes: overtimeByEmployment[employmentID],
			LeaveMinutes:    leaveMinutes[employmentID],
			Status:          SummaryDraft,
		}
		for _, record := range results {
			summary.WorkedMinutes += record.WorkedMinutes
			switch record.ResultStatus {
			case ResultLate, ResultEarlyLeave, ResultAbsent:
				summary.ExceptionDays++
			}
		}
		id, idErr := s.store.NewID()
		if idErr != nil {
			return nil, idErr
		}
		summary.ID = id
		// Source versions come from MAX(source_version)+1. Concurrent monthly runs
		// read the same maximum, so retry the allocation on a unique conflict
		// instead of failing the whole batch.
		var createErr error
		for attempt := 0; attempt < 6; attempt++ {
			if attempt > 0 {
				sleepWithJitter(ctx, attempt)
			}
			version, versionErr := s.store.NextSummaryVersion(ctx, actor.TenantID, employmentID, input.Year, input.Month)
			if versionErr != nil {
				return nil, apperr.From(versionErr)
			}
			summary.SourceVersion = version
			createErr = s.store.CreateMonthlySummary(ctx, summary)
			if createErr == nil || !isRetryableWriteError(createErr) {
				break
			}
		}
		if createErr != nil {
			return nil, apperr.From(createErr)
		}
		views = append(views, monthlySummaryView(summary))
	}
	sort.Slice(views, func(i, j int) bool { return views[i].EmploymentID < views[j].EmploymentID })
	return views, nil
}

// latestDailyByEmployment keeps the highest correction per employment-day.
func latestDailyByEmployment(records []AttendanceDailyResult) map[uint64][]AttendanceDailyResult {
	latest := map[[2]uint64]AttendanceDailyResult{}
	for _, record := range records {
		key := [2]uint64{record.EmploymentID, uint64(record.WorkDate.Unix() / 86400)}
		current, found := latest[key]
		if !found || record.CorrectionNo >= current.CorrectionNo {
			latest[key] = record
		}
	}
	grouped := map[uint64][]AttendanceDailyResult{}
	for _, record := range latest {
		grouped[record.EmploymentID] = append(grouped[record.EmploymentID], record)
	}
	return grouped
}

// ListMonthlySummaries lists summaries for a month.
func (s *Service) ListMonthlySummaries(ctx context.Context, year, month int) ([]MonthlySummaryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.MonthlySummaries(ctx, actor.TenantID, year, month)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]MonthlySummaryView, 0, len(records))
	for _, record := range records {
		views = append(views, monthlySummaryView(record))
	}
	return views, nil
}

func dailyResultView(record AttendanceDailyResult) DailyResultView {
	return DailyResultView{
		ResultID:         ids.Encode(ids.AttendanceDailyResult, record.ID),
		EmploymentID:     ids.Encode(ids.Employment, record.EmploymentID),
		WorkDate:         record.WorkDate.Format("2006-01-02"),
		ScheduledMinutes: record.ScheduledMinutes, WorkedMinutes: record.WorkedMinutes,
		LateMinutes: record.LateMinutes, EarlyLeaveMinutes: record.EarlyLeaveMinutes,
		AbsenceMinutes: record.AbsenceMinutes, Status: record.ResultStatus,
		CorrectionNo: record.CorrectionNo, CalculatedAt: record.CalculatedAt,
	}
}

func monthlySummaryView(record AttendanceMonthlySummary) MonthlySummaryView {
	return MonthlySummaryView{
		SummaryID:    ids.Encode(ids.AttendanceMonthlySummary, record.ID),
		EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		Year:         int(record.YearNo), Month: int(record.MonthNo),
		WorkedMinutes: record.WorkedMinutes, OvertimeMinutes: record.OvertimeMinutes,
		LeaveMinutes: record.LeaveMinutes, ExceptionDays: record.ExceptionDays,
		Status: record.Status, ClosedAt: record.ClosedAt,
	}
}

// sleepWithJitter waits a short randomised interval before a retry so concurrent
// writers do not retry in lockstep and collide again.
func sleepWithJitter(ctx context.Context, attempt int) {
	base := time.Duration(attempt) * 5 * time.Millisecond
	jitter := time.Duration(rand.Int63n(int64(5 * time.Millisecond)))
	timer := time.NewTimer(base + jitter)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// ListExceptionResults 返回租户在区间内的全部考勤日结果。
//
// 与 ListDailyResults 的区别是不按用工关系过滤:主动风险提醒需要看全租户
// 的异常分布,由调用方(风险汇总)按用工关系聚合后只输出聚合结论。
func (s *Service) ListExceptionResults(ctx context.Context, fromDate, toDate string) ([]DailyResultView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	from, err := parseDate(fromDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_DATE", Message: "开始日期需为 YYYY-MM-DD。"})
	}
	to, err := parseDate(toDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "to", Code: "INVALID_DATE", Message: "结束日期需为 YYYY-MM-DD。"})
	}
	records, err := s.store.DailyResults(ctx, actor.TenantID, 0, from, to.AddDate(0, 0, 1))
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]DailyResultView, 0, len(records))
	for _, record := range records {
		views = append(views, dailyResultView(record))
	}
	return views, nil
}

// AttendanceExceptionCount counts late, early-leave and absent daily results.
func (s *Service) AttendanceExceptionCount(ctx context.Context, from, to time.Time) (int, error) {
	results, err := s.ListExceptionResults(ctx, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return 0, err
	}
	count := 0
	for _, result := range results {
		if result.Status == "late" || result.Status == "absent" || result.statusEarlyLeave() {
			count++
		}
	}
	return count, nil
}

// statusEarlyLeave reports whether the daily result is an early leave.
func (v DailyResultView) statusEarlyLeave() bool { return v.Status == "early_leave" }
