package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const workflowGate = "workflow_gate"
const workflowRef = "workflow_instance"
const workflowConsumerCode = "ai.workflow_approval"

// WorkflowApprovalReader resolves submissions whose events may have arrived
// before the AI runtime persisted their business references.
type WorkflowApprovalReader interface {
	StatusForSubject(context.Context, uint64, string, uint64) (workflow.Instance, bool)
}

// SetWorkflowApprovalReader wires Workflow's read-only status interface at startup.
func (s *Service) SetWorkflowApprovalReader(reader WorkflowApprovalReader) {
	s.workflowApprovals = reader
}

type workflowSubmission struct {
	subjectType string
	subjectID   uint64
}

type workflowSubmissionKey struct{}

func withWorkflowSubmission(ctx context.Context, submission *workflowSubmission) context.Context {
	return context.WithValue(ctx, workflowSubmissionKey{}, submission)
}

func recordWorkflowSubmission(ctx context.Context, subjectType, prefix, publicID string) error {
	submission, ok := ctx.Value(workflowSubmissionKey{}).(*workflowSubmission)
	if !ok {
		return nil
	}
	id, err := ids.Decode(prefix, publicID)
	if err != nil || id == 0 {
		return errors.New("submitted tool returned an invalid workflow subject")
	}
	*submission = workflowSubmission{subjectType: subjectType, subjectID: id}
	return nil
}

func lockWorkflowRun(tx *gorm.DB, tenantID, runID uint64) (Run, error) {
	var run Run
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, runID).Take(&run).Error
	return run, err
}

type workflowRunSummary struct {
	Text        string `json:"text"`
	SubjectType string `json:"subjectType,omitempty"`
	SubjectID   uint64 `json:"subjectId,omitempty"`
}

func (s *Service) sealWorkflowSummary(summary workflowRunSummary) ([]byte, error) {
	body, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	return s.cipher.Encrypt(body)
}

func (s *Service) workflowSummary(ciphertext []byte) (workflowRunSummary, error) {
	var summary workflowRunSummary
	body, err := s.cipher.Decrypt(ciphertext)
	if err != nil {
		return summary, err
	}
	err = json.Unmarshal(body, &summary)
	return summary, err
}

func (s *Service) waitForWorkflow(ctx context.Context, run Run, invocation ToolInvocation, text string, subject *workflowSubmission, recovered bool) error {
	gateID, err := s.store.NewID()
	if err != nil {
		return err
	}
	sealed, err := s.sealWorkflowSummary(workflowRunSummary{Text: text, SubjectType: subject.subjectType, SubjectID: subject.subjectID})
	if err != nil {
		return err
	}
	toolSummary, err := s.cipher.EncryptString(text)
	if err != nil {
		return err
	}
	// The legacy column is required and unique even for gates without a user token.
	_, unusedTokenHash, err := newConfirmationToken()
	if err != nil {
		return err
	}
	now := s.now().UTC()
	actionHash := sha256.Sum256(fmt.Appendf(nil, "%d:%d:%s:%d", run.ID, invocation.ID, subject.subjectType, subject.subjectID))
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := lockWorkflowRun(tx, run.TenantID, run.ID)
		if err != nil {
			return err
		}
		if locked.Status != RunAwaitingConfirmation && locked.Status != RunCancelled {
			return nil
		}
		var current ToolInvocation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", run.TenantID, invocation.ID).Take(&current).Error; err != nil {
			return err
		}
		if current.Status != "awaiting_confirmation" || current.BusinessRefID != nil {
			return nil
		}
		// Cancellation of the assistant must not undo an already submitted domain request.
		if err := s.store.UpdateToolInvocation(tx, run.TenantID, invocation.ID, map[string]any{
			"status": "completed", "completed_at": now, "result_summary_ciphertext": toolSummary,
			"business_ref_type": subject.subjectType, "business_ref_id": subject.subjectID,
		}); err != nil {
			return err
		}
		if locked.Status != RunAwaitingConfirmation {
			return nil
		}
		if err := s.store.CreateApprovalRequest(tx, ApprovalRequest{
			TenantID: run.TenantID, ID: gateID, ToolInvocationID: invocation.ID,
			RequestedByMembershipID: run.InitiatingMembershipID, DecisionType: workflowGate,
			ConfirmationTokenHash: unusedTokenHash, ActionHash: actionHash[:], Status: ConfirmationPending,
			// Workflow, rather than the user confirmation token, owns this gate's lifetime.
			ExpiresAt: time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			return err
		}
		if err := s.store.UpdateRun(tx, run.TenantID, run.ID, map[string]any{
			"status": RunAwaitingApproval, "result_summary_ciphertext": sealed,
		}); err != nil {
			return err
		}
		data := workflowRunData(locked, RunAwaitingApproval)
		data["subjectType"], data["subjectId"] = subject.subjectType, ids.Encode(ids.Reference, subject.subjectID)
		if err := s.appendEvents(ctx, tx, run.TenantID, run.ID, []eventSpec{{Type: "run.status", Data: data}}); err != nil {
			return err
		}
		if recovered && s.audit != nil {
			return s.audit.RecordService(ctx, tx, run.TenantID, locked.InitiatingMembershipID, audit.Event{
				ActionCode: "ai.run.awaiting_approval", ResourceType: "ai_run", ResourceID: run.ID,
			})
		}
		return s.recordAudit(ctx, tx, "ai.run.awaiting_approval", "ai_run", run.ID)
	})
}

