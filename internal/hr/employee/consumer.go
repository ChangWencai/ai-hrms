package employee

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"gorm.io/gorm"
)

// WorkflowConsumerCode identifies the employee lifecycle consumer in the inbox.
const WorkflowConsumerCode = "employee.lifecycle"

// workflowEventTypes are workflow events that change lifecycle case status.
var workflowEventTypes = map[string]string{
	"com.aihr.workflow.instance.started.v1":   "started",
	"com.aihr.workflow.instance.completed.v1": "completed",
	"com.aihr.workflow.instance.rejected.v1":  "rejected",
	"com.aihr.workflow.instance.cancelled.v1": "cancelled",
	"com.aihr.workflow.instance.blocked.v1":   "blocked",
}

// lifecycleSubjects maps workflow subject types to lifecycle case kinds.
var lifecycleSubjects = map[string]string{
	SubjectOnboarding:  "onboarding",
	SubjectProbation:   "probation",
	SubjectOffboarding: "offboarding",
}

type workflowEventPayload struct {
	SubjectType        string `json:"subjectType"`
	SubjectID          string `json:"subjectId"`
	WorkflowInstanceID string `json:"workflowInstanceId"`
	ReasonCode         string `json:"reasonCode"`
}

// HandleWorkflowEvent applies workflow outcomes to lifecycle cases.
func (s *Service) HandleWorkflowEvent(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	eventKind, ok := workflowEventTypes[message.Envelope.Type]
	if !ok {
		return nil
	}
	if boxes == nil {
		return errors.New("employee consumer requires an inbox store")
	}
	envelope := message.Envelope
	recordID, already, err := boxes.Begin(ctx, WorkflowConsumerCode, envelope)
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	applyErr := s.applyWorkflowEvent(ctx, envelope, eventKind)
	if applyErr != nil {
		_ = boxes.Discard(ctx, envelope.TenantID, recordID)
		return applyErr
	}
	return boxes.Complete(ctx, envelope.TenantID, recordID)
}

func (s *Service) applyWorkflowEvent(ctx context.Context, envelope messaging.Envelope, eventKind string) error {
	var payload workflowEventPayload
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return errors.New("workflow event payload is malformed")
	}
	caseKind, ok := lifecycleSubjects[payload.SubjectType]
	if !ok {
		return nil
	}
	subjectID, err := ids.Decode(ids.Reference, payload.SubjectID)
	if err != nil {
		return errors.New("workflow event subject is malformed")
	}
	instanceID := uint64(0)
	if payload.WorkflowInstanceID != "" {
		if decoded, decodeErr := ids.Decode(ids.WorkflowInst, payload.WorkflowInstanceID); decodeErr == nil {
			instanceID = decoded
		}
	}
	updates := map[string]any{}
	switch eventKind {
	case "started":
		updates["status"] = CasePendingApproval
		updates["workflow_instance_id"] = instanceID
		updates["workflow_start_error_code"] = nil
	case "completed":
		updates["status"] = CaseApproved
		if instanceID != 0 {
			updates["workflow_instance_id"] = instanceID
		}
	case "rejected":
		updates["status"] = CaseRejected
	case "cancelled":
		updates["status"] = CaseCancelled
	case "blocked":
		updates["status"] = CaseBlocked
		if payload.ReasonCode != "" {
			updates["workflow_start_error_code"] = payload.ReasonCode
		}
	}
	if len(updates) == 0 {
		return nil
	}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		switch caseKind {
		case "onboarding":
			return s.store.UpdateOnboardingCase(tx, envelope.TenantID, subjectID, updates)
		case "probation":
			return s.store.UpdateProbationReview(tx, envelope.TenantID, subjectID, updates)
		case "offboarding":
			return s.store.UpdateOffboardingCase(tx, envelope.TenantID, subjectID, updates)
		default:
			return nil
		}
	})
}

// SubscribeWorkflowEvents registers the lifecycle consumer on the broker.
func (s *Service) SubscribeWorkflowEvents(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	if broker == nil || boxes == nil {
		return errors.New("employee subscription requires a broker and inbox store")
	}
	return broker.Subscribe(ctx, "hr.v1.>", WorkflowConsumerCode, WorkflowConsumerCode, func(ctx context.Context, message messaging.Message) error {
		return s.HandleWorkflowEvent(ctx, boxes, message)
	})
}
