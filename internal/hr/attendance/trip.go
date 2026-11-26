package attendance

import (
	"context"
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

// Business trip status values.
const (
	TripSubmitted = "submitted"
	TripApproved  = "approved"
	TripRejected  = "rejected"
	TripWithdrawn = "withdrawn"
)

// SubjectBusinessTripApplication binds trip requests to the approval workflow.
const SubjectBusinessTripApplication = "business_trip_application"

// BusinessTripApplication is one trip request.
type BusinessTripApplication struct {
	TenantID              uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                    uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ApplicationNo         string    `gorm:"column:application_no;size:64;not null"`
	EmploymentID          uint64    `gorm:"column:employment_id;not null"`
	DestinationCiphertext []byte    `gorm:"column:destination_ciphertext;type:varbinary(2048);not null"`
	StartsAtUTC           time.Time `gorm:"column:starts_at_utc;not null"`
	EndsAtUTC             time.Time `gorm:"column:ends_at_utc;not null"`
	Timezone              string    `gorm:"column:timezone;size:64;not null"`
	PurposeCiphertext     []byte    `gorm:"column:purpose_ciphertext;type:varbinary(2048)"`
	Status                string    `gorm:"column:status;size:24;not null;default:draft"`
	WorkflowInstanceID    *uint64   `gorm:"column:workflow_instance_id"`
	CreatedAt             time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (BusinessTripApplication) TableName() string { return "business_trip_applications" }

// BusinessTripView is the API projection of a trip request.
type BusinessTripView struct {
	ApplicationID      string    `json:"applicationId"`
	ApplicationNo      string    `json:"applicationNo"`
	EmploymentID       string    `json:"employmentId"`
	Destination        string    `json:"destination,omitempty"`
	StartsAt           time.Time `json:"startsAt"`
	EndsAt             time.Time `json:"endsAt"`
	Timezone           string    `json:"timezone"`
	Purpose            string    `json:"purpose,omitempty"`
	Status             string    `json:"status"`
	WorkflowInstanceID *string   `json:"workflowInstanceId,omitempty"`
	AllowedActions     []string  `json:"allowedActions"`
	CreatedAt          time.Time `json:"createdAt"`
}

// SubmitBusinessTripInput creates a trip request.
type SubmitBusinessTripInput struct {
	EmploymentID uint64
	Destination  string
	StartsAt     string
	EndsAt       string
	Purpose      string
}

// SubmitBusinessTrip creates a trip request and starts its approval workflow.
func (s *Service) SubmitBusinessTrip(ctx context.Context, input SubmitBusinessTripInput, meta RequestMeta) (BusinessTripView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return BusinessTripView{}, err
	}
	key := strings.TrimSpace(meta.IdempotencyKey)
	if key == "" {
		return BusinessTripView{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "提交出差申请必须携带 Idempotency-Key 请求头。"})
	}
	destination := strings.TrimSpace(input.Destination)
	if destination == "" || len(destination) > 200 {
		return BusinessTripView{}, apperr.Validation(apperr.FieldError{Field: "destination", Code: "INVALID_DESTINATION", Message: "出差目的地不能为空且不超过 200 个字符。"})
	}
	from, err := parseTimestamp(input.StartsAt)
	if err != nil {
		return BusinessTripView{}, apperr.Validation(apperr.FieldError{Field: "startsAt", Code: "INVALID_TIMESTAMP", Message: "开始时间必须为 RFC3339 格式。"})
	}
	to, err := parseTimestamp(input.EndsAt)
	if err != nil {
		return BusinessTripView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "INVALID_TIMESTAMP", Message: "结束时间必须为 RFC3339 格式。"})
	}
	if !to.After(from) {
		return BusinessTripView{}, apperr.Validation(apperr.FieldError{Field: "endsAt", Code: "INVALID_PERIOD", Message: "结束时间必须晚于开始时间。"})
	}
	// Resolve the requester's own employment when the client omits it.
	employment, employmentErr := s.selfEmployment(ctx, input.EmploymentID)
	if employmentErr != nil {
		return BusinessTripView{}, apperr.From(employmentErr)
	}
	input.EmploymentID = employment.EmploymentID
	hash := requestHash("trip.submit",
		ids.Encode(ids.Membership, actor.MembershipID),
		strconv.FormatUint(input.EmploymentID, 10),
		destination, input.StartsAt, input.EndsAt, input.Purpose,
	)
	applicationID := uint64(0)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     "attendance.trip.submit",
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
		appID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		destinationCiphertext, encryptErr := s.cipher.EncryptString(destination)
		if encryptErr != nil {
			return apperr.Internal
		}
		app := BusinessTripApplication{
			TenantID: actor.TenantID, ID: appID,
			ApplicationNo: fmt.Sprintf("BT-%d-%s", s.now().UTC().Year(), strings.ToUpper(strconv.FormatUint(appID, 36))),
			EmploymentID:  input.EmploymentID, DestinationCiphertext: destinationCiphertext,
			StartsAtUTC: from, EndsAtUTC: to, Timezone: "Asia/Shanghai", Status: TripSubmitted,
		}
		if purpose := strings.TrimSpace(input.Purpose); purpose != "" {
			ciphertext, purposeErr := s.cipher.EncryptString(purpose)
			if purposeErr != nil {
				return apperr.Internal
			}
			app.PurposeCiphertext = ciphertext
		}
		if createErr := s.store.CreateBusinessTrip(tx, app); createErr != nil {
			return createErr
		}
		if emitErr := s.emitBusinessTripSubmitted(ctx, tx, app); emitErr != nil {
			return emitErr
		}
		applicationID = appID
		return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "business_trip_application", appID)
	})
	if err != nil {
		return BusinessTripView{}, apperr.From(err)
	}
	return s.GetBusinessTrip(ctx, applicationID)
}

