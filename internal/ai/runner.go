package ai

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/hr/recruitment"
	"example.com/aihr/hrms/internal/knowledge"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// CreateRunInput starts one asynchronous assistant run.
type CreateRunInput struct {
	ConversationID uint64
	Message        string
	Language       string
}

// CreateRunResult is the 202 response payload.
type CreateRunResult struct {
	RunID     string `json:"runId"`
	Status    string `json:"status"`
	StatusURL string `json:"statusUrl"`
	EventsURL string `json:"eventsUrl"`
}

// CreateRun persists the user message and queues a run. Execution happens in
// the background runtime loop; the HTTP request never waits for the model.
func (s *Service) CreateRun(ctx context.Context, input CreateRunInput, idempotencyKey string) (CreateRunResult, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CreateRunResult{}, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return CreateRunResult{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "创建 Run 必须携带 Idempotency-Key 请求头。"})
	}
	message := strings.TrimSpace(input.Message)
	if message == "" || len([]rune(message)) > 4000 {
		return CreateRunResult{}, apperr.Validation(apperr.FieldError{Field: "message", Code: "INVALID_MESSAGE", Message: "消息不能为空且不超过 4000 个字符。"})
	}
	conversation, err := s.store.ConversationByID(ctx, actor.TenantID, input.ConversationID)
	if err != nil {
		return CreateRunResult{}, apperr.From(err)
	}
	if conversation.OwnerMembershipID != actor.MembershipID {
		return CreateRunResult{}, apperr.NotFound
	}
	if existing, found, lookupErr := s.store.RunByIdempotencyKey(ctx, actor.TenantID, key); lookupErr != nil {
		return CreateRunResult{}, apperr.From(lookupErr)
	} else if found {
		return runCreated(existing, actor.TenantID), nil
	}
	// 套餐月度额度:幂等重放不重复计费,只有新建 Run 才检查。
	if err := s.checkRunQuota(ctx, actor.TenantID); err != nil {
		return CreateRunResult{}, err
	}
	version, err := s.store.ActiveAgentVersion(ctx, actor.TenantID)
	if err != nil {
		return CreateRunResult{}, apperr.DependencyUnavailable.WithDetail("AI 助手尚未就绪，请稍后重试。")
	}
	inputSnapshot := map[string]any{"message": message, "language": strings.TrimSpace(input.Language)}
	snapshotJSON, _ := json.Marshal(inputSnapshot)
	snapshotCiphertext, err := s.cipher.Encrypt(snapshotJSON)
	if err != nil {
		return CreateRunResult{}, apperr.Internal
	}
	runID, err := s.store.NewID()
	if err != nil {
		return CreateRunResult{}, apperr.Internal
	}
	now := s.now().UTC()
	run := Run{
		TenantID:                actor.TenantID,
		ID:                      runID,
		ConversationID:          conversation.ID,
		AgentVersionID:          version.ID,
		InitiatingMembershipID:  actor.MembershipID,
		TaskType:                TaskTypeGeneral,
		IdempotencyKey:          key,
		ConfigurationHash:       version.ConfigurationHash,
		Status:                  RunQueued,
		InputSnapshotCiphertext: snapshotCiphertext,
		MaxRetries:              3,
	}
	messageID, err := s.store.NewID()
	if err != nil {
		return CreateRunResult{}, apperr.Internal
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		sequence, seqErr := s.store.NextMessageSequence(ctx, tx, actor.TenantID, conversation.ID)
		if seqErr != nil {
			return seqErr
		}
		contentCiphertext, cipherErr := s.cipher.EncryptString(message)
		if cipherErr != nil {
			return cipherErr
		}
		contentHash := sha256.Sum256([]byte(message))
		userMessage := Message{
			TenantID:          actor.TenantID,
			ID:                messageID,
			ConversationID:    conversation.ID,
			SequenceNo:        sequence,
			MessageRole:       RoleUser,
			ContentType:       "text",
			ContentCiphertext: contentCiphertext,
			ContentHash:       contentHash[:],
		}
		if createErr := s.store.CreateMessage(tx, userMessage); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateConversation(tx, actor.TenantID, conversation.ID, map[string]any{"last_message_at": now}); updateErr != nil {
			return updateErr
		}
		if createErr := s.store.CreateRun(tx, run); createErr != nil {
			return createErr
		}
		if eventErr := s.appendEvents(ctx, tx, actor.TenantID, runID, []eventSpec{
			{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, runID), "status": RunQueued, "occurredAt": now.Format(time.RFC3339)}},
		}); eventErr != nil {
			return eventErr
		}
		return s.recordAudit(ctx, tx, "ai.run.create", "ai_run", runID)
	})
	if err != nil {
		return CreateRunResult{}, apperr.From(err)
	}
	return runCreated(run, actor.TenantID), nil
}

func runCreated(run Run, tenantID uint64) CreateRunResult {
	return CreateRunResult{
		RunID:     ids.Encode(ids.Run, run.ID),
		Status:    run.Status,
		StatusURL: fmt.Sprintf("/v1/tenants/%s/ai/runs/%s", ids.Encode(ids.Tenant, tenantID), ids.Encode(ids.Run, run.ID)),
		EventsURL: fmt.Sprintf("/v1/tenants/%s/ai/runs/%s/events", ids.Encode(ids.Tenant, tenantID), ids.Encode(ids.Run, run.ID)),
	}
}

// GetRun returns one run owned by the caller.
func (s *Service) GetRun(ctx context.Context, runID uint64) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	run, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if run.InitiatingMembershipID != actor.MembershipID {
		return RunView{}, apperr.NotFound
	}
	return s.runView(ctx, run)
}

// ListRuns lists the caller's recent runs.
func (s *Service) ListRuns(ctx context.Context, status string) ([]RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Runs(ctx, actor.TenantID, actor.MembershipID, status, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]RunView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.runView(ctx, record)
		if viewErr != nil {
			continue
		}
		result = append(result, view)
	}
	return result, nil
}

// CancelRun cancels a queued or running run; it is idempotent.
func (s *Service) CancelRun(ctx context.Context, runID uint64, reasonCode string) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	run, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if run.InitiatingMembershipID != actor.MembershipID {
		return RunView{}, apperr.NotFound
	}
	switch run.Status {
	case RunSucceeded, RunRejected, RunFailed, RunCancelled:
		return s.runView(ctx, run)
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, lockErr := lockWorkflowRun(tx, actor.TenantID, runID)
		if lockErr != nil {
			return lockErr
		}
		switch locked.Status {
		case RunSucceeded, RunRejected, RunFailed, RunCancelled:
			return nil
		}
		now := s.now().UTC()
		if locked.Status == RunAwaitingApproval {
			if err := cancelWorkflowGate(tx, actor.TenantID, runID, now); err != nil {
				return err
			}
		}
		if updateErr := s.store.UpdateRun(tx, actor.TenantID, runID, map[string]any{
			"status":       RunCancelled,
			"completed_at": now,
			"error_code":   nil,
		}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.appendEvents(ctx, tx, actor.TenantID, runID, []eventSpec{
			{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, runID), "status": RunCancelled, "reasonCode": reasonCode}},
		}); eventErr != nil {
			return eventErr
		}
		if s.outbox != nil {
			if _, outboxErr := s.outbox.Append(tx, actor.TenantID, outboxEvent("ai_run", runID, "com.aihr.ai.run.rejected.v1", map[string]any{
				"runId": ids.Encode(ids.Run, runID), "status": RunCancelled, "reasonCode": reasonCode,
			})); outboxErr != nil {
				return outboxErr
			}
		}
		return s.recordAudit(ctx, tx, "ai.run.cancel", "ai_run", runID)
	})
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	updated, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	return s.runView(ctx, updated)
}

// ---------------------------------------------------------------- execution

// eventSpec is one event to append.
type eventSpec struct {
	Type string
	Data map[string]any
}

// appendEvents encrypts and appends run events with dense sequence numbers.
func (s *Service) appendEvents(ctx context.Context, tx *gorm.DB, tenantID, runID uint64, specs []eventSpec) error {
	if len(specs) == 0 {
		return nil
	}
	sequence, err := s.store.NextEventSequence(ctx, tx, tenantID, runID)
	if err != nil {
		return err
	}
	rows := make([]RunEvent, 0, len(specs))
	for offset, spec := range specs {
		payload, marshalErr := json.Marshal(spec.Data)
		if marshalErr != nil {
			return apperr.Internal
		}
		sealed, cipherErr := s.cipher.Encrypt(payload)
		if cipherErr != nil {
			return apperr.Internal
		}
		hash := sha256.Sum256(payload)
		eventID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		rows = append(rows, RunEvent{
			TenantID:          tenantID,
			ID:                eventID,
			AgentRunID:        runID,
			SequenceNo:        sequence + uint64(offset),
			EventType:         spec.Type,
			PayloadCiphertext: sealed,
			PayloadHash:       hash[:],
		})
	}
	return s.store.CreateRunEvents(tx, rows)
}

// ProcessRunsOnce executes queued runs. The API background loop and the worker
// process call it; the inbox-style status guard makes double processing safe.
// staleRunAge is how long a running run may stay untouched before another process
// may take it over.
const staleRunAge = 2 * time.Minute

// errRunClaimLost means another process claimed the run first.
var errRunClaimLost = errors.New("ai run already claimed")

