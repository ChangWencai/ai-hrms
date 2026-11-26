package workflow

import (
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// Event types emitted by the workflow engine.
const (
	EventInstanceStarted   = "com.aihr.workflow.instance.started.v1"
	EventInstanceCompleted = "com.aihr.workflow.instance.completed.v1"
	EventInstanceRejected  = "com.aihr.workflow.instance.rejected.v1"
	EventInstanceCancelled = "com.aihr.workflow.instance.cancelled.v1"
	EventInstanceBlocked   = "com.aihr.workflow.instance.blocked.v1"
	EventTaskAssigned      = "com.aihr.workflow.task.assigned.v1"
	EventTaskCompleted     = "com.aihr.workflow.task.completed.v1"
)

func (s *Service) emitInstanceStarted(tx *gorm.DB, instance Instance, versionID uint64) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventInstanceStarted, map[string]any{
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":        instance.SubjectType,
		"subjectId":          ids.Encode(ids.Reference, instance.SubjectID),
		"workflowVersionId":  ids.Encode(ids.WorkflowVer, versionID),
		"status":             InstanceRunning,
		"startedAt":          instance.StartedAt,
	}))
	return err
}

func (s *Service) emitInstanceCompleted(tx *gorm.DB, instance Instance, at time.Time) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventInstanceCompleted, map[string]any{
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":        instance.SubjectType,
		"subjectId":          ids.Encode(ids.Reference, instance.SubjectID),
		"status":             InstanceCompleted,
		"completedAt":        at,
	}))
	return err
}

func (s *Service) emitInstanceRejected(tx *gorm.DB, instance Instance, at time.Time) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventInstanceRejected, map[string]any{
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":        instance.SubjectType,
		"subjectId":          ids.Encode(ids.Reference, instance.SubjectID),
		"status":             InstanceRejected,
		"rejectedAt":         at,
	}))
	return err
}

func (s *Service) emitInstanceCancelled(tx *gorm.DB, instance Instance, at time.Time) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventInstanceCancelled, map[string]any{
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":        instance.SubjectType,
		"subjectId":          ids.Encode(ids.Reference, instance.SubjectID),
		"status":             InstanceCancelled,
		"cancelledAt":        at,
	}))
	return err
}

func (s *Service) emitInstanceBlocked(tx *gorm.DB, instance Instance, reasonCode string) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventInstanceBlocked, map[string]any{
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":        instance.SubjectType,
		"subjectId":          ids.Encode(ids.Reference, instance.SubjectID),
		"status":             InstanceBlocked,
		"reasonCode":         reasonCode,
	}))
	return err
}

func (s *Service) emitTaskAssigned(tx *gorm.DB, instance Instance, task Task, at time.Time) error {
	if s.outbox == nil {
		return nil
	}
	assignee := uint64(0)
	if task.AssigneeMembershipID != nil {
		assignee = *task.AssigneeMembershipID
	}
	payload := map[string]any{
		"taskId":               ids.Encode(ids.WorkflowTask, task.ID),
		"workflowInstanceId":   ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":          instance.SubjectType,
		"subjectId":            ids.Encode(ids.Reference, instance.SubjectID),
		"assigneeMembershipId": ids.Encode(ids.Membership, assignee),
		"assignedAt":           at,
	}
	if task.DueAt != nil {
		payload["dueAt"] = *task.DueAt
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventTaskAssigned, payload))
	return err
}

func (s *Service) emitTaskCompleted(tx *gorm.DB, instance Instance, task Task, actionCode, instanceStatus string, at time.Time) error {
	if s.outbox == nil {
		return nil
	}
	_, err := s.outbox.Append(tx, instance.TenantID, outboxEvent(instance, instance.ID, EventTaskCompleted, map[string]any{
		"taskId":             ids.Encode(ids.WorkflowTask, task.ID),
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"subjectType":        instance.SubjectType,
		"subjectId":          ids.Encode(ids.Reference, instance.SubjectID),
		"actionCode":         actionCode,
		"taskStatus":         task.Status,
		"instanceStatus":     instanceStatus,
		"completedAt":        at,
	}))
	return err
}

func outboxEvent(instance Instance, instanceID uint64, eventType string, payload map[string]any) outbox.NewEvent {
	return outbox.NewEvent{
		AggregateType:    "workflow_instance",
		AggregateID:      instanceID,
		AggregateVersion: instance.Version,
		Type:             eventType,
		Data:             payload,
	}
}

var _ = types.UUID{}
