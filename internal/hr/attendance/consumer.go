package attendance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"gorm.io/gorm"
)

// WorkflowConsumerCode identifies the leave lifecycle consumer in the inbox.
const WorkflowConsumerCode = "attendance.leave_workflow"

// workflowEventTypes are the workflow events that change leave applications.
var workflowEventTypes = map[string]string{
	"com.aihr.workflow.instance.started.v1":   "started",
	"com.aihr.workflow.instance.completed.v1": "completed",
	"com.aihr.workflow.instance.rejected.v1":  "rejected",
	"com.aihr.workflow.instance.cancelled.v1": "cancelled",
	"com.aihr.workflow.instance.blocked.v1":   "blocked",
}

type workflowEventPayload struct {
	SubjectType        string `json:"subjectType"`
	SubjectID          string `json:"subjectId"`
	WorkflowInstanceID string `json:"workflowInstanceId"`
	ReasonCode         string `json:"reasonCode"`
}

// HandleWorkflowEvent applies one workflow outcome to a leave application. The
// business status and the balance ledger are updated in the same transaction;
// replay safety comes from the inbox and the ledger idempotency keys.
func (s *Service) HandleWorkflowEvent(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	eventKind, ok := workflowEventTypes[message.Envelope.Type]
	if !ok {
		return nil
	}
	if boxes == nil {
		return errors.New("attendance consumer requires an inbox store")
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
	if payload.SubjectType == SubjectOvertimeApplication {
		return s.handleOvertimeWorkflowEvent(ctx, envelope, payload, eventKind)
	}
	if payload.SubjectType == SubjectAttendanceAdjustment {
		adjustmentID, decodeErr := ids.Decode(ids.Reference, payload.SubjectID)
		if decodeErr != nil {
			return errors.New("workflow event subject is malformed")
		}
		return s.handleAdjustmentWorkflowEvent(ctx, envelope.TenantID, adjustmentID, eventKind)
	}
	if payload.SubjectType == SubjectBusinessTripApplication {
		applicationID, decodeErr := ids.Decode(ids.Reference, payload.SubjectID)
		if decodeErr != nil {
			return errors.New("workflow event subject is malformed")
		}
		return s.handleBusinessTripWorkflowEvent(ctx, envelope.TenantID, applicationID, eventKind)
	}
	if payload.SubjectType != SubjectLeaveApplication {
		return nil
	}
	applicationID, err := ids.Decode(ids.Reference, payload.SubjectID)
	if err != nil {
		return errors.New("workflow event subject is malformed")
	}
	instanceID := uint64(0)
	if payload.WorkflowInstanceID != "" {
		if decoded, decodeErr := ids.Decode(ids.WorkflowInst, payload.WorkflowInstanceID); decodeErr == nil {
			instanceID = decoded
		}
	}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		application, loadErr := s.store.LeaveApplicationByIDTx(tx, envelope.TenantID, applicationID)
		if loadErr != nil {
			if apperr.Is(loadErr, "RESOURCE_NOT_FOUND") {
				return nil
			}
			return loadErr
		}
		switch eventKind {
		case "started":
			if application.Status != LeaveSubmitted && application.Status != LeaveBlocked {
				return nil
			}
			return s.store.UpdateLeaveApplication(tx, envelope.TenantID, applicationID, map[string]any{
				"status":                    LeavePendingApproval,
				"workflow_instance_id":      instanceID,
				"workflow_start_error_code": nil,
			})
		case "completed":
			if application.Status != LeavePendingApproval {
				return nil
			}
			if ledgerErr := s.applyLedger(ctx, tx, application, "consume"); ledgerErr != nil {
				return ledgerErr
			}
			return s.store.UpdateLeaveApplication(tx, envelope.TenantID, applicationID, map[string]any{
				"status":     LeaveApproved,
				"decided_at": s.now().UTC(),
			})
		case "rejected":
			if application.Status != LeavePendingApproval && application.Status != LeaveSubmitted && application.Status != LeaveBlocked {
				return nil
			}
			if ledgerErr := s.applyLedger(ctx, tx, application, "release"); ledgerErr != nil {
				return ledgerErr
			}
			return s.store.UpdateLeaveApplication(tx, envelope.TenantID, applicationID, map[string]any{
				"status":     LeaveRejected,
				"decided_at": s.now().UTC(),
			})
		case "cancelled":
			if application.Status != LeaveSubmitted && application.Status != LeavePendingApproval && application.Status != LeaveBlocked {
				return nil
			}
			if ledgerErr := s.applyLedger(ctx, tx, application, "release"); ledgerErr != nil {
				return ledgerErr
			}
			return s.store.UpdateLeaveApplication(tx, envelope.TenantID, applicationID, map[string]any{
				"status":                    LeaveCancelled,
				"decided_at":                s.now().UTC(),
				"workflow_start_error_code": nil,
			})
		case "blocked":
			if application.Status == LeaveApproved || application.Status == LeaveRejected || application.Status == LeaveWithdrawn || application.Status == LeaveCancelled {
				return nil
			}
			reason := payload.ReasonCode
			if reason == "" {
				reason = "WORKFLOW_BLOCKED"
			}
			updates := map[string]any{
				"status":                    LeaveBlocked,
				"workflow_start_error_code": reason,
			}
			if instanceID != 0 {
				updates["workflow_instance_id"] = instanceID
			}
			return s.store.UpdateLeaveApplication(tx, envelope.TenantID, applicationID, updates)
		}
		return nil
	})
}