func (s *Service) ProcessRunsOnce(ctx context.Context) (int, error) {
	runs, err := s.store.QueuedRuns(ctx, 5)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, run := range runs {
		if run.Status == RunRunning {
			// Recover a stale running run: continue from the finalization step.
			if run.StartedAt != nil && s.now().UTC().Sub(*run.StartedAt) < 2*time.Minute {
				continue
			}
		}
		if execErr := s.executeRun(ctx, run); execErr != nil {
			if errors.Is(execErr, errRunClaimLost) {
				continue
			}
			errorCode := "RUNTIME_ERROR"
			var modelErr modelFailure
			if errors.As(execErr, &modelErr) {
				errorCode = string(modelErr)
			}
			s.log.Error("ai run failed", "runId", run.ID, "errorCode", errorCode)
			failedAt := s.now().UTC()
			if failErr := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if updateErr := s.store.UpdateRun(tx, run.TenantID, run.ID, map[string]any{
					"status":       RunFailed,
					"completed_at": failedAt,
					"error_code":   errorCode,
				}); updateErr != nil {
					return updateErr
				}
				if eventErr := s.appendEvents(ctx, tx, run.TenantID, run.ID, []eventSpec{
					{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, run.ID), "status": RunFailed, "occurredAt": failedAt.Format(time.RFC3339)}},
					{Type: "run.failed", Data: map[string]any{"runId": ids.Encode(ids.Run, run.ID), "status": RunFailed, "errorCode": errorCode}},
				}); eventErr != nil {
					return eventErr
				}
				// Subscribers (notifications, analytics) need a terminal failure
				// signal; without it a failed run is invisible outside the API.
				if s.outbox != nil {
					if _, outboxErr := s.outbox.Append(tx, run.TenantID, outboxEvent("ai_run", run.ID, "com.aihr.ai.run.failed.v1", map[string]any{
						"runId":          ids.Encode(ids.Run, run.ID),
						"conversationId": ids.Encode(ids.Conversation, run.ConversationID),
						"status":         RunFailed,
						"errorCode":      errorCode,
					})); outboxErr != nil {
						return outboxErr
					}
				}
				return nil
			}); failErr != nil {
				s.log.Warn("could not record ai run failure", "runId", run.ID, "error", failErr.Error())
			}
			processed++
			continue
		}
		processed++
	}
	if err := s.reconcileWorkflowApprovals(ctx); err != nil {
		return processed, err
	}
	return processed, nil
}

// runContext rebuilds the verified tenant context for a run's initiator.
func (s *Service) runContext(ctx context.Context, run Run) context.Context {
	conversation, err := s.store.ConversationByID(ctx, run.TenantID, run.ConversationID)
	if err != nil {
		return tenant.WithContext(ctx, tenant.Context{TenantID: run.TenantID, UserID: run.InitiatingMembershipID, MembershipID: run.InitiatingMembershipID})
	}
	return tenant.WithContext(ctx, tenant.Context{
		TenantID:     run.TenantID,
		UserID:       conversation.OwnerMembershipID,
		MembershipID: run.InitiatingMembershipID,
	})
}

// executeRun performs one run: plan, run read tools, then finalize or pause for
// confirmation.
func (s *Service) executeRun(ctx context.Context, run Run) error {
	runCtx := s.runContext(ctx, run)
	now := s.now().UTC()
	err := s.store.DB().WithContext(runCtx).Transaction(func(tx *gorm.DB) error {
		claimed, claimErr := s.store.ClaimRun(tx, run.TenantID, run.ID, now, now.Add(-staleRunAge))
		if claimErr != nil {
			return claimErr
		}
		if !claimed {
			return errRunClaimLost
		}
		return s.appendEvents(runCtx, tx, run.TenantID, run.ID, []eventSpec{
			{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, run.ID), "status": RunRunning, "occurredAt": now.Format(time.RFC3339)}},
		})
	})
	if err != nil {
		return apperr.From(err)
	}
	query, err := s.runQuery(runCtx, run)
	if err != nil {
		return err
	}
	permissions := s.permissionSet(runCtx)
	memories := s.memoryTexts(runCtx)
	history := s.historyTexts(runCtx, run)

	// Only versions with no binding rows use the legacy catalogue fallback.
	// Disabled or unresolved bindings must never expand the planner's tool set.
	bindings, err := s.store.AgentToolBindings(runCtx, run.TenantID, run.AgentVersionID)
	if err != nil {
		return err
	}
	tools, err := s.store.ToolsByCodes(runCtx, run.TenantID, builtinToolCodes())
	if err != nil {
		return err
	}
	enabledBindings := make(map[uint64]bool, len(bindings))
	for _, binding := range bindings {
		enabledBindings[binding.ToolID] = binding.Enabled
	}
	settings, err := s.toolPolicy(runCtx)
	if err != nil {
		return err
	}
	specs := builtinTools()
	allowed := make([]ToolSpec, 0, len(specs))
	for _, spec := range specs {
		if len(bindings) > 0 && !enabledBindings[tools[spec.Code].ID] {
			continue
		}
		if spec.Code == ToolPayrollCost && (s.humanCapitalCost == nil || !permissions["analytics.metric.read"]) {
			continue
		}
		if toolEnabled(settings.Features, spec) && (permissions[spec.PermissionCode] || spec.Code == ToolKnowledgeSearch) {
			allowed = append(allowed, spec)
		}
	}
	manifestRecorder := &contextManifestRecorder{manifest: contextManifest{
		Version:           1,
		TenantID:          run.TenantID,
		MembershipID:      run.InitiatingMembershipID,
		ConversationID:    run.ConversationID,
		AgentVersionID:    run.AgentVersionID,
		ConfigurationHash: hex.EncodeToString(run.ConfigurationHash),
		PermissionHash:    hashStrings(sortedPermissionCodes(permissions)),
		ToolCodes:         sortedToolCodes(allowed),
		InputHash:         hashStrings([]string{query}),
		MemoryHash:        hashStrings(memories),
		HistoryHash:       hashStrings(history),
		CreatedAt:         now,
	}}
	runCtx = withContextManifestRecorder(runCtx, manifestRecorder)
	manifestCiphertext, manifestHash, err := s.sealContextManifest(manifestRecorder.snapshot())
	if err != nil {
		return err
	}
	if err := s.store.UpdateRun(nil, run.TenantID, run.ID, map[string]any{
		"context_manifest_ciphertext": manifestCiphertext,
		"context_manifest_hash":       manifestHash,
	}); err != nil {
		return err
	}
	plan, planErr := s.gateway.Plan(runCtx, PlanRequest{Query: query, ReferenceDate: now.Format(time.DateOnly), Memories: memories, History: history, Tools: allowed})
	if planErr != nil {
		var modelErr modelFailure
		if errors.As(planErr, &modelErr) {
			return modelErr
		}
		return modelUnavailable
	}
	// 模型调用已发生即计费:放在 Plan 之后、工具执行之前,工具或后续步骤失败
	// 也不影响本次 token 记账。
	s.recordUsage(runCtx, run.TenantID, run.ID, run.CreatedAt, plan.Usage)

	// 多 Agent 协作:把计划中的工具调用归属到各领域 Agent。
	// HR Master Agent 固定作为编排方;跨领域时在事件流中显式记录分工,
	// 使一次运行的协作过程可审计。
	agentTasks := routeAgents(plan.ToolCalls)
	if eventErr := s.appendEvents(runCtx, nil, run.TenantID, run.ID, []eventSpec{
		{Type: "run.routing", Data: map[string]any{
			"agents":       agentTasks,
			"collaborated": len(CollaborativeAgentCodes(agentTasks)) > 1,
		}},
	}); eventErr != nil {
		return eventErr
	}

	stepID, idErr := s.store.NewID()
	if idErr != nil {
		return idErr
	}
	var legacyToolIDs map[string]uint64
	if len(bindings) == 0 {
		legacyToolIDs = s.toolIDs(runCtx, run.TenantID)
	}
	if err := s.store.CreateRunStep(nil, RunStep{
		TenantID: run.TenantID, ID: stepID, AgentRunID: run.ID, StepNo: 0,
		StepType: "plan", Status: "completed", StartedAt: &now, CompletedAt: &now,
	}); err != nil {
		return err
	}

	evidence := make([]CitationView, 0, 4)
	answerParts := make([]string, 0, 4)
	for callIndex, call := range plan.ToolCalls {
		spec, ok := toolByCode(allowed, call.Code)
		if !ok {
			continue
		}
		if callIndex >= int(^uint16(0)) {
			return apperr.InvalidState.WithDetail("工具调用次数超出限制。")
		}
		currentSettings, policyErr := s.toolPolicy(runCtx)
		if policyErr != nil {
			return policyErr
		}
		if !toolEnabled(currentSettings.Features, spec) {
			s.recordGuardrail(runCtx, run.TenantID, run.ID, call.Code, "该 AI 工具已被租户策略停用。")
			if eventErr := s.appendEvents(runCtx, nil, run.TenantID, run.ID, []eventSpec{
				{Type: "tool.status", Data: map[string]any{"toolCode": call.Code, "status": "failed", "errorCode": apperr.PermissionDenied.Code}},
			}); eventErr != nil {
				return eventErr
			}
			continue
		}
		toolCtx := withToolPolicyVersion(runCtx, currentSettings.PolicyVersion)
		callNo := uint16(callIndex + 1)
		toolID := tools[call.Code].ID
		if legacyToolIDs != nil {
			toolID = legacyToolIDs[call.Code]
		}
		if spec.RiskLevel == RiskL3 {
			return s.requestConfirmation(toolCtx, run, stepID, callNo, call, spec, toolID)
		}
		resultText, citations, execErr := s.executeTool(toolCtx, run.ID, stepID, callNo, call, spec, toolID)
		if execErr != nil {
			if apperr.From(execErr).Code == "PERMISSION_DENIED" {
				s.recordGuardrail(runCtx, run.TenantID, run.ID, call.Code, apperr.From(execErr).Detail)
			}
			if eventErr := s.appendEvents(runCtx, nil, run.TenantID, run.ID, []eventSpec{
				{Type: "tool.status", Data: map[string]any{"toolCode": call.Code, "status": "failed", "errorCode": apperr.From(execErr).Code}},
			}); eventErr != nil {
				return eventErr
			}
			continue
		}
		evidence = append(evidence, citations...)
		if strings.TrimSpace(resultText) != "" {
			answerParts = append(answerParts, resultText)
		}
		if eventErr := s.appendEvents(runCtx, nil, run.TenantID, run.ID, []eventSpec{
			{Type: "tool.status", Data: map[string]any{"toolCode": call.Code, "status": "completed", "callNo": callIndex + 1}},
		}); eventErr != nil {
			return eventErr
		}
	}
	return s.finalizeRun(runCtx, run, answerParts, evidence, query, plan.Notes)
}

