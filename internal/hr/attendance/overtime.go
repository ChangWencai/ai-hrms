package attendance

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"gorm.io/gorm"
)

// Overtime status values.
const (
	OvertimeSubmitted = "submitted"
	OvertimeApproved  = "approved"
	OvertimeRejected  = "rejected"
	OvertimeWithdrawn = "withdrawn"
)

// Overtime compensation types.
const (
	OvertimePay     = "pay"
	OvertimeTimeOff = "time_off"
)

// SubjectOvertimeApplication binds overtime requests to the approval workflow.
const SubjectOvertimeApplication = "overtime_application"

// OvertimeApplication is one overtime request.
type OvertimeApplication struct {
	TenantID           uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                 uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ApplicationNo      string    `gorm:"column:application_no;size:64;not null"`
	EmploymentID       uint64    `gorm:"column:employment_id;not null"`
	StartsAtUTC        time.Time `gorm:"column:starts_at_utc;not null"`
	EndsAtUTC          time.Time `gorm:"column:ends_at_utc;not null"`
	Timezone           string    `gorm:"column:timezone;size:64;not null"`
	RequestedMinutes   uint32    `gorm:"column:requested_minutes;not null"`
	ApprovedMinutes    *uint32   `gorm:"column:approved_minutes"`
	CompensationType   string    `gorm:"column:compensation_type;size:24;not null"`
	ReasonCiphertext   []byte    `gorm:"column:reason_ciphertext;type:varbinary(2048)"`
	Status             string    `gorm:"column:status;size:24;not null;default:draft"`
	WorkflowInstanceID *uint64   `gorm:"column:workflow_instance_id"`
	CreatedAt          time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt          time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (OvertimeApplication) TableName() string { return "overtime_applications" }

// OvertimeView is the API projection of an overtime request.
type OvertimeView struct {
	ApplicationID      string    `json:"applicationId"`
	ApplicationNo      string    `json:"applicationNo"`
	EmploymentID       string    `json:"employmentId"`
	StartsAt           time.Time `json:"startsAt"`
	EndsAt             time.Time `json:"endsAt"`
	Timezone           string    `json:"timezone"`
	RequestedMinutes   uint32    `json:"requestedMinutes"`
	ApprovedMinutes    *uint32   `json:"approvedMinutes,omitempty"`
	CompensationType   string    `json:"compensationType"`
	Reason             string    `json:"reason,omitempty"`
	Status             string    `json:"status"`
	WorkflowInstanceID *string   `json:"workflowInstanceId,omitempty"`
	AllowedActions     []string  `json:"allowedActions"`
	CreatedAt          time.Time `json:"createdAt"`
}

// SubmitOvertimeInput creates an overtime request.
type SubmitOvertimeInput struct {
	EmploymentID     uint64
	StartsAt         string
	EndsAt           string
	CompensationType string
	Reason           string
}

// SubmitOvertime creates an overtime request and starts its approval workflow.
func (s *Service) SubmitOvertime(ctx context.Context, input SubmitOvertimeInput, meta RequestMeta) (OvertimeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OvertimeView{}, err
	}
	key := strings.TrimSpace(meta.IdempotencyKey)
	if key == "" {
		return OvertimeView{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "提交加班申请必须携带 Idempotency-Key 请求头。"})
	}
	from, err := parseTimestamp(input.StartsAt)
	if err != nil {
		return OvertimeView{}, apperr.Validation(apperr.FieldError{Field: "startsAt", Code: "INVALID_TIMESTAMP", Message: "开始时间必须为 RFC3339 格式。"})
	}
	to, err := parseTimestamp(input.EndsAt)
	if err != nil {
		return OvertimeView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "INVALID_TIMESTAMP", Message: "结束时间必须为 RFC3339 格式。"})
	}
	if !to.After(from) {
		return OvertimeView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "INVALID_PERIOD", Message: "结束时间必须晚于开始时间。"})
	}
	minutes := uint32(to.Sub(from).Minutes())
	if minutes == 0 {
		return OvertimeView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "TOO_SHORT", Message: "加班时长至少 1 分钟。"})
	}
	compensation := strings.TrimSpace(input.CompensationType)
	if compensation == "" {
		compensation = OvertimePay
	}
	if compensation != OvertimePay && compensation != OvertimeTimeOff {
		return OvertimeView{}, apperr.Validation(apperr.FieldError{Field: "compensationType", Code: "INVALID_TYPE", Message: "补偿方式仅支持 pay 或 time_off。"})
	}
	// Resolve the requester's own employment when the client omits it, so
	// self-service submissions never write an empty employment reference.
	employment, employmentErr := s.selfEmployment(ctx, input.EmploymentID)
	if employmentErr != nil {
		return OvertimeView{}, apperr.From(employmentErr)
	}
	input.EmploymentID = employment.EmploymentID
	hash := requestHash("overtime.submit",
		ids.Encode(ids.Membership, actor.MembershipID),
		strconv.FormatUint(input.EmploymentID, 10),
		input.StartsAt, input.EndsAt, compensation, input.Reason,
	)
	applicationID := uint64(0)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     "attendance.overtime.submit",
			Key:               key,
			RequestHash:       hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if reservation.Replay {
			applicationID = reservation.RefID
			return nil
		}
		app := OvertimeApplication{
			TenantID: actor.TenantID, ID: 0, EmploymentID: input.EmploymentID,
			StartsAtUTC: from, EndsAtUTC: to, Timezone: "Asia/Shanghai",
			RequestedMinutes: minutes, CompensationType: compensation,
			Status: OvertimeSubmitted,
		}
		appID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		app.ID = appID
		app.ApplicationNo = fmt.Sprintf("OT-%d-%s", s.now().UTC().Year(), strings.ToUpper(strconv.FormatUint(appID, 36)))
		if reason := strings.TrimSpace(input.Reason); reason != "" {
			ciphertext, encryptErr := s.cipher.EncryptString(reason)
			if encryptErr != nil {
				return apperr.Internal
			}
			app.ReasonCiphertext = ciphertext
		}
		if createErr := s.store.CreateOvertime(tx, app); createErr != nil {
			return createErr
		}
		if emitErr := s.emitOvertimeSubmitted(ctx, tx, app); emitErr != nil {
			return emitErr
		}
		applicationID = appID
		return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "overtime_application", appID)
	})
	if err != nil {
		return OvertimeView{}, apperr.From(err)
	}
	return s.GetOvertime(ctx, applicationID)
}