func workflowRunData(run Run, status string) map[string]any {
	return map[string]any{"runId": ids.Encode(ids.Run, run.ID), "conversationId": ids.Encode(ids.Conversation, run.ConversationID), "status": status}
}

func workflowSubjectSupported(subjectType string) bool {
	return subjectType == attendance.SubjectLeaveApplication || subjectType == attendance.SubjectAttendanceAdjustment
}

// SubscribeWorkflowEvents registers the independent AI approval projection.
func (s *Service) SubscribeWorkflowEvents(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	if broker == nil || boxes == nil {
		return errors.New("AI Workflow subscription requires a broker and inbox store")
	}
	return broker.Subscribe(ctx, "hr.v1.workflow.instance.*", workflowConsumerCode, workflowConsumerCode, func(ctx context.Context, message messaging.Message) error {
		return s.HandleWorkflowEvent(ctx, boxes, message)
	})
}

// HandleWorkflowEvent commits the Inbox receipt and AI projection together.
func (s *Service) HandleWorkflowEvent(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	envelope := message.Envelope
	var status string
	switch envelope.Type {
	case workflow.EventInstanceStarted:
		status = workflow.InstanceRunning
	case workflow.EventInstanceBlocked:
		status = workflow.InstanceBlocked
	case workflow.EventInstanceCompleted:
		status = workflow.InstanceCompleted
	case workflow.EventInstanceRejected:
		status = workflow.InstanceRejected
	case workflow.EventInstanceCancelled:
		status = workflow.InstanceCancelled
	default:
		return nil
	}
	var data struct{ SubjectType, SubjectID, WorkflowInstanceID string }
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		return errors.New("invalid AI Workflow event payload")
	}
	if !workflowSubjectSupported(data.SubjectType) {
		return nil
	}
	subjectID, subjectErr := ids.Decode(ids.Reference, data.SubjectID)
	instanceID, instanceErr := ids.Decode(ids.WorkflowInst, data.WorkflowInstanceID)
	if subjectErr != nil || instanceErr != nil || subjectID == 0 || instanceID == 0 {
		return errors.New("invalid AI Workflow event references")
	}
	if boxes == nil {
		return errors.New("AI Workflow consumer requires an inbox store")
	}
	instance := workflow.Instance{TenantID: envelope.TenantID, ID: instanceID, SubjectType: data.SubjectType, SubjectID: subjectID, Status: status}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, err := boxes.Process(ctx, tx, workflowConsumerCode, envelope, func(tx *gorm.DB) error {
			return s.applyWorkflowApproval(ctx, tx, instance, true)
		})
		return err
	})
}

type workflowGateRow struct {
	TenantID, RunID, InvocationID, GateID uint64
	RunSummary                            []byte
	BusinessRefType                       string
}

func pendingWorkflowGates(db *gorm.DB) *gorm.DB {
	return db.Table("ai_approval_requests AS gate").
		Select("gate.tenant_id, step.agent_run_id AS run_id, inv.id AS invocation_id, gate.id AS gate_id, run.result_summary_ciphertext AS run_summary, inv.business_ref_type").
		Joins("JOIN ai_tool_invocations AS inv ON inv.tenant_id = gate.tenant_id AND inv.id = gate.tool_invocation_id").
		Joins("JOIN ai_agent_run_steps AS step ON step.tenant_id = inv.tenant_id AND step.id = inv.agent_run_step_id").
		Joins("JOIN ai_agent_runs AS run ON run.tenant_id = step.tenant_id AND run.id = step.agent_run_id").
		Where("gate.decision_type = ? AND gate.status = ? AND run.status = ?", workflowGate, ConfirmationPending, RunAwaitingApproval)
}