// finalizeRun writes the assistant message, the result summary and completion
// events, then marks the run succeeded.
func (s *Service) finalizeRun(ctx context.Context, run Run, parts []string, citations []CitationView, query, notes string) error {
	answer := composeAnswer(query, notes, parts, citations)
	now := s.now().UTC()
	summary := map[string]any{"text": answer, "citations": citations}
	summaryJSON, _ := json.Marshal(summary)
	sealedSummary, err := s.cipher.Encrypt(summaryJSON)
	if err != nil {
		return apperr.Internal
	}
	messageID, err := s.store.NewID()
	if err != nil {
		return err
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		sequence, seqErr := s.store.NextMessageSequence(ctx, tx, run.TenantID, run.ConversationID)
		if seqErr != nil {
			return seqErr
		}
		contentCiphertext, cipherErr := s.cipher.EncryptString(answer)
		if cipherErr != nil {
			return cipherErr
		}
		contentHash := sha256.Sum256([]byte(answer))
		metadata := map[string]any{"runId": ids.Encode(ids.Run, run.ID), "citations": citations}
		metadataJSON, _ := json.Marshal(metadata)
		assistantMessage := Message{
			TenantID: run.TenantID, ID: messageID, ConversationID: run.ConversationID, SequenceNo: sequence,
			MessageRole: RoleAssistant, ContentType: "text", ContentCiphertext: contentCiphertext,
			ContentHash: contentHash[:], MetadataJSON: metadataJSON,
		}
		if createErr := s.store.CreateMessage(tx, assistantMessage); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateConversation(tx, run.TenantID, run.ConversationID, map[string]any{"last_message_at": now}); updateErr != nil {
			return updateErr
		}
		if updateErr := s.store.UpdateRun(tx, run.TenantID, run.ID, map[string]any{
			"status":                    RunSucceeded,
			"result_summary_ciphertext": sealedSummary,
			"completed_at":              now,
		}); updateErr != nil {
			return updateErr
		}
		events := []eventSpec{
			{Type: "message.delta", Data: map[string]any{"messageId": ids.Encode(ids.Message, messageID), "delta": answer}},
		}
		for _, citation := range citations {
			events = append(events, eventSpec{Type: "citation.added", Data: map[string]any{
				"citationId": citation.CitationID, "documentId": citation.DocumentID, "documentTitle": citation.DocumentTitle,
			}})
		}
		events = append(events, eventSpec{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, run.ID), "status": RunSucceeded, "occurredAt": now.Format(time.RFC3339)}})
		events = append(events, eventSpec{Type: "run.completed", Data: map[string]any{"runId": ids.Encode(ids.Run, run.ID), "status": RunSucceeded, "messageId": ids.Encode(ids.Message, messageID)}})
		if eventErr := s.appendEvents(ctx, tx, run.TenantID, run.ID, events); eventErr != nil {
			return eventErr
		}
		if s.outbox != nil {
			if _, outboxErr := s.outbox.Append(tx, run.TenantID, outboxEvent("ai_run", run.ID, "com.aihr.ai.run.completed.v1", map[string]any{
				"runId": ids.Encode(ids.Run, run.ID), "conversationId": ids.Encode(ids.Conversation, run.ConversationID),
				"status": RunSucceeded, "messageId": ids.Encode(ids.Message, messageID),
			})); outboxErr != nil {
				return outboxErr
			}
		}
		return s.recordAudit(ctx, tx, "ai.run.complete", "ai_run", run.ID)
	})
	return err
}

// requestConfirmation pauses the run and stores a one-time confirmation token
// hash plus the action hash over the exact tool arguments.
func (s *Service) requestConfirmation(ctx context.Context, run Run, stepID uint64, callNo uint16, call ToolCall, spec ToolSpec, toolID uint64) error {
	if err := validateToolArguments(spec, call.Arguments); err != nil {
		return err
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	argumentsJSON, err := json.Marshal(call.Arguments)
	if err != nil {
		return apperr.Internal
	}
	sealedArguments, err := s.cipher.Encrypt(argumentsJSON)
	if err != nil {
		return apperr.Internal
	}
	argumentsHash := sha256.Sum256(argumentsJSON)
	if toolID == 0 {
		return apperr.DependencyUnavailable.WithDetail("AI 工具尚未注册。")
	}
	invocationID, err := s.store.NewID()
	if err != nil {
		return err
	}
	approvalID, err := s.store.NewID()
	if err != nil {
		return err
	}
	token, tokenHash, err := newConfirmationToken()
	if err != nil {
		return apperr.Internal
	}
	actionHash := confirmationActionHash(run.ID, spec.Code, argumentsJSON)
	now := s.now().UTC()
	expiresAt := now.Add(confirmationTokenTTL)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateToolInvocation(tx, ToolInvocation{
			TenantID: run.TenantID, ID: invocationID, AgentRunStepID: stepID, ToolID: toolID, CallNo: callNo,
			ArgumentsCiphertext: sealedArguments, ArgumentsHash: argumentsHash[:],
			PermissionCode: spec.PermissionCode, PermissionDecision: "granted",
			PolicyVersion: firstNonEmpty(actor.PolicyVersion, "1"), RiskLevel: spec.RiskLevel, Status: "awaiting_confirmation",
			IdempotencyKey: fmt.Sprintf("run:%d:%s:%d", run.ID, spec.Code, callNo),
			StartedAt:      &now,
		}); createErr != nil {
			return createErr
		}
		if createErr := s.store.CreateApprovalRequest(tx, ApprovalRequest{
			TenantID: run.TenantID, ID: approvalID, ToolInvocationID: invocationID,
			RequestedByMembershipID: actor.MembershipID,
			DecisionType:            "user_confirmation",
			ConfirmationTokenHash:   tokenHash,
			ActionHash:              actionHash[:],
			Status:                  ConfirmationPending,
			ExpiresAt:               expiresAt,
		}); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateRun(tx, run.TenantID, run.ID, map[string]any{"status": RunAwaitingConfirmation}); updateErr != nil {
			return updateErr
		}
		if eventErr := s.appendEvents(ctx, tx, run.TenantID, run.ID, []eventSpec{
			{Type: "tool.status", Data: map[string]any{"toolCode": spec.Code, "status": "awaiting_confirmation", "riskLevel": spec.RiskLevel}},
			{Type: "confirmation.required", Data: map[string]any{
				"requestId":         ids.Encode(ids.Approval, approvalID),
				"confirmationToken": token,
				"actionHash":        base64.RawURLEncoding.EncodeToString(actionHash[:]),
				"expiresAt":         expiresAt.Format(time.RFC3339),
				"toolCode":          spec.Code,
				"summary":           string(argumentsJSON),
			}},
			{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, run.ID), "status": RunAwaitingConfirmation}},
		}); eventErr != nil {
			return eventErr
		}
		if s.outbox != nil {
			// Announce the pause so subscribers (notifications, analytics) can react
			// without polling the run.
			if _, outboxErr := s.outbox.Append(tx, run.TenantID, outboxEvent("ai_run", run.ID, "com.aihr.ai.run.awaiting_confirmation.v1", map[string]any{
				"runId":          ids.Encode(ids.Run, run.ID),
				"conversationId": ids.Encode(ids.Conversation, run.ConversationID),
				"status":         RunAwaitingConfirmation,
				"requestId":      ids.Encode(ids.Approval, approvalID),
				"toolCode":       spec.Code,
				"expiresAt":      expiresAt.Format(time.RFC3339),
			})); outboxErr != nil {
				return outboxErr
			}
		}
		return nil
	})
	return err
}

// DecideConfirmation executes or rejects a confirmed tool call.
func (s *Service) DecideConfirmation(ctx context.Context, runID, requestID uint64, decision, token string) (RunView, error) {
	return s.decideConfirmation(ctx, runID, requestID, decision, token, "")
}

