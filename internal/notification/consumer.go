package notification

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"gorm.io/gorm"
)

// WorkflowConsumerCode identifies the workflow notification consumer.
const WorkflowConsumerCode = "notification.workflow"

type workflowEventPayload struct {
	TaskID               string `json:"taskId"`
	WorkflowInstanceID   string `json:"workflowInstanceId"`
	SubjectType          string `json:"subjectType"`
	SubjectID            string `json:"subjectId"`
	AssigneeMembershipID string `json:"assigneeMembershipId"`
	ActionCode           string `json:"actionCode"`
	InstanceStatus       string `json:"instanceStatus"`
	Status               string `json:"status"`
}

// HandleWorkflowEvent turns workflow events into inbox notifications. Inbox
// de-duplication keeps redelivery idempotent.
func (s *Service) HandleWorkflowEvent(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	if boxes == nil {
		return errors.New("notification consumer requires an inbox store")
	}
	envelope := message.Envelope
	switch envelope.Type {
	case "com.aihr.workflow.task.assigned.v1", "com.aihr.workflow.task.completed.v1",
		"com.aihr.workflow.instance.started.v1", "com.aihr.workflow.instance.completed.v1",
		"com.aihr.workflow.instance.rejected.v1", "com.aihr.workflow.instance.cancelled.v1":
	default:
		return nil
	}
	recordID, already, err := boxes.Begin(ctx, WorkflowConsumerCode, envelope)
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	applyErr := s.applyWorkflowEvent(ctx, envelope)
	if applyErr != nil {
		_ = boxes.Discard(ctx, envelope.TenantID, recordID)
		return applyErr
	}
	return boxes.Complete(ctx, envelope.TenantID, recordID)
}

func (s *Service) applyWorkflowEvent(ctx context.Context, envelope messaging.Envelope) error {
	var payload workflowEventPayload
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return errors.New("workflow event payload is malformed")
	}
	subjectLabel := subjectTypeLabel(payload.SubjectType)
	switch envelope.Type {
	case "com.aihr.workflow.task.assigned.v1":
		assignee, err := ids.Decode(ids.Membership, payload.AssigneeMembershipID)
		if err != nil || assignee == 0 {
			return nil
		}
		var refID *uint64
		if taskID, decodeErr := ids.Decode(ids.WorkflowTask, payload.TaskID); decodeErr == nil {
			refID = &taskID
		}
		return s.Notify(ctx, nil, envelope.TenantID, NotifyInput{
			RecipientMembershipID: assignee,
			TemplateCode:          TemplateTaskAssigned,
			Title:                 "你有新的审批待办",
			Body:                  "有一笔" + subjectLabel + "等待你审批，请及时处理。",
			BusinessRefType:       "workflow_task",
			BusinessRefID:         refID,
		})
	case "com.aihr.workflow.task.completed.v1":
		// A completed task is not a user-facing outcome; the instance event
		// carries the requester-facing result.
		return nil
	}
	instanceID, err := ids.Decode(ids.WorkflowInst, payload.WorkflowInstanceID)
	if err != nil || instanceID == 0 {
		return nil
	}
	if s.workflow == nil {
		return nil
	}
	initiator, ok := s.workflow.InstanceInitiator(ctx, envelope.TenantID, instanceID)
	if !ok || initiator == 0 {
		return nil
	}
	var template, title, body string
	switch envelope.Type {
	case "com.aihr.workflow.instance.started.v1":
		template, title = TemplateTaskAssigned, "你的申请已进入审批"
		body = "你的" + subjectLabel + "已提交审批，审批结果会在这里通知你。"
	case "com.aihr.workflow.instance.completed.v1":
		template, title = TemplateInstanceApproved, "你的申请已通过"
		body = "你的" + subjectLabel + "已审批完成。"
	case "com.aihr.workflow.instance.rejected.v1":
		template, title = TemplateInstanceRejected, "你的申请被拒绝"
		body = "你的" + subjectLabel + "未通过审批，请查看详情。"
	case "com.aihr.workflow.instance.cancelled.v1":
		template, title = TemplateInstanceCancelled, "审批流程已取消"
		body = "你的" + subjectLabel + "对应的审批流程已取消。"
	default:
		return nil
	}
	return s.Notify(ctx, nil, envelope.TenantID, NotifyInput{
		RecipientMembershipID: initiator,
		TemplateCode:          template,
		Title:                 title,
		Body:                  body,
		BusinessRefType:       "workflow_instance",
		BusinessRefID:         &instanceID,
	})
}

func subjectTypeLabel(subjectType string) string {
	switch subjectType {
	case "leave_application":
		return "请假申请"
	case "lifecycle_case":
		return "员工异动"
	case "employee_profile_change":
		return "员工信息变更"
	default:
		return "业务单据"
	}
}

// SubscribeWorkflowEvents registers the workflow notification consumer.
func (s *Service) SubscribeWorkflowEvents(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	if broker == nil || boxes == nil {
		return errors.New("notification subscription requires a broker and inbox store")
	}
	return broker.Subscribe(ctx, "hr.v1.>", WorkflowConsumerCode, WorkflowConsumerCode, func(ctx context.Context, message messaging.Message) error {
		return s.HandleWorkflowEvent(ctx, boxes, message)
	})
}

var _ = gorm.ErrRecordNotFound
