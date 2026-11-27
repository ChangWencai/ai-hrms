package workflow

import (
	"net/http"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// Handlers exposes workflow use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds workflow REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("workflow service is required")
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

func (h *Handlers) canReadAll(r *http.Request) bool {
	return authz.Require(r.Context(), h.authorizer, "workflow.instance.read") == nil
}

// ListTasks handles GET /v1/tenants/{tenantId}/workflows/tasks.
func (h *Handlers) ListTasks(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.task.read") {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = TaskPending
	}
	tasks, err := h.service.ListTasks(r.Context(), status, 200)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": tasks})
}

// GetInstance handles GET /v1/tenants/{tenantId}/workflows/instances/{instanceId}.
func (h *Handlers) GetInstance(w http.ResponseWriter, r *http.Request) {
	instanceID, err := ids.Decode(ids.WorkflowInst, httpx.PathParam(r, "instanceId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	view, err := h.service.GetInstance(r.Context(), instanceID, h.canReadAll(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ListTemplates handles GET /v1/tenants/{tenantId}/workflows/templates.
func (h *Handlers) ListTemplates(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.template.read") {
		return
	}
	templates, err := h.service.ListTemplates(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": templates})
}

type actRequest struct {
	ActionCode              string `json:"actionCode"`
	Comment                 string `json:"comment"`
	ExpectedTaskVersion     uint64 `json:"expectedTaskVersion"`
	ExpectedInstanceVersion uint64 `json:"expectedInstanceVersion"`
}

// ActOnTask handles POST /v1/tenants/{tenantId}/workflows/tasks/{taskId}/actions/act.
func (h *Handlers) ActOnTask(w http.ResponseWriter, r *http.Request) {
	// Acting on a task changes business state (approve/reject) and therefore needs
	// its own permission; reading the inbox must not imply the ability to approve.
	if !h.require(w, r, "workflow.task.act") {
		return
	}
	actor, err := tenant.FromContext(r.Context())
	if err != nil {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	taskID, err := ids.Decode(ids.WorkflowTask, httpx.PathParam(r, "taskId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	var body actRequest
	if decodeErr := httpx.DecodeJSON(r, &body); decodeErr != nil {
		httpx.WriteError(w, r, decodeErr)
		return
	}
	action := strings.TrimSpace(body.ActionCode)
	if action != ActionApprove && action != ActionReject {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "actionCode", Code: "INVALID_ACTION", Message: "actionCode 仅支持 approve 或 reject。"}))
		return
	}
	expectedTaskVersion := body.ExpectedTaskVersion
	expectedInstanceVersion := body.ExpectedInstanceVersion
	if expectedTaskVersion == 0 {
		if version, present, ifMatchErr := httpx.IfMatch(r); ifMatchErr == nil && present {
			expectedTaskVersion = version
		}
	}
	task, err := h.service.Act(r.Context(), ActRequest{
		TenantID:                actor.TenantID,
		TaskID:                  taskID,
		ActorMembershipID:       actor.MembershipID,
		Action:                  action,
		Comment:                 body.Comment,
		ExpectedTaskVersion:     expectedTaskVersion,
		ExpectedInstanceVersion: expectedInstanceVersion,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"taskId":     ids.Encode(ids.WorkflowTask, task.ID),
		"status":     task.Status,
		"version":    task.Version,
		"instanceId": ids.Encode(ids.WorkflowInst, task.WorkflowInstanceID),
	})
}

type retryRequest struct {
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
}

// RetryStart handles POST /v1/tenants/{tenantId}/workflows/instances/actions/retry-start.
func (h *Handlers) RetryStart(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.start.recover") {
		return
	}
	actor, err := tenant.FromContext(r.Context())
	if err != nil {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	var body retryRequest
	if decodeErr := httpx.DecodeJSON(r, &body); decodeErr != nil {
		httpx.WriteError(w, r, decodeErr)
		return
	}
	subjectID, err := ids.Decode(ids.Reference, strings.TrimSpace(body.SubjectID))
	if err != nil || strings.TrimSpace(body.SubjectType) == "" {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("subjectType 与 subjectId 均为必填。"))
		return
	}
	instance, err := h.service.RetryStart(r.Context(), actor.TenantID, strings.TrimSpace(body.SubjectType), subjectID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.service.RecordRecoveryAudit(r.Context(), actor.TenantID, actor.MembershipID, body.SubjectType, subjectID)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"instanceId": ids.Encode(ids.WorkflowInst, instance.ID),
		"status":     instance.Status,
	})
}

// ListInstanceActions handles
// GET /v1/tenants/{tenantId}/workflows/instances/{instanceId}/actions.
func (h *Handlers) ListInstanceActions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.task.read") {
		return
	}
	instanceID, err := ids.Decode(ids.WorkflowInst, httpx.PathParam(r, "instanceId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return
	}
	items, err := h.service.ListInstanceActions(r.Context(), instanceID, h.canReadAll(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

type configureTemplateNodeRequest struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	AssigneeType   string `json:"assigneeType"`
	PermissionCode string `json:"permissionCode"`
	MembershipID   string `json:"membershipId"`
	DueInHours     uint32 `json:"dueInHours"`
}

type configureTemplateRequest struct {
	Nodes []configureTemplateNodeRequest `json:"nodes"`
}

// GetTemplate handles GET /v1/tenants/{tenantId}/workflows/templates/{templateCode}.
func (h *Handlers) GetTemplate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.template.read") {
		return
	}
	view, err := h.service.WorkflowTemplateDetail(r.Context(), httpx.PathParam(r, "templateCode"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ConfigureTemplate handles
// PUT /v1/tenants/{tenantId}/workflows/templates/{templateCode}
// by publishing a new template version with the configured node assignees and order.
func (h *Handlers) ConfigureTemplate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "workflow.template.write") {
		return
	}
	var body configureTemplateRequest
	if decodeErr := httpx.DecodeJSON(r, &body); decodeErr != nil {
		httpx.WriteError(w, r, decodeErr)
		return
	}
	nodes := make([]ConfigureTemplateNodeInput, 0, len(body.Nodes))
	for _, node := range body.Nodes {
		nodes = append(nodes, ConfigureTemplateNodeInput(node))
	}
	view, err := h.service.ConfigureWorkflowTemplate(r.Context(), httpx.PathParam(r, "templateCode"), nodes)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}
