package ai

import (
	"context"
	"errors"

	"example.com/aihr/hrms/internal/hr/attendance"
)

// Production injects *attendance.Service as the existing AttendanceGateway.
// Recovery only requires its read-only receipt capability, never its write API.
type attendanceSubmissionReader interface {
	CommittedAISubmission(ctx context.Context, tenantID, membershipID uint64, subjectType, key string) (uint64, error)
}

var _ attendanceSubmissionReader = (*attendance.Service)(nil)

func workflowSubjectForTool(code string) string {
	switch code {
	case ToolLeaveSubmit:
		return attendance.SubjectLeaveApplication
	case ToolAdjustmentSubmit:
		return attendance.SubjectAttendanceAdjustment
	default:
		return ""
	}
}

func (s *Service) committedWorkflowSubmission(ctx context.Context, run Run, inv ToolInvocation, toolCode string) (*workflowSubmission, string, error) {
	reader, ok := s.attendance.(attendanceSubmissionReader)
	subject := workflowSubjectForTool(toolCode)
	if !ok || subject == "" {
		return nil, "", nil
	}
	id, err := reader.CommittedAISubmission(ctx, run.TenantID, run.InitiatingMembershipID, subject, inv.IdempotencyKey)
	if err != nil || id == 0 {
		return nil, "", err
	}
	text := "已提交请假申请，等待审批结果。"
	if subject == attendance.SubjectAttendanceAdjustment {
		text = "已提交补卡申请，等待审批结果。"
	}
	return &workflowSubmission{subjectType: subject, subjectID: id}, text, nil
}

// recoverWorkflowSubmissions projects committed receipts even if the API
// process died before persisting the reference. Missing receipts are left alone:
// a submission may still be in flight, and reconciliation never resubmits it.
func (s *Service) recoverWorkflowSubmissions(ctx context.Context) error {
	if _, ok := s.attendance.(attendanceSubmissionReader); !ok {
		return nil
	}
	var cursor uint64
	var recoveryErr error
	for {
		var rows []struct {
			TenantID, RunID, MembershipID, InvocationID, ConfirmationID uint64
			IdempotencyKey, ToolCode                                    string
		}
		err := s.store.DB().WithContext(ctx).Table("ai_approval_requests AS confirmation").
			Select(`run.tenant_id, run.id AS run_id, run.initiating_membership_id AS membership_id,
				inv.id AS invocation_id, confirmation.id AS confirmation_id, inv.idempotency_key, tool.tool_code`).
			Joins("JOIN ai_tool_invocations AS inv ON inv.tenant_id = confirmation.tenant_id AND inv.id = confirmation.tool_invocation_id").
			Joins("JOIN ai_tools AS tool ON tool.tenant_id = inv.tenant_id AND tool.id = inv.tool_id").
			Joins("JOIN ai_agent_run_steps AS step ON step.tenant_id = inv.tenant_id AND step.id = inv.agent_run_step_id").
			Joins("JOIN ai_agent_runs AS run ON run.tenant_id = step.tenant_id AND run.id = step.agent_run_id").
			Where("confirmation.decision_type = ? AND confirmation.status = ? AND confirmation.id > ?", "user_confirmation", ConfirmationConfirmed, cursor).
			Where("confirmation.approved_by_membership_id = run.initiating_membership_id AND confirmation.requested_by_membership_id = run.initiating_membership_id").
			Where("run.status = ? AND inv.status = ? AND inv.business_ref_id IS NULL", RunAwaitingConfirmation, "awaiting_confirmation").
			Where("tool.tool_code IN ?", []string{ToolLeaveSubmit, ToolAdjustmentSubmit}).
			Order("confirmation.id ASC").Limit(100).Scan(&rows).Error
		if err != nil {
			return errors.Join(recoveryErr, err)
		}
		for _, row := range rows {
			cursor = row.ConfirmationID
			run := Run{TenantID: row.TenantID, ID: row.RunID, InitiatingMembershipID: row.MembershipID}
			storedRun, runErr := s.store.RunByID(ctx, row.TenantID, row.RunID)
			if runErr != nil {
				if recoveryErr == nil {
					recoveryErr = runErr
				}
				continue
			}
			run = storedRun
			runCtx, restoreErr := s.restoreContextManifest(ctx, run)
			if restoreErr != nil {
				if recoveryErr == nil {
					recoveryErr = restoreErr
				}
				continue
			}
			inv := ToolInvocation{ID: row.InvocationID, IdempotencyKey: row.IdempotencyKey}
			submission, text, err := s.committedWorkflowSubmission(runCtx, run, inv, row.ToolCode)
			if err == nil && submission != nil {
				recordWorkflowContextSource(runCtx, submission)
				err = s.persistContextManifest(runCtx, run.TenantID, run.ID)
				if err == nil {
					err = s.waitForWorkflow(runCtx, run, inv, text, submission, true)
				}
			}
			if err != nil && recoveryErr == nil {
				recoveryErr = err
			}
		}
		if len(rows) < 100 {
			return recoveryErr
		}
	}
}