func (s *Service) decideConfirmation(ctx context.Context, runID, requestID uint64, decision, token, expectedActionHash string) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	run, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if run.InitiatingMembershipID != actor.MembershipID {
		return RunView{}, apperr.NotFound
	}
	approval, err := s.store.ApprovalRequestByID(ctx, actor.TenantID, requestID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if approval.RequestedByMembershipID != actor.MembershipID || approval.DecisionType != "user_confirmation" {
		return RunView{}, apperr.NotFound
	}
	invocation, err := s.store.ToolInvocationForRun(ctx, actor.TenantID, runID, approval.ToolInvocationID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if approval.Status != ConfirmationPending {
		return RunView{}, apperr.InvalidState.WithDetail("该确认请求已处理。")
	}
	if !s.now().UTC().Before(approval.ExpiresAt) {
		return RunView{}, apperr.InvalidState.WithDetail("确认请求已过期，请重新发起。")
	}
	if !strings.EqualFold(strings.TrimSpace(decision), ConfirmationConfirmed) && !strings.EqualFold(strings.TrimSpace(decision), ConfirmationRejected) {
		return RunView{}, apperr.Validation(apperr.FieldError{Field: "decision", Code: "INVALID_DECISION", Message: "decision 仅支持 confirmed 或 rejected。"})
	}
	tokenHash := sha256.Sum256([]byte(strings.TrimSpace(token)))
	if !hmac.Equal(tokenHash[:], approval.ConfirmationTokenHash) {
		return RunView{}, apperr.PermissionDenied.WithDetail("确认令牌不正确。")
	}
	if run.Status != RunAwaitingConfirmation || invocation.Status != "awaiting_confirmation" {
		return RunView{}, apperr.InvalidState.WithDetail("该运行已不在等待确认状态。")
	}
	permissions := s.permissionSet(ctx)
	if !permissions["ai.use"] {
		return RunView{}, apperr.PermissionDenied
	}
	if expectedActionHash != "" && !hmac.Equal([]byte(expectedActionHash), []byte(base64.RawURLEncoding.EncodeToString(approval.ActionHash))) {
		return RunView{}, apperr.PermissionDenied.WithDetail("确认操作已变更，请重新发起。")
	}
	now := s.now().UTC()
	if strings.EqualFold(strings.TrimSpace(decision), ConfirmationRejected) {
		err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if updateErr := s.store.ClaimConfirmation(tx, actor.TenantID, runID, requestID, actor.MembershipID, ConfirmationRejected, now); updateErr != nil {
				return updateErr
			}
			if updateErr := s.store.UpdateToolInvocation(tx, actor.TenantID, invocation.ID, map[string]any{"status": "rejected", "completed_at": now}); updateErr != nil {
				return updateErr
			}
			if updateErr := s.store.UpdateRun(tx, actor.TenantID, runID, map[string]any{"status": RunRejected, "completed_at": now}); updateErr != nil {
				return updateErr
			}
			if eventErr := s.appendEvents(ctx, tx, actor.TenantID, runID, []eventSpec{
				{Type: "run.status", Data: map[string]any{"runId": ids.Encode(ids.Run, runID), "status": RunRejected, "reasonCode": "USER_REJECTED"}},
				{Type: "run.rejected", Data: map[string]any{"runId": ids.Encode(ids.Run, runID), "status": RunRejected}},
			}); eventErr != nil {
				return eventErr
			}
			return s.recordAudit(ctx, tx, "ai.run.confirmation.reject", "ai_run", runID)
		})
		if err != nil {
			return RunView{}, apperr.From(err)
		}
		updated, err := s.store.RunByID(ctx, actor.TenantID, runID)
		if err != nil {
			return RunView{}, apperr.From(err)
		}
		return s.runView(ctx, updated)
	}

	// Resolve the original persisted tool and check that current policy still
	// allows this exact contract for the run's agent and authenticated member.
	tool, err := s.store.ToolByID(ctx, actor.TenantID, invocation.ToolID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	spec, ok := specByCode(tool.ToolCode)
	bound, err := s.store.BoundToolIDsByVersion(ctx, actor.TenantID, run.AgentVersionID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	_, enabled := bound[tool.ID]
	if !ok || !enabled || tool.Status != "active" || tool.HandlerBuildRef != spec.Code ||
		spec.RiskLevel != RiskL3 || tool.RiskLevel != spec.RiskLevel || invocation.RiskLevel != spec.RiskLevel ||
		tool.ConfirmationPolicy != "user_confirmation" || tool.PermissionCode != spec.PermissionCode ||
		invocation.PermissionCode != spec.PermissionCode || !permissions[spec.PermissionCode] {
		denied := apperr.PermissionDenied.WithDetail("当前策略不再允许执行该确认操作。")
		s.recordGuardrail(ctx, actor.TenantID, runID, tool.ToolCode, denied.Detail)
		return RunView{}, denied
	}
	argumentsJSON, err := s.cipher.Decrypt(invocation.ArgumentsCiphertext)
	if err != nil {
		return RunView{}, apperr.Internal
	}
	actionHash := confirmationActionHash(runID, tool.ToolCode, argumentsJSON)
	if !hmac.Equal(actionHash[:], approval.ActionHash) {
		return RunView{}, apperr.PermissionDenied.WithDetail("确认操作已变更，请重新发起。")
	}
	var arguments map[string]any
	if err := json.Unmarshal(argumentsJSON, &arguments); err != nil {
		return RunView{}, apperr.Internal
	}
	settings, err := s.toolPolicy(ctx)
	if err != nil {
		return RunView{}, err
	}
	if !toolEnabled(settings.Features, spec) {
		denied := apperr.PermissionDenied.WithDetail("该 AI 工具已被租户策略停用。")
		s.recordGuardrail(ctx, actor.TenantID, runID, tool.ToolCode, denied.Detail)
		return RunView{}, denied
	}
	actor.PolicyVersion = firstNonEmpty(settings.PolicyVersion, actor.PolicyVersion)
	if err := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.store.ClaimConfirmation(tx, actor.TenantID, runID, requestID, actor.MembershipID, ConfirmationConfirmed, s.now().UTC()); err != nil {
			return err
		}
		return s.store.UpdateToolInvocation(tx, actor.TenantID, invocation.ID, map[string]any{"policy_version": firstNonEmpty(actor.PolicyVersion, invocation.PolicyVersion)})
	}); err != nil {
		return RunView{}, apperr.From(err)
	}

	// Keep the caller's verified identity and let the owning domain resolve and
	// validate current self-service employment and other business constraints.
	actor.AIRunID, actor.AIToolInvocationID = runID, invocation.ID
	runCtx := tenant.WithContext(ctx, actor)
	runCtx, err = s.restoreContextManifest(runCtx, run)
	if err != nil {
		return RunView{}, apperr.Internal
	}
	submission := &workflowSubmission{}
	resultText, citations, execErr := s.dispatchTool(withWorkflowSubmission(runCtx, submission), ToolCall{Code: tool.ToolCode, Arguments: arguments}, invocation.IdempotencyKey)
	if workflowSubjectForTool(tool.ToolCode) != "" && (execErr != nil || submission.subjectID == 0) {
		// A response/readback error can occur after the attendance commit.
		committed, text, receiptErr := s.committedWorkflowSubmission(runCtx, run, invocation, tool.ToolCode)
		if receiptErr != nil {
			return RunView{}, apperr.From(receiptErr)
		}
		if committed != nil {
			submission, resultText, execErr = committed, text, nil
		}
	}
	if execErr == nil && submission.subjectID != 0 {
		recordWorkflowContextSource(runCtx, submission)
		if err := s.persistContextManifest(runCtx, actor.TenantID, runID); err != nil {
			return RunView{}, apperr.From(err)
		}
		if err := s.waitForWorkflow(runCtx, run, invocation, resultText, submission, false); err != nil {
			return RunView{}, apperr.From(err)
		}
		updated, err := s.store.RunByID(ctx, actor.TenantID, runID)
		if err != nil {
			return RunView{}, apperr.From(err)
		}
		return s.runView(ctx, updated)
	}
	now = s.now().UTC()
	if execErr != nil && apperr.Is(execErr, "PERMISSION_DENIED") {
		s.recordGuardrail(ctx, actor.TenantID, runID, tool.ToolCode, apperr.From(execErr).Detail)
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := lockWorkflowRun(tx, run.TenantID, runID)
		if err != nil {
			return err
		}
		if locked.Status != RunAwaitingConfirmation {
			return nil
		}
		invocationUpdates := map[string]any{"completed_at": now, "policy_version": firstNonEmpty(actor.PolicyVersion, invocation.PolicyVersion)}
		if execErr != nil {
			invocationUpdates["status"] = "failed"
			invocationUpdates["error_code"] = apperr.From(execErr).Code
		} else {
			invocationUpdates["status"] = "completed"
			if len(resultText) > 0 {
				if sealed, cipherErr := s.cipher.EncryptString(resultText); cipherErr == nil {
					invocationUpdates["result_summary_ciphertext"] = sealed
				}
			}
		}
		if updateErr := s.store.UpdateToolInvocation(tx, actor.TenantID, invocation.ID, invocationUpdates); updateErr != nil {
			return updateErr
		}
		if execErr != nil {
			if updateErr := s.store.UpdateRun(tx, actor.TenantID, runID, map[string]any{
				"status": RunFailed, "completed_at": now, "error_code": apperr.From(execErr).Code,
			}); updateErr != nil {
				return updateErr
			}
			return s.appendEvents(ctx, tx, actor.TenantID, runID, []eventSpec{
				{Type: "run.error", Data: map[string]any{"runId": ids.Encode(ids.Run, runID), "code": apperr.From(execErr).Code}},
			})
		}
		return nil
	})
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if execErr != nil {
		updated, err := s.store.RunByID(ctx, actor.TenantID, runID)
		if err != nil {
			return RunView{}, apperr.From(err)
		}
		return s.runView(ctx, updated)
	}
	parts := []string{}
	if strings.TrimSpace(resultText) != "" {
		parts = append(parts, resultText)
	}
	// 确认后继续执行的路径不再调用模型,因此没有模型回答可引用。
	if err := s.finalizeRun(runCtx, run, parts, citations, "", ""); err != nil {
		return RunView{}, apperr.From(err)
	}
	updated, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	return s.runView(ctx, updated)
}

// ---------------------------------------------------------------- helpers

func (s *Service) runQuery(ctx context.Context, run Run) (string, error) {
	snapshot, err := s.cipher.Decrypt(run.InputSnapshotCiphertext)
	if err != nil {
		return "", apperr.Internal
	}
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(snapshot, &payload); err != nil {
		return "", apperr.Internal
	}
	return payload.Message, nil
}

func (s *Service) permissionSet(ctx context.Context) map[string]bool {
	result := map[string]bool{}
	codes, err := s.identity.PermissionCodes(ctx)
	if err != nil {
		return result
	}
	for _, code := range codes {
		result[code] = true
	}
	return result
}

func (s *Service) memoryTexts(ctx context.Context) []string {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil
	}
	items, err := s.store.Memories(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return nil
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if content, decryptErr := s.cipher.DecryptString(item.ContentCiphertext); decryptErr == nil {
			result = append(result, content)
		}
	}
	return result
}

func (s *Service) historyTexts(ctx context.Context, run Run) []string {
	messages, err := s.store.RecentMessages(ctx, run.TenantID, run.ConversationID, 6)
	if err != nil {
		return nil
	}
	result := make([]string, 0, len(messages))
	for _, message := range messages {
		if content, decryptErr := s.cipher.DecryptString(message.ContentCiphertext); decryptErr == nil {
			result = append(result, message.MessageRole+": "+content)
		}
	}
	return result
}

func (s *Service) toolIDs(ctx context.Context, tenantID uint64) map[string]uint64 {
	codes := builtinToolCodes()
	// Reconcile the catalogue first: ai_tool_invocations.tool_id is a foreign key
	// into ai_tools, so a tenant provisioned before a tool existed would lose its
	// audit rows (or fail the call) instead of using the new tool.
	if err := s.EnsureTools(ctx, tenantID); err != nil {
		s.log.Warn("could not reconcile tool catalogue", "tenantId", tenantID, "error", err.Error())
	}
	tools, err := s.store.ToolsByCodes(ctx, tenantID, codes)
	if err != nil {
		return map[string]uint64{}
	}
	result := map[string]uint64{}
	for code, tool := range tools {
		result[code] = tool.ID
	}
	return result
}