// ListOvertime lists overtime requests for the tenant.
func (s *Service) ListOvertime(ctx context.Context, status string) ([]OvertimeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.OvertimeApplications(ctx, actor.TenantID, status, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]OvertimeView, 0, len(records))
	for _, record := range records {
		views = append(views, s.overtimeView(ctx, record))
	}
	return views, nil
}

// GetOvertime loads one overtime request.
func (s *Service) GetOvertime(ctx context.Context, applicationID uint64) (OvertimeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OvertimeView{}, err
	}
	record, err := s.store.OvertimeByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return OvertimeView{}, apperr.From(err)
	}
	return s.overtimeView(ctx, record), nil
}

func (s *Service) overtimeView(ctx context.Context, record OvertimeApplication) OvertimeView {
	view := OvertimeView{
		ApplicationID: ids.Encode(ids.Overtime, record.ID), ApplicationNo: record.ApplicationNo,
		EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		StartsAt:     record.StartsAtUTC, EndsAt: record.EndsAtUTC, Timezone: record.Timezone,
		RequestedMinutes: record.RequestedMinutes, ApprovedMinutes: record.ApprovedMinutes,
		CompensationType: record.CompensationType, Status: record.Status,
		AllowedActions: []string{}, CreatedAt: record.CreatedAt,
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
	if record.Status == OvertimeSubmitted {
		view.AllowedActions = append(view.AllowedActions, "withdraw")
	}
	return view
}

func (s *Service) emitOvertimeSubmitted(ctx context.Context, tx *gorm.DB, app OvertimeApplication) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"subjectType":           SubjectOvertimeApplication,
		"subjectId":             ids.Encode(ids.Reference, app.ID),
		"requesterMembershipId": ids.Encode(ids.Membership, actor.MembershipID),
		"employmentId":          ids.Encode(ids.Employment, app.EmploymentID),
		"overtimeApplicationId": ids.Encode(ids.Overtime, app.ID),
		"requestedMinutes":      app.RequestedMinutes,
		"status":                app.Status,
		"variables": map[string]any{
			"requestedMinutes": app.RequestedMinutes,
			"startsAt":         app.StartsAtUTC.Format(time.RFC3339),
			"endsAt":           app.EndsAtUTC.Format(time.RFC3339),
			"compensationType": app.CompensationType,
		},
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
		AggregateType:    "overtime_application",
		AggregateID:      app.ID,
		AggregateVersion: 1,
		Type:             EventOvertimeSubmitted,
		Data:             payload,
	})
	return err
}

var _ = errors.New
