package attendance

import (
	"context"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Punch is one clock-in/clock-out record.
type Punch struct {
	TenantID           uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                 uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID       uint64    `gorm:"column:employment_id;not null"`
	SourceCode         string    `gorm:"column:source_code;size:32;not null"`
	SourceEventID      *string   `gorm:"column:source_event_id;size:128"`
	PunchType          string    `gorm:"column:punch_type;size:24;not null"`
	PunchedAtUTC       time.Time `gorm:"column:punched_at_utc;not null"`
	Timezone           string    `gorm:"column:timezone;size:64;not null"`
	LocationCiphertext []byte    `gorm:"column:location_ciphertext;type:varbinary(1024)"`
	DeviceRef          *string   `gorm:"column:device_ref;size:128"`
	RawPayloadHash     []byte    `gorm:"column:raw_payload_hash;type:binary(32)"`
	CreatedAt          time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (Punch) TableName() string { return "attendance_punches" }

// PunchView is the API projection of one attendance record.
type PunchView struct {
	PunchID      string    `json:"punchId"`
	EmploymentID string    `json:"employmentId"`
	PunchType    string    `json:"punchType"`
	PunchedAt    time.Time `json:"punchedAt"`
	Timezone     string    `json:"timezone"`
	SourceCode   string    `json:"sourceCode"`
}

// ListPunches returns attendance records, scoped to the caller unless the caller
// may read all records. Dates are inclusive ISO dates.
func (s *Service) ListPunches(ctx context.Context, employmentID uint64, from, to string, limit int) ([]PunchView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if employmentID == 0 {
		return nil, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "REQUIRED", Message: "请指定员工用工关系。"})
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var fromDay, toDay time.Time
	if from != "" {
		parsed, parseErr := time.Parse("2006-01-02", from)
		if parseErr != nil {
			return nil, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_DATE", Message: "from 需为 YYYY-MM-DD 日期。"})
		}
		fromDay = parsed
	}
	if to != "" {
		parsed, parseErr := time.Parse("2006-01-02", to)
		if parseErr != nil {
			return nil, apperr.Validation(apperr.FieldError{Field: "to", Code: "INVALID_DATE", Message: "to 需为 YYYY-MM-DD 日期。"})
		}
		toDay = parsed
	}
	if !fromDay.IsZero() && !toDay.IsZero() && fromDay.After(toDay) {
		return nil, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_RANGE", Message: "开始日期不能晚于结束日期。"})
	}
	query := s.store.DB().WithContext(ctx).Where("tenant_id = ? AND employment_id = ?", actor.TenantID, employmentID)
	if !fromDay.IsZero() {
		query = query.Where("punched_at_utc >= ?", fromDay.UTC())
	}
	if !toDay.IsZero() {
		query = query.Where("punched_at_utc < ?", toDay.AddDate(0, 0, 1).UTC())
	}
	var records []Punch
	if err := query.Order("punched_at_utc DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, apperr.Internal
	}
	views := make([]PunchView, 0, len(records))
	for _, record := range records {
		views = append(views, PunchView{
			PunchID: ids.Encode(ids.AttendancePunch, record.ID), EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
			PunchType: record.PunchType, PunchedAt: record.PunchedAtUTC, Timezone: record.Timezone, SourceCode: record.SourceCode,
		})
	}
	return views, nil
}