func toolByCode(specs []ToolSpec, code string) (ToolSpec, bool) {
	for _, spec := range specs {
		if spec.Code == code {
			return spec, true
		}
	}
	return ToolSpec{}, false
}

func specByCode(code string) (ToolSpec, bool) {
	return toolByCode(builtinTools(), code)
}

// executeTool dispatches one tool call to the owning domain.
func (s *Service) executeTool(ctx context.Context, runID, stepID uint64, callNo uint16, call ToolCall, spec ToolSpec, toolID uint64) (string, []CitationView, error) {
	if toolID == 0 {
		return "", nil, apperr.DependencyUnavailable.WithDetail("AI 工具尚未注册。")
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return "", nil, err
	}
	started := s.now().UTC()
	text, citations, err := s.dispatchTool(ctx, call, "")
	completed := s.now().UTC()
	if err == nil {
		if updateErr := s.persistContextManifest(ctx, actor.TenantID, runID); updateErr != nil {
			return "", nil, apperr.From(updateErr)
		}
	}
	if invocationID, idErr := s.store.NewID(); idErr == nil {
		status := "completed"
		var errorCode *string
		if err != nil {
			status = "failed"
			code := apperr.From(err).Code
			errorCode = &code
		}
		argumentsJSON, _ := json.Marshal(call.Arguments)
		sealedArguments, _ := s.cipher.Encrypt(argumentsJSON)
		argumentsHash := sha256.Sum256(argumentsJSON)
		invocation := ToolInvocation{
			TenantID: actor.TenantID, ID: invocationID, AgentRunStepID: stepID,
			ToolID: toolID, CallNo: callNo, ArgumentsCiphertext: sealedArguments, ArgumentsHash: argumentsHash[:],
			PermissionCode: spec.PermissionCode, PermissionDecision: "granted", PolicyVersion: firstNonEmpty(actor.PolicyVersion, "1"),
			RiskLevel: spec.RiskLevel, Status: status, IdempotencyKey: fmt.Sprintf("tool:%s:%d", call.Code, invocationID),
			StartedAt: &started, CompletedAt: &completed, ErrorCode: errorCode,
		}
		if text != "" {
			if sealed, cipherErr := s.cipher.EncryptString(text); cipherErr == nil {
				invocation.ResultSummaryCiphertext = sealed
			}
		}
		if createErr := s.store.CreateToolInvocation(nil, invocation); createErr != nil {
			s.log.Warn("could not record the ai tool invocation", "tool", call.Code, "error", createErr.Error())
		}
	}
	return text, citations, err
}

func recordWorkflowContextSource(ctx context.Context, submission *workflowSubmission) {
	if submission == nil || submission.subjectID == 0 {
		return
	}
	switch submission.subjectType {
	case attendance.SubjectLeaveApplication:
		recordContextSources(ctx, "attendance.leave_application", ids.Encode(ids.LeaveApp, submission.subjectID))
	case attendance.SubjectAttendanceAdjustment:
		recordContextSources(ctx, "attendance.adjustment", ids.Encode(ids.Adjustment, submission.subjectID))
	}
}