func (s *Service) applyWorkflowApproval(ctx context.Context, tx *gorm.DB, instance workflow.Instance, showBlocked bool) error {
	var gates []workflowGateRow
	if err := pendingWorkflowGates(tx).Where(`gate.tenant_id = ? AND ((inv.business_ref_type = ? AND inv.business_ref_id = ?)
		OR (inv.business_ref_type = ? AND inv.business_ref_id = ?))`, instance.TenantID, instance.SubjectType, instance.SubjectID, workflowRef, instance.ID).
		Order("step.agent_run_id ASC").Scan(&gates).Error; err != nil {
		return err
	}
	for _, gate := range gates {
		run, err := lockWorkflowRun(tx, gate.TenantID, gate.RunID)
		if err != nil {
			return err
		}
		if run.Status != RunAwaitingApproval {
			continue
		}
		summary, err := s.workflowSummary(run.ResultSummaryCiphertext)
		if err != nil {
			return err
		}
		if summary.SubjectType != instance.SubjectType || summary.SubjectID != instance.SubjectID {
			continue
		}
		var invocation ToolInvocation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", gate.TenantID, gate.InvocationID).Take(&invocation).Error; err != nil {
			return err
		}
		if invocation.BusinessRefType == nil || invocation.BusinessRefID == nil {
			continue
		}
		alreadyLinked := *invocation.BusinessRefType == workflowRef
		if (alreadyLinked && *invocation.BusinessRefID != instance.ID) || (!alreadyLinked && (*invocation.BusinessRefType != instance.SubjectType || *invocation.BusinessRefID != instance.SubjectID)) {
			continue
		}
		if instance.Status == workflow.InstanceBlocked {
			if showBlocked && !alreadyLinked {
				data := workflowRunData(run, RunAwaitingApproval)
				data["workflowStatus"], data["reasonCode"] = workflow.InstanceBlocked, "WORKFLOW_BLOCKED"
				if err := s.appendEvents(ctx, tx, gate.TenantID, run.ID, []eventSpec{{Type: "run.status", Data: data}}); err != nil {
					return err
				}
			}
			continue
		}
		if !alreadyLinked {
			if err := s.store.UpdateToolInvocation(tx, gate.TenantID, invocation.ID, map[string]any{"business_ref_type": workflowRef, "business_ref_id": instance.ID}); err != nil {
				return err
			}
		}
		if instance.Status == workflow.InstanceRunning {
			if !alreadyLinked {
				data := workflowRunData(run, RunAwaitingApproval)
				data["workflowInstanceId"], data["workflowStatus"] = ids.Encode(ids.WorkflowInst, instance.ID), instance.Status
				if err := s.appendEvents(ctx, tx, gate.TenantID, run.ID, []eventSpec{{Type: "run.status", Data: data}}); err != nil {
					return err
				}
			}
			continue
		}
		if err := s.finishWorkflowApproval(ctx, tx, run, gate.GateID, instance); err != nil {
			return err
		}
	}
	return nil
}

// Cancelling the assistant is local; the already-submitted Workflow is unchanged.
func cancelWorkflowGate(tx *gorm.DB, tenantID, runID uint64, at time.Time) error {
	invocations := tx.Table("ai_tool_invocations AS inv").Select("inv.id").
		Joins("JOIN ai_agent_run_steps AS step ON step.tenant_id = inv.tenant_id AND step.id = inv.agent_run_step_id").
		Where("inv.tenant_id = ? AND step.agent_run_id = ?", tenantID, runID)
	return tx.Model(&ApprovalRequest{}).
		Where("tenant_id = ? AND tool_invocation_id IN (?) AND decision_type = ? AND status = ?", tenantID, invocations, workflowGate, ConfirmationPending).
		Updates(map[string]any{"status": "cancelled", "decided_at": at}).Error
}

