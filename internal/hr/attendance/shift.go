package attendance

import (
	"context"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// Shift status values.
const (
	ShiftActive   = "active"
	ShiftInactive = "inactive"
)

// Schedule status values and slots.
const (
	ScheduleScheduled   = "scheduled"
	ScheduleCancelled   = "cancelled"
	ScheduleSlotPrimary = "primary"
)

// Shift is a working-time definition.
type Shift struct {
	TenantID        uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_shifts_code,priority:1"`
	ID              uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code            string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_shifts_code,priority:2"`
	Name            string    `gorm:"column:name;size:128;not null"`
	StartLocalTime  string    `gorm:"column:start_local_time;type:time;not null"`
	EndLocalTime    string    `gorm:"column:end_local_time;type:time;not null"`
	CrossesMidnight bool      `gorm:"column:crosses_midnight;not null;default:false"`
	BreakMinutes    uint16    `gorm:"column:break_minutes;not null;default:0"`
	Timezone        string    `gorm:"column:timezone;size:64;not null"`
	Status          string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt       time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Shift) TableName() string { return "shifts" }

// ShiftSchedule assigns a shift to an employment on a work date.
type ShiftSchedule struct {
	TenantID               uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_shift_schedule_slot,priority:1"`
	ID                     uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID           uint64    `gorm:"column:employment_id;not null;uniqueIndex:uq_shift_schedule_slot,priority:2"`
	ShiftID                uint64    `gorm:"column:shift_id;not null"`
	WorkDate               time.Time `gorm:"column:work_date;type:date;not null;uniqueIndex:uq_shift_schedule_slot,priority:3"`
	ScheduleSlot           string    `gorm:"column:schedule_slot;size:24;not null;default:primary;uniqueIndex:uq_shift_schedule_slot,priority:4"`
	Status                 string    `gorm:"column:status;size:24;not null;default:scheduled"`
	AssignedByMembershipID *uint64   `gorm:"column:assigned_by_membership_id"`
	CreatedAt              time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (ShiftSchedule) TableName() string { return "shift_schedules" }

// ShiftView is the API projection of a shift.
type ShiftView struct {
	ShiftID         string `json:"shiftId"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	StartLocalTime  string `json:"startLocalTime"`
	EndLocalTime    string `json:"endLocalTime"`
	CrossesMidnight bool   `json:"crossesMidnight"`
	BreakMinutes    uint16 `json:"breakMinutes"`
	Timezone        string `json:"timezone"`
	Status          string `json:"status"`
	WorkMinutes     int    `json:"workMinutes"`
}

// ScheduleView is the API projection of one schedule assignment.
type ScheduleView struct {
	ScheduleID   string `json:"scheduleId"`
	EmploymentID string `json:"employmentId"`
	ShiftID      string `json:"shiftId"`
	WorkDate     string `json:"workDate"`
	Slot         string `json:"slot"`
	Status       string `json:"status"`
}

// CreateShiftInput defines a new shift.
type CreateShiftInput struct {
	Code           string
	Name           string
	StartLocalTime string
	EndLocalTime   string
	BreakMinutes   uint16
	Timezone       string
}

// CreateShift creates a shift definition.
func (s *Service) CreateShift(ctx context.Context, input CreateShiftInput) (ShiftView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ShiftView{}, err
	}
	code := strings.TrimSpace(input.Code)
	if code == "" || len(code) > 64 {
		return ShiftView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "班次代码不能为空且不超过 64 个字符。"})
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 128 {
		return ShiftView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "INVALID_NAME", Message: "班次名称不能为空且不超过 128 个字符。"})
	}
	startClock, endClock := normalizeClock(input.StartLocalTime), normalizeClock(input.EndLocalTime)
	startMinutes, startErr := parseClock(startClock)
	if startErr != nil {
		return ShiftView{}, apperr.Validation(apperr.FieldError{Field: "startLocalTime", Code: "INVALID_TIME", Message: "开始时间需为 HH:MM 格式。"})
	}
	endMinutes, endErr := parseClock(endClock)
	if endErr != nil {
		return ShiftView{}, apperr.Validation(apperr.FieldError{Field: "endLocalTime", Code: "INVALID_TIME", Message: "结束时间需为 HH:MM 格式。"})
	}
	if startMinutes == endMinutes {
		return ShiftView{}, apperr.Validation(apperr.FieldError{Field: "endLocalTime", Code: "INVALID_PERIOD", Message: "开始与结束时间不能相同。"})
	}
	crossesMidnight := endMinutes < startMinutes
	workMinutes := endMinutes - startMinutes
	if crossesMidnight {
		workMinutes += 24 * 60
	}
	if int(input.BreakMinutes) >= workMinutes {
		return ShiftView{}, apperr.Validation(apperr.FieldError{Field: "breakMinutes", Code: "INVALID_BREAK", Message: "休息时长必须小于班次时长。"})
	}
	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	id, err := s.store.NewID()
	if err != nil {
		return ShiftView{}, apperr.Internal
	}
	record := Shift{
		TenantID: actor.TenantID, ID: id, Code: code, Name: name,
		StartLocalTime: startClock, EndLocalTime: endClock,
		CrossesMidnight: crossesMidnight, BreakMinutes: input.BreakMinutes,
		Timezone: timezone, Status: ShiftActive,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateShift(tx, record); createErr != nil {
			if store.IsDuplicate(createErr) {
				return apperr.New(409, "SHIFT_CODE_EXISTS", "Shift exists", "班次代码已存在。")
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "attendance.shift.create", "shift", id)
	})
	if err != nil {
		return ShiftView{}, apperr.From(err)
	}
	return shiftView(record), nil
}

// ListShifts lists shifts for the tenant.
func (s *Service) ListShifts(ctx context.Context, status string) ([]ShiftView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Shifts(ctx, actor.TenantID, status, 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]ShiftView, 0, len(records))
	for _, record := range records {
		views = append(views, shiftView(record))
	}
	return views, nil
}

// AssignSchedulesInput assigns one shift to employments over a date range.
type AssignSchedulesInput struct {
	ShiftID       uint64
	EmploymentIDs []uint64
	FromDate      string
	ToDate        string
}

// AssignSchedules creates schedule rows for each employment and work date.
// Existing rows for the same slot are updated so re-assignment is idempotent.
func (s *Service) AssignSchedules(ctx context.Context, input AssignSchedulesInput) ([]ScheduleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if len(input.EmploymentIDs) == 0 {
		return nil, apperr.Validation(apperr.FieldError{Field: "employmentIds", Code: "REQUIRED", Message: "至少需要一名员工。"})
	}
	if len(input.EmploymentIDs) > 200 {
		return nil, apperr.Validation(apperr.FieldError{Field: "employmentIds", Code: "TOO_MANY", Message: "单次排班不能超过 200 名员工。"})
	}
	from, err := parseDate(input.FromDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "fromDate", Code: "INVALID_DATE", Message: "开始日期需为 YYYY-MM-DD。"})
	}
	to, err := parseDate(input.ToDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "toDate", Code: "INVALID_DATE", Message: "结束日期需为 YYYY-MM-DD。"})
	}
	if to.Before(from) {
		return nil, apperr.Validation(apperr.FieldError{Field: "toDate", Code: "INVALID_PERIOD", Message: "结束日期不能早于开始日期。"})
	}
	if to.Sub(from).Hours()/24 > 92 {
		return nil, apperr.Validation(apperr.FieldError{Field: "toDate", Code: "RANGE_TOO_LARGE", Message: "单次排班区间不能超过 92 天。"})
	}
	shift, err := s.store.ShiftByID(ctx, actor.TenantID, input.ShiftID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if shift.Status != ShiftActive {
		return nil, apperr.InvalidState.WithDetail("班次已停用，无法排班。")
	}
	schedules := make([]ShiftSchedule, 0, len(input.EmploymentIDs)*8)
	views := make([]ScheduleView, 0, len(input.EmploymentIDs)*8)
	membershipID := actor.MembershipID
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, employmentID := range input.EmploymentIDs {
			if employmentID == 0 {
				return apperr.Validation(apperr.FieldError{Field: "employmentIds", Code: "INVALID_ID", Message: "员工标识不正确。"})
			}
			for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
				id, idErr := s.store.NewID()
				if idErr != nil {
					return idErr
				}
				record := ShiftSchedule{
					TenantID: actor.TenantID, ID: id, EmploymentID: employmentID,
					ShiftID: shift.ID, WorkDate: day,
					ScheduleSlot: ScheduleSlotPrimary, Status: ScheduleScheduled,
					AssignedByMembershipID: &membershipID,
				}
				if createErr := s.store.UpsertSchedule(tx, record); createErr != nil {
					return createErr
				}
				schedules = append(schedules, record)
				views = append(views, scheduleView(record))
			}
		}
		return s.recordAudit(ctx, tx, "attendance.schedule.assign", "shift_schedule", shift.ID)
	})
	if err != nil {
		return nil, apperr.From(err)
	}
	return views, nil
}

// ListSchedules lists schedule rows for a date range, optionally by employment.
func (s *Service) ListSchedules(ctx context.Context, employmentID uint64, fromDate, toDate string) ([]ScheduleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	from, err := parseDate(fromDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "fromDate", Code: "INVALID_DATE", Message: "开始日期需为 YYYY-MM-DD。"})
	}
	to, err := parseDate(toDate)
	if err != nil {
		return nil, apperr.Validation(apperr.FieldError{Field: "toDate", Code: "INVALID_DATE", Message: "结束日期需为 YYYY-MM-DD。"})
	}
	// Pass an exclusive upper bound: work_date is stored as a date, and comparing
	// date text against a bare YYYY-MM-DD string would drop the final day.
	records, err := s.store.Schedules(ctx, actor.TenantID, employmentID, from, to.AddDate(0, 0, 1))
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]ScheduleView, 0, len(records))
	for _, record := range records {
		views = append(views, scheduleView(record))
	}
	return views, nil
}

func shiftView(record Shift) ShiftView {
	return ShiftView{
		ShiftID: ids.Encode(ids.Shift, record.ID), Code: record.Code, Name: record.Name,
		StartLocalTime: record.StartLocalTime, EndLocalTime: record.EndLocalTime,
		CrossesMidnight: record.CrossesMidnight, BreakMinutes: record.BreakMinutes,
		Timezone: record.Timezone, Status: record.Status,
		WorkMinutes: workMinutesOf(record),
	}
}

func scheduleView(record ShiftSchedule) ScheduleView {
	return ScheduleView{
		ScheduleID:   ids.Encode(ids.ShiftSchedule, record.ID),
		EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		ShiftID:      ids.Encode(ids.Shift, record.ShiftID),
		WorkDate:     record.WorkDate.Format("2006-01-02"), Slot: record.ScheduleSlot, Status: record.Status,
	}
}

func workMinutesOf(record Shift) int {
	start, startErr := parseClock(record.StartLocalTime)
	end, endErr := parseClock(record.EndLocalTime)
	if startErr != nil || endErr != nil {
		return 0
	}
	minutes := end - start
	if minutes <= 0 {
		minutes += 24 * 60
	}
	return minutes - int(record.BreakMinutes)
}

// normalizeClock returns "HH:MM", accepting an optional seconds component.
func normalizeClock(value string) string {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return strings.TrimSpace(value)
	}
	hour, hourErr := strconv.Atoi(parts[0])
	minute, minuteErr := strconv.Atoi(parts[1])
	if hourErr != nil || minuteErr != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return strings.TrimSpace(value)
	}
	return time.Date(2000, 1, 1, hour, minute, 0, 0, time.UTC).Format("15:04")
}