// dispatchTool executes the concrete tool against its domain service.
func (s *Service) dispatchTool(ctx context.Context, call ToolCall, idempotencyKey string) (string, []CitationView, error) {
	spec, ok := specByCode(call.Code)
	if !ok {
		return "", nil, apperr.NotFound
	}
	if err := validateToolArguments(spec, call.Arguments); err != nil {
		return "", nil, err
	}
	switch call.Code {
	case ToolKnowledgeSearch:
		if s.knowledge == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		query, _ := call.Arguments["query"].(string)
		topK := 3
		if raw, ok := call.Arguments["topK"].(float64); ok {
			topK = int(raw)
		}
		if raw, ok := call.Arguments["topK"].(int); ok {
			topK = raw
		}
		response, err := s.knowledge.Search(ctx, knowledgeSearchInput(query, topK))
		if err != nil {
			return "", nil, err
		}
		if len(response.Results) == 0 {
			return "未在企业知识库中检索到相关制度依据。", nil, nil
		}
		citations := make([]CitationView, 0, len(response.Results))
		builder := strings.Builder{}
		builder.WriteString("根据企业制度：")
		for index, result := range response.Results {
			recordContextSources(ctx, "knowledge.document", result.DocumentID)
			recordContextSources(ctx, "knowledge.citation", result.CitationID)
			citations = append(citations, CitationView{
				CitationID: result.CitationID, DocumentID: result.DocumentID,
				DocumentTitle: result.DocumentTitle, DocumentVersion: result.DocumentVersion, Snippet: result.Snippet,
			})
			if index > 0 {
				builder.WriteString("；")
			}
			builder.WriteString(result.DocumentTitle + "（" + result.Snippet + "）")
		}
		return builder.String(), citations, nil
	case ToolLeaveBalance:
		if s.attendance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		canReadAll := s.permissionSet(ctx)["attendance.leave.read"]
		accounts, err := s.attendance.ListAccounts(ctx, 0, canReadAll)
		if err != nil {
			return "", nil, err
		}
		leaveTypeCode, _ := call.Arguments["leaveTypeCode"].(string)
		for _, account := range accounts {
			if leaveTypeCode != "" && account.LeaveTypeCode != leaveTypeCode {
				continue
			}
			recordContextSources(ctx, "attendance.leave_account", account.AccountID)
			return fmt.Sprintf("你的%s余额为 %s 天（已用 %s 天，审批中预占 %s 天）。",
				account.LeaveTypeName, account.AvailableDays, account.UsedDays, account.ReservedDays), nil, nil
		}
		return "未查询到对应的假期账户，可能尚未分配额度。", nil, nil
	case ToolAttendanceRecords:
		if s.attendance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		from, to := toolDateRange(call.Arguments)
		punches, err := s.attendance.ListPunches(ctx, 0, from, to, 50)
		if err != nil {
			return "", nil, err
		}
		if len(punches) == 0 {
			return fmt.Sprintf("%s 至 %s 期间没有打卡记录。", from, to), nil, nil
		}
		var builder strings.Builder
		fmt.Fprintf(&builder, "%s 至 %s 共 %d 条打卡记录：", from, to, len(punches))
		for index, punch := range punches {
			recordContextSources(ctx, "attendance.punch", punch.PunchID)
			if index >= 10 {
				break
			}
			fmt.Fprintf(&builder, "\n- %s %s（来源 %s）", punch.PunchedAt.Format("2006-01-02 15:04"), punch.PunchType, punch.SourceCode)
		}
		return builder.String(), nil, nil
	case ToolAttendanceExceptions:
		if s.attendance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		from, to := toolDateRange(call.Arguments)
		results, err := s.attendance.ListDailyResults(ctx, 0, from, to)
		if err != nil {
			return "", nil, err
		}
		for _, result := range results {
			recordContextSources(ctx, "attendance.daily_result", result.ResultID)
		}
		late, early, absent := 0, 0, 0
		var builder strings.Builder
		for _, result := range results {
			switch result.Status {
			case "late":
				late++
			case "early_leave":
				early++
			case "absent":
				absent++
			default:
				continue
			}
			fmt.Fprintf(&builder, "\n- %s %s（迟到 %d 分钟，早退 %d 分钟，缺勤 %d 分钟）", result.WorkDate, result.Status, result.LateMinutes, result.EarlyLeaveMinutes, result.AbsenceMinutes)
		}
		if late+early+absent == 0 {
			return fmt.Sprintf("%s 至 %s 期间没有考勤异常记录。", from, to), nil, nil
		}
		return fmt.Sprintf("%s 至 %s 考勤异常：迟到 %d 次、早退 %d 次、缺勤 %d 天。%s", from, to, late, early, absent, builder.String()), nil, nil
	case ToolLeavePreview:
		if s.attendance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		leaveTypeCode, _ := call.Arguments["leaveTypeCode"].(string)
		startAt, _ := call.Arguments["startAt"].(string)
		endAt, _ := call.Arguments["endAt"].(string)
		preview, err := s.attendance.PreviewLeave(ctx, attendance.LeavePreviewInput{
			LeaveTypeCode: leaveTypeCode, StartsAt: startAt, EndsAt: endAt,
		})
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("请假预览：共 %s 天（%d 分钟），可用余额 %s 天。",
			preview.RequestedDays, preview.RequestedMinutes, preview.AvailableDays), nil, nil
	case ToolLeaveSubmit:
		if idempotencyKey == "" {
			return "", nil, apperr.PermissionDenied
		}
		if s.attendance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		leaveTypeCode, _ := call.Arguments["leaveTypeCode"].(string)
		startAt, _ := call.Arguments["startAt"].(string)
		endAt, _ := call.Arguments["endAt"].(string)
		reason, _ := call.Arguments["reason"].(string)
		application, err := s.attendance.SubmitLeave(ctx, attendance.SubmitLeaveInput{
			LeaveTypeCode: leaveTypeCode, StartsAt: startAt, EndsAt: endAt, Reason: reason,
		}, attendance.RequestMeta{IdempotencyKey: idempotencyKey})
		if err != nil {
			return "", nil, err
		}
		if err := recordWorkflowSubmission(ctx, attendance.SubjectLeaveApplication, ids.LeaveApp, application.ApplicationID); err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("已提交请假申请 %s，当前状态 %s，审批通过后额度才会转为已用。",
			application.ApplicationNo, application.Status), nil, nil
	case ToolAdjustmentSubmit:
		if idempotencyKey == "" {
			return "", nil, apperr.PermissionDenied
		}
		if s.attendance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		punchType, _ := call.Arguments["punchType"].(string)
		punchAt, _ := call.Arguments["punchAt"].(string)
		reason, _ := call.Arguments["reason"].(string)
		adjustment, err := s.attendance.SubmitAdjustment(ctx, attendance.SubmitAdjustmentInput{
			PunchType: punchType, PunchAt: punchAt, Reason: reason,
		}, attendance.RequestMeta{IdempotencyKey: idempotencyKey})
		if err != nil {
			return "", nil, err
		}
		if err := recordWorkflowSubmission(ctx, attendance.SubjectAttendanceAdjustment, ids.Adjustment, adjustment.AdjustmentID); err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("已提交补卡申请 %s（补 %s），当前状态 %s，审批通过后考勤结果会重新结算。",
			adjustment.AdjustmentID, adjustment.RequestedPunchType, adjustment.Status), nil, nil
	case ToolPayslipSelf:
		if s.payroll == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		slips, err := s.payroll.ListPayslips(ctx)
		if err != nil {
			return "", nil, err
		}
		if len(slips) == 0 {
			return "暂未查询到已发布的工资单。", nil, nil
		}
		recordPayslipSources(ctx, slips[:1])
		latest := slips[0]
		return fmt.Sprintf("你最近一期工资单（%s）实发 %s %s，应发 %s，扣款 %s。", latest.GeneratedAt.Format("2006-01-02"), latest.Net, latest.Currency, latest.Gross, latest.Deductions), nil, nil
	case ToolPayrollAnomaly:
		slips, err := s.payrollSlips(ctx)
		if err != nil {
			return "", nil, err
		}
		if len(slips) == 0 {
			return "暂未查询到已发布的工资单。", nil, nil
		}
		recordPayslipSources(ctx, slips[:1])
		latest := slips[0]
		var builder strings.Builder
		fmt.Fprintf(&builder, "工资异常检测(%d 年 %d 月,实发 %s %s):", latest.Year, latest.Month, latest.Net, latest.Currency)
		issues := 0
		for _, component := range latest.Components {
			amount, parseErr := strconv.ParseFloat(component.Amount, 64)
			if parseErr == nil && amount <= 0 {
				fmt.Fprintf(&builder, "\n- 构成项「%s」金额为 %s,请确认是否为占位或录入错误。", component.Name, component.Amount)
				issues++
			}
		}
		if len(latest.Components) == 0 {
			builder.WriteString("\n- 工资单没有任何构成项,应发与扣款缺少明细支撑。")
			issues++
		}
		if issues == 0 {
			builder.WriteString("\n- 未发现明显异常项(无负数金额、构成项完整)。")
		}
		builder.WriteString("\n\n说明:仅检查金额正负与构成完整性,不校验个税与社保政策是否正确;如需核对请查阅薪酬档案。")
		return builder.String(), nil, nil
	case ToolPayrollDiff:
		slips, err := s.payrollSlips(ctx)
		if err != nil {
			return "", nil, err
		}
		if len(slips) < 2 {
			return "需要至少两期工资单才能做差异分析。", nil, nil
		}
		recordPayslipSources(ctx, slips[:2])
		current, previous := slips[0], slips[1]
		currentGross, currentErr := strconv.ParseFloat(current.Gross, 64)
		previousGross, previousErr := strconv.ParseFloat(previous.Gross, 64)
		if currentErr != nil || previousErr != nil {
			return "工资单金额格式异常，无法计算差异。", nil, nil
		}
		var builder strings.Builder
		fmt.Fprintf(&builder, "工资差异分析(%d 年 %d 月 对比 %d 年 %d 月):", current.Year, current.Month, previous.Year, previous.Month)
		fmt.Fprintf(&builder, "\n- 应发:%s → %s(变化 %+.2f)", previous.Gross, current.Gross, currentGross-previousGross)
		fmt.Fprintf(&builder, "\n- 实发:%s → %s", previous.Net, current.Net)
		if len(current.Components) > 0 {
			builder.WriteString("\n- 当期构成项:")
			for _, component := range current.Components {
				fmt.Fprintf(&builder, " %s %s;", component.Name, component.Amount)
			}
		}
		builder.WriteString("\n\n说明:差异只说明金额变化,不判断变化是否合理;奖金、补发与考勤扣款等需结合业务单据核对。")
		return builder.String(), nil, nil
	case ToolPayrollCost:
		text, err := s.departmentCostText(ctx, call.Arguments)
		return text, nil, err
	case ToolPayrollExplain:
		slips, err := s.payrollSlips(ctx)
		if err != nil {
			return "", nil, err
		}
		if len(slips) == 0 {
			return "暂未查询到已发布的工资单。", nil, nil
		}
		recordPayslipSources(ctx, slips[:1])
		latest := slips[0]
		var builder strings.Builder
		fmt.Fprintf(&builder, "工资核算解释(%d 年 %d 月):", latest.Year, latest.Month)
		if len(latest.Components) == 0 {
			builder.WriteString("\n- 该期工资单没有构成项明细,无法解释核算过程。")
		} else {
			builder.WriteString("\n- 构成项:")
			for _, component := range latest.Components {
				fmt.Fprintf(&builder, "\n  · %s(%s):%s", component.Name, component.Type, component.Amount)
			}
		}
		fmt.Fprintf(&builder, "\n- 汇总:应发 %s,扣款 %s,实发 %s(%s)。", latest.Gross, latest.Deductions, latest.Net, latest.Currency)
		builder.WriteString("\n\n说明:以上依据工资单已存储的构成项与金额,可解释「由哪些项组成」;个税与社保的具体计算规则不在此回答范围内。")
		return builder.String(), nil, nil
	case ToolPerformanceSelf:
		if s.performance == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		reviews, err := s.performance.ListReviews(ctx, 0, 0, "", true)
		if err != nil {
			return "", nil, err
		}
		if len(reviews) == 0 {
			return "暂未查询到你的绩效评价。", nil, nil
		}
		latest := reviews[0]
		recordContextSources(ctx, "performance.review", latest.ReviewID)
		rating := latest.OverallRating
		if rating == "" {
			rating = "尚未评定"
		}
		return fmt.Sprintf("你最近的绩效评价状态为 %s，总体等级 %s。", latest.Status, rating), nil, nil
	case ToolPerformanceGoalDraft:
		review, err := s.performanceReviewArg(ctx, call)
		if err != nil {
			return "", nil, err
		}
		if len(review.Ratings) == 0 {
			return "该评价模板没有评分维度,无法生成目标草稿;请先在模板中补充维度。", nil, nil
		}
		var builder strings.Builder
		builder.WriteString("绩效目标草稿(依据评价模板维度生成,请修改后使用):\n")
		for index, section := range review.Ratings {
			fmt.Fprintf(&builder, "\n%d. %s\n   - 目标:提升「%s」相关产出,明确可衡量的结果\n   - 衡量:设定基线值与目标值,并约定检查节点", index+1, section.Title, section.Title)
		}
		builder.WriteString("\n\n说明:以上仅为结构草稿,具体指标需结合岗位职责填写。")
		return builder.String(), nil, nil
	case ToolPerformanceSelfOrganize:
		review, err := s.performanceReviewArg(ctx, call)
		if err != nil {
			return "", nil, err
		}
		var builder strings.Builder
		builder.WriteString("自评内容整理:\n")
		if review.OverallRating != "" {
			fmt.Fprintf(&builder, "\n- 自评等级:%s", review.OverallRating)
		}
		rated := 0
		for _, section := range review.Ratings {
			if section.Rating == "" {
				continue
			}
			rated++
			fmt.Fprintf(&builder, "\n- %s:%s", section.Title, section.Rating)
			if section.Comments != "" {
				fmt.Fprintf(&builder, "(说明:%s)", section.Comments)
			}
		}
		if rated == 0 {
			builder.WriteString("\n- 目前还没有填写任何维度评分。")
		}
		if len(review.Goals) > 0 {
			builder.WriteString("\n\n目标进展:")
			for _, goal := range review.Goals {
				status := goal.Status
				if status == "" {
					status = "未填写"
				}
				fmt.Fprintf(&builder, "\n- %s(%s)", goal.Title, status)
				if goal.Result != "" {
					fmt.Fprintf(&builder, ",结果:%s", goal.Result)
				}
			}
		}
		return builder.String(), nil, nil
	case ToolPerformanceFeedback:
		review, err := s.performanceReviewArg(ctx, call)
		if err != nil {
			return "", nil, err
		}
		rating := review.OverallRating
		if rating == "" {
			rating = "尚未评定"
		}
		var builder strings.Builder
		fmt.Fprintf(&builder, "绩效反馈要点(评价状态 %s,总体等级 %s):", review.Status, rating)
		achieved, pending := 0, 0
		for _, goal := range review.Goals {
			if goal.Status == "completed" {
				achieved++
			} else {
				pending++
			}
		}
		fmt.Fprintf(&builder, "\n- 目标达成:%d 项完成,%d 项未完成", achieved, pending)
		for _, section := range review.Ratings {
			if section.Rating == "" {
				continue
			}
			fmt.Fprintf(&builder, "\n- %s 评价 %s", section.Title, section.Rating)
		}
		if review.Narrative != "" {
			fmt.Fprintf(&builder, "\n- 评语:%s", review.Narrative)
		}
		return builder.String(), nil, nil
	case ToolPerformanceOutline:
		review, err := s.performanceReviewArg(ctx, call)
		if err != nil {
			return "", nil, err
		}
		var builder strings.Builder
		builder.WriteString("绩效面谈提纲:\n")
		builder.WriteString("\n1. 回顾目标完成情况")
		if len(review.Goals) == 0 {
			builder.WriteString(":本期没有登记目标,先确认目标是否需要补录。")
		} else {
			for _, goal := range review.Goals {
				fmt.Fprintf(&builder, "\n   - %s(当前状态 %s)", goal.Title, goal.Status)
			}
		}
		builder.WriteString("\n\n2. 反馈评价结果")
		if review.OverallRating != "" {
			fmt.Fprintf(&builder, ":总体等级 %s。", review.OverallRating)
		} else {
			builder.WriteString(":评价等级尚未确定,先沟通初评意见。")
		}
		for _, section := range review.Ratings {
			if section.Rating != "" {
				fmt.Fprintf(&builder, "\n   - %s:%s", section.Title, section.Rating)
			}
		}
		builder.WriteString("\n\n3. 讨论待改进项:就已完成的评价内容确认差距与原因。")
		builder.WriteString("\n\n4. 商定下期目标与支持:结合本期结果约定下一周期目标与所需支持。")
		builder.WriteString("\n\n5. 记录面谈结论:在评价的「面谈」中登记小结、共识与后续计划。")
		return builder.String(), nil, nil
	case ToolTrainingSelf:
		if s.training == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		enrollments, err := s.training.ListEnrollments(ctx)
		if err != nil {
			return "", nil, err
		}
		if len(enrollments) == 0 {
			return "暂未查询到你的培训报名。", nil, nil
		}
		completed := 0
		for _, enrollment := range enrollments {
			recordContextSources(ctx, "training.enrollment", enrollment.EnrollmentID)
			if enrollment.Status == "completed" {
				completed++
			}
		}
		return fmt.Sprintf("你共有 %d 条培训报名，其中 %d 条已完成。", len(enrollments), completed), nil, nil
	case ToolTrainingRecommend:
		if s.training == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		keyword, _ := call.Arguments["keyword"].(string)
		limit := 5
		if raw, ok := call.Arguments["limit"].(float64); ok && raw > 0 && raw <= 20 {
			limit = int(raw)
		}
		enrollments, err := s.training.ListEnrollments(ctx)
		if err != nil {
			return "", nil, err
		}
		completed := map[string]struct{}{}
		for _, enrollment := range enrollments {
			if enrollment.Status == "completed" {
				recordContextSources(ctx, "training.enrollment", enrollment.EnrollmentID)
				completed[enrollment.CourseID] = struct{}{}
			}
		}
		courses, err := s.training.ListCourses(ctx, "active")
		if err != nil {
			return "", nil, err
		}
		for _, course := range courses {
			recordContextSources(ctx, "training.course", course.CourseID)
		}
		lowered := strings.ToLower(strings.TrimSpace(keyword))
		var builder strings.Builder
		matched := 0
		for _, course := range courses {
			if _, done := completed[course.CourseID]; done {
				continue
			}
			if lowered != "" && !strings.Contains(strings.ToLower(course.Title), lowered) {
				continue
			}
			if matched >= limit {
				break
			}
			matched++
			fmt.Fprintf(&builder, "\n- %s(%s)", course.Title, course.DeliveryType)
			if course.DurationMinutes != nil {
				fmt.Fprintf(&builder, ",时长 %d 分钟", *course.DurationMinutes)
			}
			if course.InstructorName != "" {
				fmt.Fprintf(&builder, ",讲师 %s", course.InstructorName)
			}
		}
		if matched == 0 {
			if lowered != "" {
				return fmt.Sprintf("在架课程中没有匹配「%s」且你尚未完成的课程。", keyword), nil, nil
			}
			return "目前没有你尚未完成的在架课程。", nil, nil
		}
		return "推荐课程(已排除你已完成的课程):" + builder.String(), nil, nil
	case ToolTrainingSummary:
		if s.training == nil {
			return "", nil, apperr.DependencyUnavailable
		}
		enrollments, err := s.training.ListEnrollments(ctx)
		if err != nil {
			return "", nil, err
		}
		if len(enrollments) == 0 {
			return "暂未查询到你的培训记录。", nil, nil
		}
		for _, enrollment := range enrollments {
			recordContextSources(ctx, "training.enrollment", enrollment.EnrollmentID)
		}
		var builder strings.Builder
		builder.WriteString("培训内容总结:")
		totalMinutes := uint32(0)
		completedCount := 0
		for _, enrollment := range enrollments {
			status := enrollment.Status
			if status == "completed" {
				completedCount++
			}
			title := enrollment.CourseTitle
			if title == "" {
				title = enrollment.CourseID
			}
			fmt.Fprintf(&builder, "\n- %s(%s)", title, status)
			if enrollment.LearnedMinutes != nil {
				totalMinutes += *enrollment.LearnedMinutes
				fmt.Fprintf(&builder, ",学习 %d 分钟", *enrollment.LearnedMinutes)
			}
			if enrollment.Result != "" {
				fmt.Fprintf(&builder, ",结果:%s", enrollment.Result)
			}
		}
		fmt.Fprintf(&builder, "\n\n共 %d 条报名,%d 条已完成", len(enrollments), completedCount)
		if totalMinutes > 0 {
			fmt.Fprintf(&builder, ",累计学习 %d 分钟", totalMinutes)
		}
		builder.WriteString("。")
		return builder.String(), nil, nil
	case ToolCandidateMatch:
		return s.candidateMatch(ctx, call)
	case ToolInterviewQuestions:
		interview, err := s.interviewArg(ctx, call)
		if err != nil {
			return "", nil, err
		}
		recordContextSources(ctx, "recruitment.interview", interview.InterviewID)
		var builder strings.Builder
		fmt.Fprintf(&builder, "面试问题草稿(第 %d 轮,%s):", interview.Round, interview.Type)
		builder.WriteString("\n\n1. 开场与背景核实")
		builder.WriteString("\n   - 请简述最近一段工作经历中你负责的核心内容与成果。")
		builder.WriteString("\n   - 为什么考虑离开当前岗位/为什么对这个机会感兴趣?")
		builder.WriteString("\n\n2. 专业能力")
		builder.WriteString("\n   - 请举一个你主导解决的具体技术或业务难题,说明你的判断依据与结果。")
		builder.WriteString("\n   - 在最近的项目中,你如何验证工作成果的质量?")
		builder.WriteString("\n\n3. 协作与沟通")
		builder.WriteString("\n   - 描述一次与同事意见不一致的经历,你如何推进达成一致?")
		builder.WriteString("\n   - 你如何向非专业背景的同事解释复杂问题?")
		builder.WriteString("\n\n4. 动机与稳定性")
		builder.WriteString("\n   - 未来一年你希望获得哪些成长?期望团队提供什么支持?")
		builder.WriteString("\n\n说明:以上为通用结构草稿,需结合岗位要求与候选人经历补充针对性问题;不作为录用判断依据。")
		return builder.String(), nil, nil
	case ToolInterviewSummary:
		interview, err := s.interviewArg(ctx, call)
		if err != nil {
			return "", nil, err
		}
		recordContextSources(ctx, "recruitment.interview", interview.InterviewID)
		if len(interview.Feedback) == 0 {
			return fmt.Sprintf("第 %d 轮面试暂无已提交的反馈,无法整理面试记录。请先在面试中录入反馈。", interview.Round), nil, nil
		}
		var builder strings.Builder
		fmt.Fprintf(&builder, "面试记录草稿(第 %d 轮,%s,状态 %s):", interview.Round, interview.Type, interview.Status)
		recommendations := map[string]int{}
		for index, entry := range interview.Feedback {
			fmt.Fprintf(&builder, "\n\n%d. 面试官反馈", index+1)
			if entry.Recommendation != nil && strings.TrimSpace(*entry.Recommendation) != "" {
				fmt.Fprintf(&builder, "(建议:%s)", *entry.Recommendation)
				recommendations[*entry.Recommendation]++
			}
			if strings.TrimSpace(entry.Feedback) != "" {
				fmt.Fprintf(&builder, "\n   %s", strings.TrimSpace(entry.Feedback))
			} else {
				builder.WriteString("\n   未填写文字反馈。")
			}
		}
		if len(recommendations) > 0 {
			builder.WriteString("\n\n建议分布:")
			for code, count := range recommendations {
				fmt.Fprintf(&builder, " %s×%d;", code, count)
			}
		}
		builder.WriteString("\n\n说明:以上内容整理自已提交的反馈,未做主观评价;最终结论需招聘负责人结合岗位要求判断。")
		return builder.String(), nil, nil
	default:
		return "", nil, apperr.New(422, "UNKNOWN_TOOL", "Unknown tool", "未知的 AI 工具。")
	}
}