// ListBusinessTrips lists trip requests for the tenant.
func (s *Service) ListBusinessTrips(ctx context.Context, status string) ([]BusinessTripView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.BusinessTrips(ctx, actor.TenantID, status, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]BusinessTripView, 0, len(records))
	for _, record := range records {
		views = append(views, s.businessTripView(record))
	}
	return views, nil
}

// GetBusinessTrip loads one trip request.
func (s *Service) GetBusinessTrip(ctx context.Context, applicationID uint64) (BusinessTripView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return BusinessTripView{}, err
	}
	record, err := s.store.BusinessTripByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return BusinessTripView{}, apperr.From(err)
	}
	return s.businessTripView(record), nil
}

func (s *Service) businessTripView(record BusinessTripApplication) BusinessTripView {
	view := BusinessTripView{
		ApplicationID: ids.Encode(ids.BusinessTrip, record.ID), ApplicationNo: record.ApplicationNo,
		EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		StartsAt:     record.StartsAtUTC, EndsAt: record.EndsAtUTC, Timezone: record.Timezone,
		Status: record.Status, AllowedActions: []string{}, CreatedAt: record.CreatedAt,
	}
	if len(record.DestinationCiphertext) > 0 {
		if destination, decryptErr := s.cipher.DecryptString(record.DestinationCiphertext); decryptErr == nil {
			view.Destination = destination
		}
	}
	if len(record.PurposeCiphertext) > 0 {
		if purpose, decryptErr := s.cipher.DecryptString(record.PurposeCiphertext); decryptErr == nil {
			view.Purpose = purpose
		}
	}
	if record.WorkflowInstanceID != nil {
		encoded := ids.Encode(ids.WorkflowInst, *record.WorkflowInstanceID)
		view.WorkflowInstanceID = &encoded
	}
	if record.Status == TripSubmitted {
		view.AllowedActions = append(view.AllowedActions, "withdraw")
	}
	return view
}

func (s *Service) emitBusinessTripSubmitted(ctx context.Context, tx *gorm.DB, app BusinessTripApplication) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"subjectType":               SubjectBusinessTripApplication,
		"subjectId":                 ids.Encode(ids.Reference, app.ID),
		"requesterMembershipId":     ids.Encode(ids.Membership, actor.MembershipID),
		"employmentId":              ids.Encode(ids.Employment, app.EmploymentID),
		"businessTripApplicationId": ids.Encode(ids.BusinessTrip, app.ID),
		"status":                    app.Status,
		"variables": map[string]any{
			"startsAt": app.StartsAtUTC.Format(time.RFC3339),
			"endsAt":   app.EndsAtUTC.Format(time.RFC3339),
		},
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
		AggregateType:    "business_trip_application",
		AggregateID:      app.ID,
		AggregateVersion: 1,
		Type:             EventBusinessTripSubmitted,
		Data:             payload,
	})
	return err
}

// HandleBusinessTripWorkflowEvent applies approval outcomes to trip requests.
func (s *Service) handleBusinessTripWorkflowEvent(ctx context.Context, tenantID, applicationID uint64, eventKind string) error {
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		application, loadErr := s.store.BusinessTripByIDTx(tx, tenantID, applicationID)
		if loadErr != nil {
			return loadErr
		}
		switch eventKind {
		case "started":
			if application.Status != TripSubmitted {
				return nil
			}
			return nil
		case "completed":
			if application.Status == TripApproved {
				return nil
			}
			return s.store.UpdateBusinessTrip(tx, tenantID, applicationID, map[string]any{"status": TripApproved})
		case "rejected":
			if application.Status == TripRejected {
				return nil
			}
			return s.store.UpdateBusinessTrip(tx, tenantID, applicationID, map[string]any{"status": TripRejected})
		case "cancelled":
			return s.store.UpdateBusinessTrip(tx, tenantID, applicationID, map[string]any{"status": TripWithdrawn})
		}
		return nil
	})
}
