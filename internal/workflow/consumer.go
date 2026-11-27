package workflow

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
)

// ConsumerCode identifies the workflow submission consumer in the inbox.
const ConsumerCode = "workflow.submission"

// submittedEventTypes are the business submission events the engine consumes.
var submittedEventTypes = map[string]string{
	"com.aihr.attendance.leave_application.submitted.v1":         SubjectLeaveApplication,
	"com.aihr.attendance.overtime_application.submitted.v1":      SubjectOvertimeApplication,
	"com.aihr.attendance.business_trip_application.submitted.v1": SubjectBusinessTripApplication,
	"com.aihr.attendance.attendance_adjustment.submitted.v1":     SubjectAttendanceAdjustment,
	"com.aihr.employee.onboarding_case.submitted.v1":             SubjectOnboardingCase,
	"com.aihr.employee.probation_review.submitted.v1":            SubjectProbationReview,
	"com.aihr.employee.offboarding_case.submitted.v1":            SubjectOffboardingCase,
}

type submittedPayload struct {
	SubjectType           string         `json:"subjectType"`
	SubjectID             string         `json:"subjectId"`
	RequesterMembershipID string         `json:"requesterMembershipId"`
	Variables             map[string]any `json:"variables,omitempty"`
}

// HandleEvent consumes one submission event, deduplicated by the inbox.
func (s *Service) HandleEvent(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	subjectType, ok := submittedEventTypes[message.Envelope.Type]
	if !ok {
		return nil
	}
	if boxes == nil {
		return errors.New("workflow consumer requires an inbox store")
	}
	envelope := message.Envelope
	recordID, already, err := boxes.Begin(ctx, ConsumerCode, envelope)
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	startErr := s.handleSubmitted(ctx, envelope, subjectType)
	if startErr != nil {
		_ = boxes.Discard(ctx, envelope.TenantID, recordID)
		if apperr.Is(startErr, "RESOURCE_NOT_FOUND") {
			return nil
		}
		return startErr
	}
	return boxes.Complete(ctx, envelope.TenantID, recordID)
}

func (s *Service) handleSubmitted(ctx context.Context, envelope messaging.Envelope, subjectType string) error {
	var payload submittedPayload
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return errors.New("submission event payload is malformed")
	}
	if payload.SubjectType != "" {
		subjectType = payload.SubjectType
	}
	subjectID, err := ids.Decode(ids.Reference, payload.SubjectID)
	if err != nil {
		return errors.New("submission event subject is malformed")
	}
	requesterID := uint64(0)
	if payload.RequesterMembershipID != "" {
		decoded, decodeErr := ids.Decode(ids.Membership, payload.RequesterMembershipID)
		if decodeErr != nil {
			return errors.New("submission event requester is malformed")
		}
		requesterID = decoded
	}
	_, _, err = s.Start(ctx, StartRequest{
		TenantID:              envelope.TenantID,
		SubjectType:           subjectType,
		SubjectID:             subjectID,
		RequesterMembershipID: requesterID,
		Variables:             payload.Variables,
		CorrelationID:         envelope.CorrelationID,
	})
	return err
}

// Subscribe registers the workflow submission consumer on the broker.
func (s *Service) Subscribe(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	if broker == nil || boxes == nil {
		return errors.New("workflow subscription requires a broker and inbox store")
	}
	return broker.Subscribe(ctx, "hr.v1.>", ConsumerCode, ConsumerCode, func(ctx context.Context, message messaging.Message) error {
		return s.HandleEvent(ctx, boxes, message)
	})
}