func knowledgeSearchInput(query string, topK int) knowledge.SearchInput {
	return knowledge.SearchInput{Query: query, TopK: topK}
}

// composeAnswer builds the final localized answer from tool outputs.
//
// 优先级:工具产出 > 知识库引用 > 模型回答(notes) > 明确的"无数据"提示。
// 模型回答放在工具产出之后,是因为工具结果来自企业真实数据,可信度更高;
// 只有在没有任何业务数据可引用时才使用模型的自然语言回答。
func composeAnswer(query, notes string, parts []string, citations []CitationView) string {
	if len(parts) == 0 {
		if len(citations) > 0 {
			return "根据企业制度：" + citations[0].Snippet
		}
		if trimmed := strings.TrimSpace(notes); trimmed != "" {
			return trimmed
		}
		return "未检索到可回答该问题的企业制度依据，也未查询到相关业务数据。请补充信息或联系 HR 确认。"
	}
	return strings.Join(parts, "\n")
}

func confirmationActionHash(runID uint64, toolCode string, argumentsJSON []byte) [sha256.Size]byte {
	return sha256.Sum256(append([]byte(ids.Encode(ids.Run, runID)+":"+toolCode+":"), argumentsJSON...))
}

func newConfirmationToken() (string, []byte, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(buffer)
	hash := sha256.Sum256([]byte(token))
	return token, hash[:], nil
}

var (
	_ = hex.EncodeToString
	_ = idempotency.HashRequest
	_ = types.JSON{}
	_ = gorm.ErrRecordNotFound
)

// recordUsage persists one usage record per model invocation and reports the
// tokens to the platform-usage domain. Failures never fail the run.
func (s *Service) recordUsage(ctx context.Context, tenantID, runID uint64, startedAt time.Time, usage TokenUsage) {
	occurredAt := s.now().UTC()
	record := UsageRecord{
		TenantID: tenantID, ID: runID,
		ProviderCode: s.modelProvider, ModelCode: s.modelCode,
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		Status: "succeeded", OccurredAt: occurredAt,
	}
	duration := uint32(time.Since(startedAt).Milliseconds())
	record.DurationMS = &duration
	if err := s.store.DB().WithContext(ctx).Create(&record).Error; err != nil {
		s.log.Warn("could not record ai usage", "runId", runID, "error", err.Error())
		return
	}
	// 月度汇总供账单与平台用量接口读取;单条用量记录仍是唯一事实来源。
	if s.usageRollup != nil {
		if rollupErr := s.usageRollup.AddTenantUsage(ctx, tenantID, occurredAt, usage.InputTokens, usage.OutputTokens); rollupErr != nil {
			s.log.Warn("could not roll up tenant usage", "tenantId", tenantID, "error", rollupErr.Error())
		}
	}
}

