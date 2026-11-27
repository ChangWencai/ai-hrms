package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes AI runtime use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds AI REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("ai service is required")
	}
	return &Handlers{service: service, authorizer: authorizer}, nil
}

func (h *Handlers) require(w http.ResponseWriter, r *http.Request, code string) bool {
	if err := authz.Require(r.Context(), h.authorizer, code); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	return true
}

func decodeBody[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var body T
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return body, false
	}
	return body, true
}

func pathID(w http.ResponseWriter, r *http.Request, param, prefix string) (uint64, bool) {
	value, err := ids.Decode(prefix, httpx.PathParam(r, param))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return 0, false
	}
	return value, true
}

// ---------------------------------------------------------------- conversations

// ListConversations handles GET /v1/tenants/{tenantId}/ai/conversations.
func (h *Handlers) ListConversations(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	items, err := h.service.ListConversations(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createConversationRequest struct {
	Channel string `json:"channel"`
	Title   string `json:"title"`
}

// CreateConversation handles POST /v1/tenants/{tenantId}/ai/conversations.
func (h *Handlers) CreateConversation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	body, ok := decodeBody[createConversationRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateConversation(r.Context(), CreateConversationInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListMessages handles GET
// /v1/tenants/{tenantId}/ai/conversations/{conversationId}/messages.
func (h *Handlers) ListMessages(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	conversationID, ok := pathID(w, r, "conversationId", ids.Conversation)
	if !ok {
		return
	}
	items, err := h.service.ConversationMessages(r.Context(), conversationID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ---------------------------------------------------------------- runs

type createRunRequest struct {
	Message string `json:"message"`
	Options struct {
		ResponseLanguage string `json:"responseLanguage"`
	} `json:"options"`
}

// CreateRun handles POST
// /v1/tenants/{tenantId}/ai/conversations/{conversationId}/runs.
func (h *Handlers) CreateRun(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	conversationID, ok := pathID(w, r, "conversationId", ids.Conversation)
	if !ok {
		return
	}
	body, ok := decodeBody[createRunRequest](w, r)
	if !ok {
		return
	}
	result, err := h.service.CreateRun(r.Context(), CreateRunInput{
		ConversationID: conversationID,
		Message:        body.Message,
		Language:       body.Options.ResponseLanguage,
	}, strings.TrimSpace(r.Header.Get("Idempotency-Key")))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, result)
}

// ListRuns handles GET /v1/tenants/{tenantId}/ai/runs.
func (h *Handlers) ListRuns(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	items, err := h.service.ListRuns(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetRun handles GET /v1/tenants/{tenantId}/ai/runs/{runId}.
func (h *Handlers) GetRun(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	runID, ok := pathID(w, r, "runId", ids.Run)
	if !ok {
		return
	}
	view, err := h.service.GetRun(r.Context(), runID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type cancelRunRequest struct {
	ReasonCode string `json:"reasonCode"`
}

// CancelRun handles POST /v1/tenants/{tenantId}/ai/runs/{runId}/actions/cancel.
func (h *Handlers) CancelRun(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	runID, ok := pathID(w, r, "runId", ids.Run)
	if !ok {
		return
	}
	var body cancelRunRequest
	if r.ContentLength > 0 {
		decoded, decodedOK := decodeBody[cancelRunRequest](w, r)
		if !decodedOK {
			return
		}
		body = decoded
	}
	view, err := h.service.CancelRun(r.Context(), runID, body.ReasonCode)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type decideConfirmationRequest struct {
	Decision           string `json:"decision"`
	ConfirmationToken  string `json:"confirmationToken"`
	ExpectedActionHash string `json:"expectedActionHash"`
}

// DecideConfirmation handles POST
// /v1/tenants/{tenantId}/ai/runs/{runId}/confirmations/{requestId}/actions/decide.
func (h *Handlers) DecideConfirmation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	runID, ok := pathID(w, r, "runId", ids.Run)
	if !ok {
		return
	}
	requestID, ok := pathID(w, r, "requestId", ids.Approval)
	if !ok {
		return
	}
	body, ok := decodeBody[decideConfirmationRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.DecideConfirmation(r.Context(), runID, requestID, body.Decision, body.ConfirmationToken)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// RunEvents streams persisted run events as SSE with Last-Event-ID resume.
func (h *Handlers) RunEvents(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	runID, ok := pathID(w, r, "runId", ids.Run)
	if !ok {
		return
	}
	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		httpx.WriteError(w, r, apperr.Internal.WithDetail("当前连接不支持事件流。"))
		return
	}
	lastEventID := uint64(0)
	if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		if parsed, parseErr := strconv.ParseUint(raw, 10, 64); parseErr == nil {
			lastEventID = parsed
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	deadline := time.Now().Add(30 * time.Second)
	for {
		events, err := h.service.RunEvents(ctx, runID, lastEventID)
		if err != nil {
			writeSSEComment(w, flusher, "error")
			return
		}
		for _, event := range events {
			payload, payloadErr := h.service.EventPayload(event)
			if payloadErr != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.SequenceNo, event.EventType, payload)
			lastEventID = event.SequenceNo
		}
		if len(events) > 0 {
			flusher.Flush()
		}
		view, runErr := h.service.GetRun(ctx, runID)
		if runErr != nil {
			return
		}
		if isTerminalStatus(view.Status) {
			flusher.Flush()
			return
		}
		if time.Now().After(deadline) {
			writeSSEComment(w, flusher, "stream-timeout")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func writeSSEComment(w http.ResponseWriter, flusher http.Flusher, comment string) {
	_, _ = fmt.Fprintf(w, ": %s\n\n", comment)
	flusher.Flush()
}

func isTerminalStatus(status string) bool {
	switch status {
	case RunSucceeded, RunRejected, RunFailed, RunCancelled:
		return true
	default:
		return false
	}
}

// ---------------------------------------------------------------- memory

// ListMemory handles GET /v1/tenants/{tenantId}/ai/memory.
func (h *Handlers) ListMemory(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	items, err := h.service.ListMemory(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createMemoryRequest struct {
	MemoryType          string `json:"memoryType"`
	Content             string `json:"content"`
	RetentionPolicyCode string `json:"retentionPolicyCode"`
}

// CreateMemory handles POST /v1/tenants/{tenantId}/ai/memory.
func (h *Handlers) CreateMemory(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.memory.manage") {
		return
	}
	body, ok := decodeBody[createMemoryRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateMemory(r.Context(), CreateMemoryInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updateMemoryRequest struct {
	Content *string `json:"content"`
}

// UpdateMemory handles PATCH /v1/tenants/{tenantId}/ai/memory/{memoryId}.
func (h *Handlers) UpdateMemory(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.memory.manage") {
		return
	}
	memoryID, ok := pathID(w, r, "memoryId", ids.Memory)
	if !ok {
		return
	}
	body, ok := decodeBody[updateMemoryRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateMemory(r.Context(), memoryID, body.Content)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// DeleteMemory handles DELETE /v1/tenants/{tenantId}/ai/memory/{memoryId}.
func (h *Handlers) DeleteMemory(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.memory.manage") {
		return
	}
	memoryID, ok := pathID(w, r, "memoryId", ids.Memory)
	if !ok {
		return
	}
	if err := h.service.DeleteMemory(r.Context(), memoryID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var _ = json.RawMessage{}

type submitFeedbackRequest struct {
	Rating    int16  `json:"rating"`
	Comment   string `json:"comment"`
	MessageID string `json:"messageId"`
}

// SubmitFeedback handles POST /v1/tenants/{tenantId}/ai/conversations/{conversationId}/feedback.
func (h *Handlers) SubmitFeedback(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.use") {
		return
	}
	conversationID, ok := pathID(w, r, "conversationId", ids.Conversation)
	if !ok {
		return
	}
	var body submitFeedbackRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	messageID := uint64(0)
	if strings.TrimSpace(body.MessageID) != "" {
		decoded, err := ids.Decode(ids.Message, strings.TrimSpace(body.MessageID))
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("messageId 格式不正确。"))
			return
		}
		messageID = decoded
	}
	view, err := h.service.SubmitFeedback(r.Context(), SubmitFeedbackInput{
		ConversationID: conversationID, MessageID: messageID, Rating: body.Rating, Comment: body.Comment,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListGuardrails handles GET /v1/tenants/{tenantId}/ai/guardrails.
func (h *Handlers) ListGuardrails(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.audit.read") {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	events, err := h.service.ListGuardrailEvents(r.Context(), limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": events})
}

type recordEvaluationRequest struct {
	SuiteCode      string                         `json:"suiteCode"`
	DatasetVersion string                         `json:"datasetVersion"`
	ModelCode      string                         `json:"modelCode"`
	Cases          map[string]EvaluationCaseScore `json:"cases"`
}

// RecordEvaluation handles POST /v1/tenants/{tenantId}/ai/evaluations.
func (h *Handlers) RecordEvaluation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.evaluation.manage") {
		return
	}
	var body recordEvaluationRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	view, err := h.service.RecordEvaluation(r.Context(), body.SuiteCode, body.DatasetVersion, body.ModelCode, body.Cases)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListEvaluations handles GET /v1/tenants/{tenantId}/ai/evaluations.
func (h *Handlers) ListEvaluations(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.audit.read") {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	items, err := h.service.ListEvaluations(r.Context(), limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type runEvaluationRequest struct {
	SuiteCode      string                        `json:"suiteCode"`
	DatasetVersion string                        `json:"datasetVersion"`
	ModelCode      string                        `json:"modelCode"`
	Cases          map[string]EvaluationCaseSpec `json:"cases"`
}

// RunEvaluation plans every case and records the scored run.
func (h *Handlers) RunEvaluation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.evaluation.manage") {
		return
	}
	var body runEvaluationRequest
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	scores, err := h.service.EvaluateSuite(r.Context(), body.Cases)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	modelCode := body.ModelCode
	if modelCode == "" {
		modelCode = "mock-planner-v1"
	}
	view, err := h.service.RecordEvaluation(r.Context(), body.SuiteCode, body.DatasetVersion, modelCode, scores)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListToolInvocations handles GET /v1/tenants/{tenantId}/ai/tool-invocations.
func (h *Handlers) ListToolInvocations(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "ai.audit.read") {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	items, err := h.service.ListToolInvocations(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