func (s *Service) finishWorkflowApproval(ctx context.Context, tx *gorm.DB, run Run, gateID uint64, instance workflow.Instance) error {
	status, decision, event := RunRejected, ConfirmationRejected, "run.rejected"
	text, reason := "审批未通过。", "WORKFLOW_REJECTED"
	switch instance.Status {
	case workflow.InstanceCompleted:
		status, decision, event = RunSucceeded, "approved", "run.completed"
		text, reason = "审批已通过，申请的生效状态以业务记录为准。", ""
	case workflow.InstanceCancelled:
		text, reason = "审批流程已取消，申请未获批准。", "WORKFLOW_CANCELLED"
	case workflow.InstanceRejected:
	default:
		return nil
	}
	now := s.now().UTC()
	decisionResult := tx.Model(&ApprovalRequest{}).
		Where("tenant_id = ? AND id = ? AND decision_type = ? AND status = ?", run.TenantID, gateID, workflowGate, ConfirmationPending).
		Updates(map[string]any{"status": decision, "decided_at": now})
	if decisionResult.Error != nil {
		return decisionResult.Error
	}
	if decisionResult.RowsAffected == 0 {
		return nil
	}
	sealed, err := s.sealWorkflowSummary(workflowRunSummary{Text: text})
	if err != nil {
		return err
	}
	content, err := s.cipher.EncryptString(text)
	if err != nil {
		return err
	}
	messageID, err := s.store.NewID()
	if err != nil {
		return err
	}
	seq, err := s.store.NextMessageSequence(ctx, tx, run.TenantID, run.ConversationID)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(text))
	metadata, _ := json.Marshal(map[string]any{"runId": ids.Encode(ids.Run, run.ID)})
	if err := s.store.CreateMessage(tx, Message{TenantID: run.TenantID, ID: messageID, ConversationID: run.ConversationID,
		SequenceNo: seq, MessageRole: RoleAssistant, ContentType: "text", ContentCiphertext: content, ContentHash: hash[:], MetadataJSON: metadata}); err != nil {
		return err
	}
	if err := s.store.UpdateConversation(tx, run.TenantID, run.ConversationID, map[string]any{"last_message_at": now}); err != nil {
		return err
	}
	if err := s.store.UpdateRun(tx, run.TenantID, run.ID, map[string]any{"status": status, "completed_at": now, "result_summary_ciphertext": sealed}); err != nil {
		return err
	}
	data := workflowRunData(run, status)
	data["workflowInstanceId"], data["workflowStatus"], data["messageId"] = ids.Encode(ids.WorkflowInst, instance.ID), instance.Status, ids.Encode(ids.Message, messageID)
	if reason != "" {
		data["reasonCode"] = reason
	}
	if err := s.appendEvents(ctx, tx, run.TenantID, run.ID, []eventSpec{
		{Type: "message.delta", Data: map[string]any{"messageId": data["messageId"], "delta": text}},
		{Type: "run.status", Data: data}, {Type: event, Data: data},
	}); err != nil {
		return err
	}
	if s.outbox == nil {
		return nil
	}
	data["resultMessageId"] = data["messageId"]
	if status == RunSucceeded {
		data["completedAt"] = now.Format(time.RFC3339Nano)
	} else {
		data["decisionType"], data["rejectedAt"] = "workflow_approval", now.Format(time.RFC3339Nano)
	}
	_, err = s.outbox.Append(tx, run.TenantID, outboxEvent("ai_run", run.ID, "com.aihr.ai."+event+".v1", data))
	return err
}

// Reconcile waiting gates because Workflow can publish before the domain's
// submission response is recorded by AI. Late events and polling use the same
// idempotent state transition; only Workflow supplies the authoritative result.
func (s *Service) reconcileWorkflowApprovals(ctx context.Context) error {
	if _, canReadReceipts := s.attendance.(attendanceSubmissionReader); !canReadReceipts && s.workflowApprovals == nil {
		return nil
	}
	// The runner ticks every second. Outcome events are the primary path;
	// reconciliation only needs to cover missed deliveries periodically.
	now := s.now().UTC()
	next := s.nextWorkflowReconcile.Load()
	if now.UnixNano() < next || !s.nextWorkflowReconcile.CompareAndSwap(next, now.Add(30*time.Second).UnixNano()) {
		return nil
	}
	recoveryErr := s.recoverWorkflowSubmissions(ctx)
	if s.workflowApprovals == nil {
		return recoveryErr
	}
	return errors.Join(recoveryErr, s.reconcileWorkflowGates(ctx))
}

func (s *Service) reconcileWorkflowGates(ctx context.Context) error {
	var cursor uint64
	for {
		var gates []workflowGateRow
		if err := pendingWorkflowGates(s.store.DB().WithContext(ctx)).
			Where("gate.id > ?", cursor).
			Order("gate.id ASC").Limit(100).Scan(&gates).Error; err != nil {
			return err
		}
		for _, gate := range gates {
			cursor = gate.GateID
			summary, err := s.workflowSummary(gate.RunSummary)
			if err != nil {
				return err
			}
			if !workflowSubjectSupported(summary.SubjectType) || summary.SubjectID == 0 {
				continue
			}
			instance, found := s.workflowApprovals.StatusForSubject(ctx, gate.TenantID, summary.SubjectType, summary.SubjectID)
			if !found || instance.TenantID != gate.TenantID || instance.SubjectType != summary.SubjectType || instance.SubjectID != summary.SubjectID || instance.ID == 0 {
				continue
			}
			switch instance.Status {
			case workflow.InstanceRunning:
				if gate.BusinessRefType == workflowRef {
					continue
				}
			case workflow.InstanceCompleted, workflow.InstanceRejected, workflow.InstanceCancelled:
			default:
				continue
			}
			if err := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error { return s.applyWorkflowApproval(ctx, tx, instance, false) }); err != nil {
				return err
			}
		}
		if len(gates) < 100 {
			return nil
		}
	}
}
