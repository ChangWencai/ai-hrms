package org

import (
	"net/http"
	"strconv"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
)

// Handlers exposes organization use cases over REST.
type Handlers struct {
	service    *Service
	authorizer authz.Authorizer
}

// NewHandlers builds organization REST handlers.
func NewHandlers(service *Service, authorizer authz.Authorizer) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("organization service is required")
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

func optionalID(raw, prefix string) (uint64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	return ids.Decode(prefix, raw)
}

// ---------------------------------------------------------------- legal entities

// ListLegalEntities handles GET /v1/tenants/{tenantId}/legal-entities.
func (h *Handlers) ListLegalEntities(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.legal_entity.read") {
		return
	}
	entities, err := h.service.ListLegalEntities(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": entities})
}

type createLegalEntityRequest struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	CountryCode string `json:"countryCode"`
}

// CreateLegalEntity handles POST /v1/tenants/{tenantId}/legal-entities.
func (h *Handlers) CreateLegalEntity(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.legal_entity.write") {
		return
	}
	body, ok := decodeBody[createLegalEntityRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateLegalEntity(r.Context(), CreateLegalEntityInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updateLegalEntityRequest struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	CountryCode string `json:"countryCode"`
}

// UpdateLegalEntity handles PATCH /v1/tenants/{tenantId}/legal-entities/{entityId}.
func (h *Handlers) UpdateLegalEntity(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.legal_entity.write") {
		return
	}
	entityID, ok := pathID(w, r, "entityId", ids.LegalEntity)
	if !ok {
		return
	}
	body, ok := decodeBody[updateLegalEntityRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateLegalEntity(r.Context(), entityID, UpdateLegalEntityInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- departments

// ListDepartments handles GET /v1/tenants/{tenantId}/departments.
func (h *Handlers) ListDepartments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.department.read") {
		return
	}
	departments, err := h.service.ListDepartments(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": departments})
}

type createDepartmentRequest struct {
	ParentID  string `json:"parentId"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	SortOrder *int   `json:"sortOrder"`
	ValidFrom string `json:"validFrom"`
}

// CreateDepartment handles POST /v1/tenants/{tenantId}/departments.
func (h *Handlers) CreateDepartment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.department.write") {
		return
	}
	body, ok := decodeBody[createDepartmentRequest](w, r)
	if !ok {
		return
	}
	parentID, err := optionalID(body.ParentID, ids.Department)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "parentId", Code: "INVALID_ID", Message: "上级部门标识格式不正确。"}))
		return
	}
	view, err := h.service.CreateDepartment(r.Context(), CreateDepartmentInput{
		ParentID: parentID, Code: body.Code, Name: body.Name, SortOrder: body.SortOrder, ValidFrom: body.ValidFrom,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updateDepartmentRequest struct {
	Name      string  `json:"name"`
	ParentID  *string `json:"parentId"`
	SortOrder *int    `json:"sortOrder"`
	Status    string  `json:"status"`
}

// UpdateDepartment handles PATCH /v1/tenants/{tenantId}/departments/{departmentId}.
func (h *Handlers) UpdateDepartment(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.department.write") {
		return
	}
	departmentID, ok := pathID(w, r, "departmentId", ids.Department)
	if !ok {
		return
	}
	version, present, err := httpx.IfMatch(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !present {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "If-Match", Code: "REQUIRED", Message: "更新部门必须携带 If-Match 版本。"}))
		return
	}
	body, ok := decodeBody[updateDepartmentRequest](w, r)
	if !ok {
		return
	}
	input := UpdateDepartmentInput{
		Name:            body.Name,
		SortOrder:       body.SortOrder,
		Status:          body.Status,
		ExpectedVersion: version,
	}
	if body.ParentID != nil {
		input.ParentIDSet = true
		if strings.TrimSpace(*body.ParentID) != "" {
			parentID, decodeErr := ids.Decode(ids.Department, strings.TrimSpace(*body.ParentID))
			if decodeErr != nil {
				httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "parentId", Code: "INVALID_ID", Message: "上级部门标识格式不正确。"}))
				return
			}
			input.ParentID = &parentID
		}
	}
	view, err := h.service.UpdateDepartment(r.Context(), departmentID, input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- job levels

// ListJobLevels handles GET /v1/tenants/{tenantId}/job-levels.
func (h *Handlers) ListJobLevels(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.job_level.read") {
		return
	}
	levels, err := h.service.ListJobLevels(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": levels})
}

type createJobLevelRequest struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	RankOrder *int   `json:"rankOrder"`
}

// CreateJobLevel handles POST /v1/tenants/{tenantId}/job-levels.
func (h *Handlers) CreateJobLevel(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.job_level.write") {
		return
	}
	body, ok := decodeBody[createJobLevelRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.CreateJobLevel(r.Context(), CreateJobLevelInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updateJobLevelRequest struct {
	Name      string `json:"name"`
	RankOrder *int   `json:"rankOrder"`
	Status    string `json:"status"`
}

// UpdateJobLevel handles PATCH /v1/tenants/{tenantId}/job-levels/{jobLevelId}.
func (h *Handlers) UpdateJobLevel(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.job_level.write") {
		return
	}
	levelID, ok := pathID(w, r, "jobLevelId", ids.JobLevel)
	if !ok {
		return
	}
	body, ok := decodeBody[updateJobLevelRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateJobLevel(r.Context(), levelID, UpdateJobLevelInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- positions

// ListPositions handles GET /v1/tenants/{tenantId}/positions.
func (h *Handlers) ListPositions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.position.read") {
		return
	}
	var departmentID *uint64
	if raw := r.URL.Query().Get("departmentId"); raw != "" {
		decoded, err := ids.Decode(ids.Department, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("departmentId 格式不正确。"))
			return
		}
		departmentID = &decoded
	}
	positions, err := h.service.ListPositions(r.Context(), departmentID, r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": positions})
}

type createPositionRequest struct {
	Code              string `json:"code"`
	Title             string `json:"title"`
	Description       string `json:"description"`
	DepartmentID      string `json:"departmentId"`
	DefaultJobLevelID string `json:"defaultJobLevelId"`
}

// CreatePosition handles POST /v1/tenants/{tenantId}/positions.
func (h *Handlers) CreatePosition(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.position.write") {
		return
	}
	body, ok := decodeBody[createPositionRequest](w, r)
	if !ok {
		return
	}
	departmentID, err := optionalID(body.DepartmentID, ids.Department)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
		return
	}
	levelID, err := optionalID(body.DefaultJobLevelID, ids.JobLevel)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "defaultJobLevelId", Code: "INVALID_ID", Message: "职级标识格式不正确。"}))
		return
	}
	view, err := h.service.CreatePosition(r.Context(), CreatePositionInput{
		Code: body.Code, Title: body.Title, Description: body.Description,
		DepartmentID: departmentID, DefaultJobLevelID: levelID,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

type updatePositionRequest struct {
	Title             string  `json:"title"`
	Description       *string `json:"description"`
	DepartmentID      *string `json:"departmentId"`
	DefaultJobLevelID *string `json:"defaultJobLevelId"`
	Status            string  `json:"status"`
}

// UpdatePosition handles PATCH /v1/tenants/{tenantId}/positions/{positionId}.
func (h *Handlers) UpdatePosition(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.position.write") {
		return
	}
	positionID, ok := pathID(w, r, "positionId", ids.Position)
	if !ok {
		return
	}
	version, present, err := httpx.IfMatch(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !present {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "If-Match", Code: "REQUIRED", Message: "更新岗位必须携带 If-Match 版本。"}))
		return
	}
	body, ok := decodeBody[updatePositionRequest](w, r)
	if !ok {
		return
	}
	input := UpdatePositionInput{
		Title:           body.Title,
		Description:     body.Description,
		Status:          body.Status,
		ExpectedVersion: version,
	}
	if body.DepartmentID != nil {
		input.DepartmentIDSet = true
		if strings.TrimSpace(*body.DepartmentID) != "" {
			departmentID, decodeErr := ids.Decode(ids.Department, strings.TrimSpace(*body.DepartmentID))
			if decodeErr != nil {
				httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INVALID_ID", Message: "部门标识格式不正确。"}))
				return
			}
			input.DepartmentID = &departmentID
		}
	}
	if body.DefaultJobLevelID != nil {
		input.JobLevelIDSet = true
		if strings.TrimSpace(*body.DefaultJobLevelID) != "" {
			levelID, decodeErr := ids.Decode(ids.JobLevel, strings.TrimSpace(*body.DefaultJobLevelID))
			if decodeErr != nil {
				httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "defaultJobLevelId", Code: "INVALID_ID", Message: "职级标识格式不正确。"}))
				return
			}
			input.DefaultJobLevelID = &levelID
		}
	}
	view, err := h.service.UpdatePosition(r.Context(), positionID, input)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetETag(w, view.Version)
	httpx.WriteJSON(w, http.StatusOK, view)
}

// Keep strconv referenced for query parsing helpers used by future filters.
var _ = strconv.Atoi

// DepartmentDetail handles GET /v1/tenants/{tenantId}/departments/{departmentId}.
func (h *Handlers) DepartmentDetail(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.department.read") {
		return
	}
	departmentID, ok := pathID(w, r, "departmentId", ids.Department)
	if !ok {
		return
	}
	view, err := h.service.DepartmentDetail(r.Context(), departmentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// PositionDetail handles GET /v1/tenants/{tenantId}/positions/{positionId}.
func (h *Handlers) PositionDetail(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "org.position.read") {
		return
	}
	positionID, ok := pathID(w, r, "positionId", ids.Position)
	if !ok {
		return
	}
	view, err := h.service.PositionDetail(r.Context(), positionID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}
