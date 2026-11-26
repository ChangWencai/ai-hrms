package attendance

import (
	"context"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"gorm.io/gorm"
)

// Attendance adjustment status values.
const (
	AdjustmentPending   = "pending"
	AdjustmentApproved  = "approved"
	AdjustmentRejected  = "rejected"
	AdjustmentWithdrawn = "withdrawn"
)

// Punch types accepted by an adjustment.
const (
	PunchTypeIn  = "in"
	PunchTypeOut = "out"
)

// SubjectAttendanceAdjustment binds punch corrections to the approval workflow.
const SubjectAttendanceAdjustment = "attendance_adjustment"

// AttendanceAdjustment is one punch correction request.
type AttendanceAdjustment struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID          uint64     `gorm:"column:employment_id;not null"`
	OriginalPunchID       *uint64    `gorm:"column:original_punch_id"`
	RequestedPunchType    string     `gorm:"column:requested_punch_type;size:24;not null"`
	RequestedPunchAtUTC   time.Time  `gorm:"column:requested_punch_at_utc;not null"`
	ReasonCiphertext      []byte     `gorm:"column:reason_ciphertext;type:varbinary(2048)"`
	Status                string     `gorm:"column:status;size:24;not null;default:pending"`
	WorkflowInstanceID    *uint64    `gorm:"column:workflow_instance_id"`
	DecidedByMembershipID *uint64    `gorm:"column:decided_by_membership_id"`
	DecidedAt             *time.Time `gorm:"column:decided_at"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (AttendanceAdjustment) TableName() string { return "attendance_adjustments" }

// AttendanceAdjustmentView is the API projection of a correction request.
type AttendanceAdjustmentView struct {
	AdjustmentID       string    `json:"adjustmentId"`
	EmploymentID       string    `json:"employmentId"`
	OriginalPunchID    *string   `json:"originalPunchId,omitempty"`
	RequestedPunchType string    `json:"requestedPunchType"`
	RequestedPunchAt   time.Time `json:"requestedPunchAt"`
	Reason             string    `json:"reason,omitempty"`
	Status             string    `json:"status"`
	WorkflowInstanceID *string   `json:"workflowInstanceId,omitempty"`
	AllowedActions     []string  `json:"allowedActions"`
	CreatedAt          time.Time `json:"createdAt"`
}

// SubmitAdjustmentInput creates a punch correction request.
type SubmitAdjustmentInput struct {
	EmploymentID    uint64
	OriginalPunchID uint64
	PunchType       string
	PunchAt         string
	Reason          string
}

// SubmitAdjustment creates a correction request and starts its workflow.
func (s *Service) SubmitAdjustment(ctx context.Context, input SubmitAdjustmentInput, meta RequestMeta) (AttendanceAdjustmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return AttendanceAdjustmentView{}, err
	}
	key := strings.TrimSpace(meta.IdempotencyKey)
	if key == "" {
		return AttendanceAdjustmentView{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "提交补卡申请必须携带 Idempotency-Key 请求头。"})
	}
	punchType := strings.TrimSpace(input.PunchType)
	if punchType != PunchTypeIn && punchType != PunchTypeOut {
		return AttendanceAdjustmentView{}, apperr.Validation(apperr.FieldError{Field: "punchType", Code: "INVALID_PUNCH_TYPE", Message: "补卡类型仅支持 in 或 out。"})
	}
	punchAt, err := parseTimestamp(input.PunchAt)
	if err != nil {
		return AttendanceAdjustmentView{}, apperr.Validation(apperr.FieldError{Field: "punchAt", Code: "INVALID_TIMESTAMP", Message: "补卡时间必须为 RFC3339 格式。"})
	}
	if punchAt.After(s.now().UTC().Add(5 * time.Minute)) {
		return AttendanceAdjustmentView{}, apperr.Validation(apperr.FieldError{Field: "punchAt", Code: "FUTURE_PUNCH", Message: "补卡时间不能晚于当前时间。"})
	}
	// Resolve the requester's own employment when the client omits it.
	employment, employmentErr := s.selfEmployment(ctx, input.EmploymentID)
	if employmentErr != nil {
		return AttendanceAdjustmentView{}, apperr.From(employmentErr)
	}
	input.EmploymentID = employment.EmploymentID
	hash := requestHash("adjustment.submit",
		ids.Encode(ids.Membership, actor.MembershipID),
		strconv.FormatUint(input.EmploymentID, 10),
		strconv.FormatUint(input.OriginalPunchID, 10),
		punchType, input.PunchAt, input.Reason,
	)
	adjustmentID := uint64(0)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     "attendance.adjustment.submit",
			Key:               key,
			RequestHash:       hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if reservation.Replay {
			adjustmentID = reservation.RefID
			return nil
		}
		id, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		record := AttendanceAdjustment{
			TenantID: actor.TenantID, ID: id, EmploymentID: input.EmploymentID,
			RequestedPunchType: punchType, RequestedPunchAtUTC: punchAt, Status: AdjustmentPending,
		}
		if input.OriginalPunchID != 0 {
			originalID := input.OriginalPunchID
			record.OriginalPunchID = &originalID
		}
		if reason := strings.TrimSpace(input.Reason); reason != "" {
			ciphertext, encryptErr := s.cipher.EncryptString(reason)
			if encryptErr != nil {
				return apperr.Internal
			}
			record.ReasonCiphertext = ciphertext
		}
		if createErr := s.store.CreateAdjustment(tx, record); createErr != nil {
			return createErr
		}
		if emitErr := s.emitAdjustmentSubmitted(ctx, tx, record); emitErr != nil {
			return emitErr
		}
		adjustmentID = id
		return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "attendance_adjustment", id)
	})
	if err != nil {
		return AttendanceAdjustmentView{}, apperr.From(err)
	}
	return s.GetAdjustment(ctx, adjustmentID)
}

// ListAdjustments lists correction requests for the tenant.
func (s *Service) ListAdjustments(ctx context.Context, status string) ([]AttendanceAdjustmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Adjustments(ctx, actor.TenantID, status, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]AttendanceAdjustmentView, 0, len(records))
	for _, record := range records {
		views = append(views, s.adjustmentView(record))
	}
	return views, nil
}

// GetAdjustment loads one correction request.
func (s *Service) GetAdjustment(ctx context.Context, adjustmentID uint64) (AttendanceAdjustmentView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return AttendanceAdjustmentView{}, err
	}
	record, err := s.store.AdjustmentByID(ctx, actor.TenantID, adjustmentID)
	if err != nil {
		return AttendanceAdjustmentView{}, apperr.From(err)
	}
	return s.adjustmentView(record), nil
}

func (s *Service) adjustmentView(record AttendanceAdjustment) AttendanceAdjustmentView {
	view := AttendanceAdjustmentView{
		AdjustmentID: ids.Encode(ids.Adjustment, record.ID), EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		RequestedPunchType: record.RequestedPunchType, RequestedPunchAt: record.RequestedPunchAtUTC,
		Status: record.Status, AllowedActions: []string{}, CreatedAt: record.CreatedAt,
	}
	if record.OriginalPunchID != nil {
		encoded := ids.Encode(ids.AttendancePunch, *record.OriginalPunchID)
		view.OriginalPunchID = &encoded
	}
	if len(record.ReasonCiphertext) > 0 {
		if reason, decryptErr := s.cipher.DecryptString(record.ReasonCiphertext); decryptErr == nil {
			view.Reason = reason
		}
	}
	if record.WorkflowInstanceID != nil {
		encoded := ids.Encode(ids.WorkflowInst, *record.WorkflowInstanceID)
		view.WorkflowInstanceID = &encoded
	}
	if record.Status == AdjustmentPending {
		view.AllowedActions = append(view.AllowedActions, "withdraw")
	}
	return view
}

func (s *Service) emitAdjustmentSubmitted(ctx context.Context, tx *gorm.DB, record AttendanceAdjustment) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"subjectType":            SubjectAttendanceAdjustment,
		"subjectId":              ids.Encode(ids.Reference, record.ID),
		"requesterMembershipId":  ids.Encode(ids.Membership, actor.MembershipID),
		"employmentId":           ids.Encode(ids.Employment, record.EmploymentID),
		"attendanceAdjustmentId": ids.Encode(ids.Adjustment, record.ID),
		"requestedPunchType":     record.RequestedPunchType,
		"status":                 record.Status,
		"variables": map[string]any{
			"requestedPunchType": record.RequestedPunchType,
			"requestedPunchAt":   record.RequestedPunchAtUTC.Format(time.RFC3339),
		},
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
		AggregateType:    "attendance_adjustment",
		AggregateID:      record.ID,
		AggregateVersion: 1,
		Type:             EventAdjustmentSubmitted,
		Data:             payload,
	})
	return err
}

// handleAdjustmentWorkflowEvent applies approval outcomes to correction requests.
// An approved correction creates the requested punch so attendance records and
// any later aggregation see the corrected time.
func (s *Service) handleAdjustmentWorkflowEvent(ctx context.Context, tenantID, adjustmentID uint64, eventKind string) error {
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		record, loadErr := s.store.AdjustmentByIDTx(tx, tenantID, adjustmentID)
		if loadErr != nil {
			return loadErr
		}
		now := s.now().UTC()
		switch eventKind {
		case "completed":
			if record.Status == AdjustmentApproved {
				return nil
			}
			punchID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			punch := Punch{
				TenantID: tenantID, ID: punchID, EmploymentID: record.EmploymentID,
				SourceCode: "adjustment", PunchType: record.RequestedPunchType,
				PunchedAtUTC: record.RequestedPunchAtUTC, Timezone: "Asia/Shanghai",
			}
			if createErr := s.store.CreatePunch(tx, punch); createErr != nil {
				return createErr
			}
			return s.store.UpdateAdjustment(tx, tenantID, adjustmentID, map[string]any{
				"status": AdjustmentApproved, "decided_at": now,
			})
		case "rejected":
			if record.Status == AdjustmentRejected {
				return nil
			}
			return s.store.UpdateAdjustment(tx, tenantID, adjustmentID, map[string]any{
				"status": AdjustmentRejected, "decided_at": now,
			})
		case "cancelled":
			return s.store.UpdateAdjustment(tx, tenantID, adjustmentID, map[string]any{"status": AdjustmentWithdrawn})
		}
		return nil
	})
}
