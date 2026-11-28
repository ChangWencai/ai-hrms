package attendance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// PunchSourceWeb 是自助端网页/移动端打卡的来源编码。
const PunchSourceWeb = "web"

// 打卡时间容差:允许客户端时钟比服务端快 5 分钟。
const punchClockSkew = 5 * time.Minute

// Punch is one clock-in/clock-out record.
type Punch struct {
	// (tenant_id, source_code, source_event_id) 唯一:同一逻辑打卡只能落一行,
	// 与基线 Schema 的 uq_punch_source_event 保持一致,内嵌开发库也据此去重。
	TenantID           uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_punch_source_event,priority:1"`
	ID                 uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID       uint64    `gorm:"column:employment_id;not null"`
	SourceCode         string    `gorm:"column:source_code;size:32;not null;uniqueIndex:uq_punch_source_event,priority:2"`
	SourceEventID      *string   `gorm:"column:source_event_id;size:128;uniqueIndex:uq_punch_source_event,priority:3"`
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

// CreatePunchInput is one self-service clock-in/clock-out request.
type CreatePunchInput struct {
	EmploymentID uint64
	PunchType    string
	PunchedAt    string
	Timezone     string
	Location     string
}

// CreatePunch records a self-service punch. The logical punch is deduplicated by
// a deterministic source event id, so retries of the same punch never create a
// second row even if the client loses the response.
func (s *Service) CreatePunch(ctx context.Context, input CreatePunchInput, meta RequestMeta) (PunchView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PunchView{}, err
	}
	key := strings.TrimSpace(meta.IdempotencyKey)
	if key == "" {
		return PunchView{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "打卡必须携带 Idempotency-Key 请求头。"})
	}
	punchType := strings.TrimSpace(input.PunchType)
	if punchType != PunchTypeIn && punchType != PunchTypeOut {
		return PunchView{}, apperr.Validation(apperr.FieldError{Field: "punchType", Code: "INVALID_PUNCH_TYPE", Message: "打卡类型仅支持 in 或 out。"})
	}
	now := s.now().UTC()
	punchedAt := now
	if trimmed := strings.TrimSpace(input.PunchedAt); trimmed != "" {
		parsed, parseErr := parseTimestamp(trimmed)
		if parseErr != nil {
			return PunchView{}, apperr.Validation(apperr.FieldError{Field: "punchedAt", Code: "INVALID_TIMESTAMP", Message: "打卡时间必须为 RFC3339 格式。"})
		}
		punchedAt = parsed
	}
	if punchedAt.After(now.Add(punchClockSkew)) {
		return PunchView{}, apperr.Validation(apperr.FieldError{Field: "punchedAt", Code: "FUTURE_PUNCH", Message: "打卡时间不能晚于当前时间。"})
	}
	// 自助打卡只能落本人的用工关系;运营代录走补卡审批。
	employment, employmentErr := s.selfEmployment(ctx, input.EmploymentID)
	if employmentErr != nil {
		return PunchView{}, apperr.From(employmentErr)
	}
	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	eventID := punchSourceEventID(employment.EmploymentID, punchType, punchedAt)
	hash := requestHash("punch.create",
		ids.Encode(ids.Membership, actor.MembershipID),
		strconv.FormatUint(employment.EmploymentID, 10),
		punchType, punchedAt.Format(time.RFC3339Nano), timezone,
	)
	punchID := uint64(0)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     "attendance.punch.create",
			Key:               key,
			RequestHash:       hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if reservation.Replay {
			punchID = reservation.RefID
			return nil
		}
		id, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		record := Punch{
			TenantID: actor.TenantID, ID: id, EmploymentID: employment.EmploymentID,
			SourceCode: PunchSourceWeb, SourceEventID: &eventID,
			PunchType: punchType, PunchedAtUTC: punchedAt, Timezone: timezone,
		}
		if location := strings.TrimSpace(input.Location); location != "" {
			ciphertext, encryptErr := s.cipher.EncryptString(location)
			if encryptErr != nil {
				return apperr.Internal
			}
			record.LocationCiphertext = ciphertext
		}
		if createErr := s.store.CreatePunch(tx, record); createErr != nil {
			if !store.IsDuplicate(createErr) {
				return createErr
			}
			// 同一时刻同一类型的打卡已存在(客户端重试或重复点击):返回已有记录。
			existing, lookupErr := s.store.PunchBySourceEventTx(tx, actor.TenantID, PunchSourceWeb, eventID)
			if lookupErr != nil {
				return lookupErr
			}
			punchID = existing.ID
			return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "attendance_punch", existing.ID)
		}
		punchID = id
		if auditErr := s.recordAudit(ctx, tx, "attendance.punch.create", "attendance_punch", id); auditErr != nil {
			return auditErr
		}
		return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "attendance_punch", id)
	})
	if err != nil {
		return PunchView{}, apperr.From(err)
	}
	record, err := s.store.PunchByID(ctx, actor.TenantID, punchID)
	if err != nil {
		return PunchView{}, apperr.From(err)
	}
	return PunchView{
		PunchID: ids.Encode(ids.AttendancePunch, record.ID), EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		PunchType: record.PunchType, PunchedAt: record.PunchedAtUTC, Timezone: record.Timezone, SourceCode: record.SourceCode,
	}, nil
}

// punchSourceEventID derives a stable id for one logical punch so duplicate
// submissions map to the same unique key instead of a second row.
func punchSourceEventID(employmentID uint64, punchType string, punchedAt time.Time) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{
		strconv.FormatUint(employmentID, 10), punchType, strconv.FormatInt(punchedAt.UnixMilli(), 10),
	}, "\x1f")))
	return hex.EncodeToString(digest[:])
}

// ResolveSelfEmployment validates that the requested employment belongs to the
// calling member and returns it; an empty request resolves the single eligible
// employment of the caller.
func (s *Service) ResolveSelfEmployment(ctx context.Context, requested uint64) (uint64, error) {
	employment, err := s.selfEmployment(ctx, requested)
	if err != nil {
		return 0, apperr.From(err)
	}
	return employment.EmploymentID, nil
}