// toolDateRange reads the optional from/to arguments and defaults to the last
// seven days so the assistant always answers over a bounded window.
func toolDateRange(arguments map[string]any) (string, string) {
	from, _ := arguments["from"].(string)
	to, _ := arguments["to"].(string)
	now := time.Now().UTC()
	if to == "" {
		to = now.Format("2006-01-02")
	}
	if from == "" {
		from = now.AddDate(0, 0, -6).Format("2006-01-02")
	}
	return from, to
}

// performanceReviewArg 解析工具参数里的 reviewId 并读取评价。
//
// 生成类工具只读取评价数据做结构化整理,不写入任何业务数据。
func (s *Service) performanceReviewArg(ctx context.Context, call ToolCall) (performance.ReviewView, error) {
	if s.performance == nil {
		return performance.ReviewView{}, apperr.DependencyUnavailable
	}
	raw, _ := call.Arguments["reviewId"].(string)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		// 未指定评价时取最近一条本人评价,便于员工直接使用。
		reviews, err := s.performance.ListReviews(ctx, 0, 0, "", true)
		if err != nil {
			return performance.ReviewView{}, err
		}
		if len(reviews) == 0 {
			return performance.ReviewView{}, apperr.NotFound
		}
		recordContextSources(ctx, "performance.review", reviews[0].ReviewID)
		return reviews[0], nil
	}
	reviewID, decodeErr := ids.Decode(ids.PerfReview, trimmed)
	if decodeErr != nil {
		return performance.ReviewView{}, apperr.Validation(apperr.FieldError{Field: "reviewId", Code: "INVALID_ID", Message: "评价标识格式不正确。"})
	}
	review, err := s.performance.GetReview(ctx, reviewID)
	if err != nil {
		return performance.ReviewView{}, err
	}
	recordContextSources(ctx, "performance.review", review.ReviewID)
	return review, nil
}

// candidateMatch 对比候选人简历解析结果与招聘需求要求,输出技能/经验匹配
// 情况与证据(REC-005)。
//
// 只做基于既有文本的结构化比对,不预测录用结果,也不输出对个人的
// 主观评价;无法判断时明确说明缺少依据。
func (s *Service) candidateMatch(ctx context.Context, call ToolCall) (string, []CitationView, error) {
	if s.recruitment == nil {
		return "", nil, apperr.DependencyUnavailable
	}
	candidateRaw, _ := call.Arguments["candidateId"].(string)
	requisitionRaw, _ := call.Arguments["requisitionId"].(string)
	candidateID, decodeErr := ids.Decode(ids.Candidate, strings.TrimSpace(candidateRaw))
	if decodeErr != nil {
		return "", nil, apperr.Validation(apperr.FieldError{Field: "candidateId", Code: "INVALID_ID", Message: "候选人标识格式不正确。"})
	}
	requisitionID, decodeErr := ids.Decode(ids.Requisition, strings.TrimSpace(requisitionRaw))
	if decodeErr != nil {
		return "", nil, apperr.Validation(apperr.FieldError{Field: "requisitionId", Code: "INVALID_ID", Message: "招聘需求标识格式不正确。"})
	}
	candidate, err := s.recruitment.GetCandidate(ctx, candidateID)
	if err != nil {
		return "", nil, err
	}
	recordContextSources(ctx, "recruitment.candidate", candidate.CandidateID)
	requisition, err := s.recruitment.GetRequisition(ctx, requisitionID)
	if err != nil {
		return "", nil, err
	}
	recordContextSources(ctx, "recruitment.requisition", requisition.RequisitionID)
	documents, err := s.recruitment.ListCandidateDocuments(ctx, candidateID)
	if err != nil {
		return "", nil, err
	}
	for _, document := range documents {
		recordContextSources(ctx, "recruitment.candidate_document", document.DocumentID)
	}
	resumeText := ""
	for _, document := range documents {
		parses, parseErr := s.recruitment.ListResumeParses(ctx, mustDecodeDocumentID(document.DocumentID))
		if parseErr != nil {
			continue
		}
		for _, parsed := range parses {
			recordContextSources(ctx, "recruitment.resume_parse", parsed.ParseID)
			if strings.TrimSpace(parsed.ParsedData) != "" {
				resumeText = parsed.ParsedData
				break
			}
		}
		if resumeText != "" {
			break
		}
	}
	title := candidate.FullName
	if title == "" {
		title = candidate.CandidateNo
	}
	if resumeText == "" {
		return fmt.Sprintf("候选人 %s 暂无已解析的简历内容，无法给出技能与经验匹配结论。请先上传简历并完成解析后再分析。", title), nil, nil
	}
	requirements := strings.TrimSpace(requisition.Requirements)
	if requirements == "" {
		return fmt.Sprintf("招聘需求 %s 未填写任职要求，缺少比对依据，无法给出匹配结论。", requisition.RequisitionNo), nil, nil
	}
	keywords := keywordTokens(requirements)
	loweredResume := strings.ToLower(resumeText)
	matched := make([]string, 0, len(keywords))
	missing := make([]string, 0, len(keywords))
	for _, keyword := range keywords {
		if strings.Contains(loweredResume, strings.ToLower(keyword)) {
			matched = append(matched, keyword)
		} else {
			missing = append(missing, keyword)
		}
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "候选人 %s 与招聘需求 %s(%s)的人岗匹配分析：", title, requisition.RequisitionNo, requisition.DepartmentName)
	builder.WriteString("\n\n技能与经验匹配：")
	if len(matched) == 0 {
		builder.WriteString("\n- 在简历中未找到与需求关键词直接对应的描述。")
	} else {
		fmt.Fprintf(&builder, "\n- 简历中出现需求中的 %d 项关键词：%s", len(matched), strings.Join(matched, "、"))
	}
	if len(missing) > 0 {
		fmt.Fprintf(&builder, "\n- 简历中未出现的关键词：%s", strings.Join(missing, "、"))
	}
	builder.WriteString("\n\n相关证据(引自简历解析结果)：")
	evidenceShown := 0
	for _, keyword := range matched {
		if evidenceShown >= 5 {
			break
		}
		if index := strings.Index(loweredResume, strings.ToLower(keyword)); index >= 0 {
			start := index - 30
			if start < 0 {
				start = 0
			}
			end := index + len(keyword) + 30
			if end > len(resumeText) {
				end = len(resumeText)
			}
			fmt.Fprintf(&builder, "\n- …%s…", strings.TrimSpace(resumeText[start:end]))
			evidenceShown++
		}
	}
	if evidenceShown == 0 {
		builder.WriteString("\n- 暂无可引用的证据片段。")
	}
	builder.WriteString("\n\n说明：以上为基于简历文本与需求关键词的辅助比对，不代表录用结论；关键词缺失也可能源于简历表述差异，需人工复核。")
	return builder.String(), nil, nil
}

// keywordTokens extracts comparable tokens from requirement text.
func keywordTokens(requirements string) []string {
	separators := []string{"\n", "，", ",", "、", "；", ";", "。", " ", "\t", "/", "|"}
	tokens := []string{requirements}
	for _, separator := range separators {
		next := make([]string, 0, len(tokens)*2)
		for _, token := range tokens {
			for _, part := range strings.Split(token, separator) {
				trimmed := strings.TrimSpace(part)
				if len([]rune(trimmed)) >= 2 && len([]rune(trimmed)) <= 24 {
					next = append(next, trimmed)
				}
			}
		}
		if len(next) > 0 {
			tokens = next
		}
	}
	seen := map[string]struct{}{}
	unique := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		unique = append(unique, token)
		if len(unique) >= 12 {
			break
		}
	}
	return unique
}

// mustDecodeDocumentID decodes a candidate document identifier, returning 0 when
// the value is not a valid identifier.
func mustDecodeDocumentID(raw string) uint64 {
	decoded, err := ids.Decode(ids.CandidateDocument, raw)
	if err != nil {
		return 0
	}
	return decoded
}

// payrollSlips loads the caller's payslips, newest first (PAY-005).
func (s *Service) payrollSlips(ctx context.Context) ([]payroll.PayslipView, error) {
	if s.payroll == nil {
		return nil, apperr.DependencyUnavailable
	}
	slips, err := s.payroll.ListPayslips(ctx)
	if err != nil {
		return nil, err
	}
	return slips, nil
}

func recordPayslipSources(ctx context.Context, slips []payroll.PayslipView) {
	for _, slip := range slips {
		recordContextSources(ctx, "payroll.payslip", slip.PayslipID)
	}
}

// interviewArg resolves the interview referenced by the tool call.
func (s *Service) interviewArg(ctx context.Context, call ToolCall) (recruitment.InterviewView, error) {
	if s.recruitment == nil {
		return recruitment.InterviewView{}, apperr.DependencyUnavailable
	}
	raw, _ := call.Arguments["interviewId"].(string)
	interviewID, decodeErr := ids.Decode(ids.Interview, strings.TrimSpace(raw))
	if decodeErr != nil {
		return recruitment.InterviewView{}, apperr.Validation(apperr.FieldError{Field: "interviewId", Code: "INVALID_ID", Message: "面试标识格式不正确。"})
	}
	return s.recruitment.GetInterview(ctx, interviewID)
}

// checkRunQuota rejects a new run when the tenant already used this month's
// plan limit. Reporting-only usage (billing invoices) is not enough: without
// this gate an over-quota tenant keeps consuming model budget.
func (s *Service) checkRunQuota(ctx context.Context, tenantID uint64) error {
	if s.planLimit == nil {
		return nil
	}
	limit, enforced := s.planLimit.AIRunLimit(ctx)
	if !enforced || limit == 0 {
		return nil
	}
	now := s.now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	used, err := s.store.CountRunsSince(ctx, tenantID, monthStart)
	if err != nil {
		return apperr.From(err)
	}
	if used >= limit {
		return apperr.New(http.StatusTooManyRequests, "AI_QUOTA_EXCEEDED", "AI quota exceeded",
			"本月 AI 助手调用次数已达套餐上限，请升级套餐或联系管理员。")
	}
	return nil
}