// SubscribeWorkflowEvents registers the leave lifecycle consumer on the broker.
func (s *Service) SubscribeWorkflowEvents(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	if broker == nil || boxes == nil {
		return errors.New("attendance subscription requires a broker and inbox store")
	}
	return broker.Subscribe(ctx, "hr.v1.>", WorkflowConsumerCode, WorkflowConsumerCode, func(ctx context.Context, message messaging.Message) error {
		return s.HandleWorkflowEvent(ctx, boxes, message)
	})
}

// handleOvertimeWorkflowEvent applies approval outcomes to overtime requests.
func (s *Service) handleOvertimeWorkflowEvent(ctx context.Context, envelope messaging.Envelope, payload workflowEventPayload, eventKind string) error {
	applicationID, err := ids.Decode(ids.Reference, payload.SubjectID)
	if err != nil {
		return errors.New("workflow event subject is malformed")
	}
	instanceID := uint64(0)
	if payload.WorkflowInstanceID != "" {
		if decoded, decodeErr := ids.Decode(ids.WorkflowInst, payload.WorkflowInstanceID); decodeErr == nil {
			instanceID = decoded
		}
	}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		application, loadErr := s.store.OvertimeByIDTx(tx, envelope.TenantID, applicationID)
		if loadErr != nil {
			return loadErr
		}
		switch eventKind {
		case "started":
			if application.Status != OvertimeSubmitted {
				return nil
			}
			updates := map[string]any{"status": OvertimeSubmitted}
			if instanceID != 0 {
				updates["workflow_instance_id"] = instanceID
			}
			return s.store.UpdateOvertime(tx, envelope.TenantID, applicationID, updates)
		case "completed":
			if application.Status == OvertimeApproved {
				return nil
			}
			approved := application.RequestedMinutes
			if updateErr := s.store.UpdateOvertime(tx, envelope.TenantID, applicationID, map[string]any{
				"status": OvertimeApproved, "approved_minutes": approved,
			}); updateErr != nil {
				return updateErr
			}
			// 选择「调休」的加班在审批通过后必须真的产出可用余额,
			// 否则员工选了调休却拿不到任何假期,调休配置形同虚设。
			if application.CompensationType == OvertimeTimeOff {
				return s.creditCompTime(tx, envelope.TenantID, application.EmploymentID, applicationID, int64(approved))
			}
			return nil
		case "rejected":
			if application.Status == OvertimeRejected {
				return nil
			}
			return s.store.UpdateOvertime(tx, envelope.TenantID, applicationID, map[string]any{"status": OvertimeRejected})
		case "cancelled":
			return s.store.UpdateOvertime(tx, envelope.TenantID, applicationID, map[string]any{"status": OvertimeWithdrawn})
		}
		return nil
	})
}

// creditCompTime 把调休型加班的分钟数记入调休假期账户。
//
// 幂等由账本条目的 idempotency_key(leave:overtime:<申请ID>)保证:
// 工作流事件可能重复投递,重复入账会与唯一键冲突而被拒绝。
func (s *Service) creditCompTime(tx *gorm.DB, tenantID, employmentID, applicationID uint64, minutes int64) error {
	if minutes == 0 {
		return nil
	}
	leaveType, err := s.store.LeaveTypeByCodeTx(tx, tenantID, "comp_time")
	if err != nil {
		// 该租户尚未预置「调休」假期类型时,只记录告警而不阻断审批:
		// 加班审批本身已成功,缺少假期类型应由运维补齐配置。
		if s.log != nil {
			s.log.Warn("comp time leave type missing", "tenantId", tenantID, "applicationId", applicationID)
		}
		return nil
	}
	now := s.now().UTC()
	periodStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	account, lockErr := s.store.LockLeaveAccountFor(tx, tenantID, employmentID, leaveType.ID, periodStart)
	if lockErr != nil {
		if !apperr.Is(lockErr, "RESOURCE_NOT_FOUND") {
			return lockErr
		}
		accountID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		account = LeaveAccount{
			TenantID:     tenantID,
			ID:           accountID,
			EmploymentID: employmentID,
			LeaveTypeID:  leaveType.ID,
			PeriodStart:  periodStart,
		}
		if createErr := s.store.CreateLeaveAccount(tx, account); createErr != nil {
			return createErr
		}
	}
	granted := account.GrantedMinutes + minutes
	if updateErr := s.store.UpdateLeaveAccount(tx, tenantID, account.ID, map[string]any{
		"granted_minutes": granted,
		"balance_version": account.BalanceVersion + 1,
	}); updateErr != nil {
		return updateErr
	}
	entryID, idErr := s.store.NewID()
	if idErr != nil {
		return idErr
	}
	available := granted - account.UsedMinutes - account.ReservedMinutes
	return s.store.CreateLedgerEntry(tx, LeaveLedgerEntry{
		TenantID:       tenantID,
		ID:             entryID,
		LeaveAccountID: account.ID,
		EntryType:      LedgerGrant,
		DeltaMinutes:   minutes,
		BalanceAfter:   available,
		SourceType:     LedgerSourceOvertime,
		SourceID:       applicationID,
		IdempotencyKey: fmt.Sprintf("leave:overtime:%d", applicationID),
		EffectiveAt:    now,
	})
}
