package iam

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/guard"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
)

// Handlers exposes IAM use cases over REST.
type Handlers struct {
	service *Service
}

// NewHandlers builds REST handlers for the IAM service.
func NewHandlers(service *Service) (*Handlers, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("IAM service is required")
	}
	return &Handlers{service: service}, nil
}

// Service exposes the underlying IAM service.
func (h *Handlers) Service() *Service { return h.service }

func (h *Handlers) require(w http.ResponseWriter, r *http.Request, code string) bool {
	if err := h.service.Authorize(r.Context(), code); err != nil {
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
	raw := httpx.PathParam(r, param)
	value, err := ids.Decode(prefix, raw)
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound)
		return 0, false
	}
	return value, true
}

// ---------------------------------------------------------------- public

type registerRequest struct {
	TenantName       string `json:"tenantName"`
	OwnerName        string `json:"ownerName"`
	Phone            string `json:"phone"`
	Password         string `json:"password"`
	VerificationCode string `json:"verificationCode"`
	Timezone         string `json:"timezone"`
	Locale           string `json:"locale"`
}

// Register handles POST /v1/tenant-registrations.
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[registerRequest](w, r)
	if !ok {
		return
	}
	response, err := h.service.Register(r.Context(), RegisterInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, response)
}

type phoneVerificationRequest struct {
	Phone   string `json:"phone"`
	Purpose string `json:"purpose"`
}

// RequestPhoneVerification handles POST /v1/session/phone-verifications.
func (h *Handlers) RequestPhoneVerification(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[phoneVerificationRequest](w, r)
	if !ok {
		return
	}
	if err := h.service.RequestPhoneVerification(r.Context(), body.Phone, body.Purpose); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

type loginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

// Login handles POST /v1/session/login.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[loginRequest](w, r)
	if !ok {
		return
	}
	response, err := h.service.Login(r.Context(), LoginInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// Refresh handles POST /v1/session/refresh.
func (h *Handlers) Refresh(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[refreshRequest](w, r)
	if !ok {
		return
	}
	response, err := h.service.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

// Logout handles POST /v1/session/logout.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeBody[refreshRequest](w, r)
	if !ok {
		return
	}
	if err := h.service.Logout(r.Context(), body.RefreshToken); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- authenticated

// Session handles GET /v1/session and rechecks the token's live membership or platform role.
func (h *Handlers) Session(w http.ResponseWriter, r *http.Request) {
	principal, ok := guard.PrincipalFrom(r.Context())
	if !ok || principal.UserID == 0 {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	if principal.Platform {
		response, err := h.service.SessionForPlatform(r.Context(), principal.UserID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, response)
		return
	}
	if principal.MembershipID != 0 && principal.TenantID != 0 {
		verified, err := h.service.ValidateMembership(r.Context(), auth.AccessClaims{
			Kind:         auth.AccessToken,
			UserID:       principal.UserID,
			MembershipID: principal.MembershipID,
			TenantID:     principal.TenantID,
		})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		response, sessionErr := h.service.Session(tenant.WithContext(r.Context(), verified))
		if sessionErr != nil {
			httpx.WriteError(w, r, sessionErr)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, response)
		return
	}
	response, err := h.service.SessionForUser(r.Context(), principal.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

func userPrincipal(r *http.Request) (uint64, bool) {
	principal, ok := guard.PrincipalFrom(r.Context())
	if !ok || principal.UserID == 0 {
		return 0, false
	}
	return principal.UserID, true
}

type switchTenantRequest struct {
	TenantID string `json:"tenantId"`
}

// SwitchTenant handles POST /v1/session/tenant.
func (h *Handlers) SwitchTenant(w http.ResponseWriter, r *http.Request) {
	userID, ok := userPrincipal(r)
	if !ok {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	body, ok := decodeBody[switchTenantRequest](w, r)
	if !ok {
		return
	}
	tenantID, err := ids.Decode(ids.Tenant, body.TenantID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "tenantId", Code: "INVALID_ID", Message: "企业标识格式不正确。"}))
		return
	}
	response, err := h.service.SwitchTenant(r.Context(), userID, tenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

type emailVerificationRequest struct {
	Email string `json:"email"`
}

// RequestEmailVerification handles POST /v1/session/email-verifications.
func (h *Handlers) RequestEmailVerification(w http.ResponseWriter, r *http.Request) {
	userID, ok := userPrincipal(r)
	if !ok {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	body, ok := decodeBody[emailVerificationRequest](w, r)
	if !ok {
		return
	}
	if err := h.service.RequestEmailVerification(r.Context(), userID, body.Email); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

type confirmEmailVerificationRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

// ConfirmEmailVerification handles POST /v1/session/email-verifications:confirm.
func (h *Handlers) ConfirmEmailVerification(w http.ResponseWriter, r *http.Request) {
	userID, ok := userPrincipal(r)
	if !ok {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	body, ok := decodeBody[confirmEmailVerificationRequest](w, r)
	if !ok {
		return
	}
	if err := h.service.ConfirmEmailVerification(r.Context(), userID, body.Email, body.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type acceptInvitationRequest struct {
	TenantID string `json:"tenantId"`
	Token    string `json:"token"`
}

// AcceptInvitation handles POST /v1/invitations/{invitationId}:accept.
func (h *Handlers) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	userID, ok := userPrincipal(r)
	if !ok {
		httpx.WriteError(w, r, apperr.AuthenticationRequired)
		return
	}
	invitationID, ok := pathID(w, r, "invitationId", ids.Invitation)
	if !ok {
		return
	}
	body, ok := decodeBody[acceptInvitationRequest](w, r)
	if !ok {
		return
	}
	tenantID, err := ids.Decode(ids.Tenant, body.TenantID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "tenantId", Code: "INVALID_ID", Message: "企业标识格式不正确。"}))
		return
	}
	response, err := h.service.AcceptInvitation(r.Context(), userID, AcceptInvitationInput{TenantID: tenantID, InvitationID: invitationID, Token: body.Token})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

// ---------------------------------------------------------------- tenant members and roles

// ListMemberships handles GET /v1/tenants/{tenantId}/memberships.
func (h *Handlers) ListMemberships(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.member.read") {
		return
	}
	pageSize, cursor, err := httpx.PageParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, nextCursor, err := h.service.ListMembers(r.Context(), pageSize, cursor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(items, pageSize, next))
}

type createInvitationRequest struct {
	Email      string `json:"email"`
	RoleID     string `json:"roleId"`
	EmployeeID string `json:"employeeId"`
}

// CreateInvitation handles POST /v1/tenants/{tenantId}/invitations.
func (h *Handlers) CreateInvitation(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.member.write") {
		return
	}
	body, ok := decodeBody[createInvitationRequest](w, r)
	if !ok {
		return
	}
	roleID, err := ids.Decode(ids.Role, body.RoleID)
	if err != nil {
		httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "roleId", Code: "INVALID_ID", Message: "角色标识格式不正确。"}))
		return
	}
	employeeID := uint64(0)
	if strings.TrimSpace(body.EmployeeID) != "" {
		employeeID, err = ids.Decode(ids.Employee, body.EmployeeID)
		if err != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "employeeId", Code: "INVALID_ID", Message: "员工标识格式不正确。"}))
			return
		}
	}
	view, err := h.service.CreateInvitation(r.Context(), CreateInvitationInput{Email: body.Email, RoleID: roleID, EmployeeID: employeeID})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// ListPermissions handles GET /v1/tenants/{tenantId}/permissions.
func (h *Handlers) ListPermissions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.read") {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": h.service.ListPermissionDefinitions()})
}

// ListRoles handles GET /v1/tenants/{tenantId}/roles.
func (h *Handlers) ListRoles(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.read") {
		return
	}
	roles, err := h.service.ListRoles(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": roles})
}

type createRoleRequest struct {
	Code            string           `json:"code"`
	Name            string           `json:"name"`
	PermissionCodes []string         `json:"permissionCodes"`
	DataScopes      []dataScopeInput `json:"dataScopes"`
}

type dataScopeInput struct {
	ResourceCode string `json:"resourceCode"`
	ScopeType    string `json:"scopeType"`
	ScopeConfig  any    `json:"scopeConfig"`
}

func toDataScopeInputs(inputs []dataScopeInput) ([]DataScopeInput, error) {
	result := make([]DataScopeInput, 0, len(inputs))
	for _, input := range inputs {
		scope := DataScopeInput{ResourceCode: input.ResourceCode, ScopeType: input.ScopeType}
		if input.ScopeConfig != nil {
			encoded, err := jsonMarshal(input.ScopeConfig)
			if err != nil {
				return nil, apperr.Validation(apperr.FieldError{Field: "dataScopes", Code: "INVALID_CONFIG", Message: "数据范围配置必须是 JSON 对象。"})
			}
			scope.ScopeConfig = encoded
		}
		result = append(result, scope)
	}
	return result, nil
}

// CreateRole handles POST /v1/tenants/{tenantId}/roles.
func (h *Handlers) CreateRole(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.write") {
		return
	}
	body, ok := decodeBody[createRoleRequest](w, r)
	if !ok {
		return
	}
	scopes, err := toDataScopeInputs(body.DataScopes)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	view, err := h.service.CreateRole(r.Context(), RoleInput{Code: body.Code, Name: body.Name, PermissionCodes: body.PermissionCodes, DataScopes: scopes})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

// GetRole handles GET /v1/tenants/{tenantId}/roles/{roleId}.
func (h *Handlers) GetRole(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.read") {
		return
	}
	roleID, ok := pathID(w, r, "roleId", ids.Role)
	if !ok {
		return
	}
	view, err := h.service.GetRole(r.Context(), roleID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateRoleRequest struct {
	Name string `json:"name"`
}

// UpdateRole handles PATCH /v1/tenants/{tenantId}/roles/{roleId}.
func (h *Handlers) UpdateRole(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.write") {
		return
	}
	roleID, ok := pathID(w, r, "roleId", ids.Role)
	if !ok {
		return
	}
	body, ok := decodeBody[updateRoleRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateRole(r.Context(), roleID, body.Name)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type setRolePermissionsRequest struct {
	PermissionCodes []string `json:"permissionCodes"`
}

// SetRolePermissions handles PUT /v1/tenants/{tenantId}/roles/{roleId}/permissions.
func (h *Handlers) SetRolePermissions(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.write") {
		return
	}
	roleID, ok := pathID(w, r, "roleId", ids.Role)
	if !ok {
		return
	}
	body, ok := decodeBody[setRolePermissionsRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.SetRolePermissions(r.Context(), roleID, body.PermissionCodes)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type setRoleDataScopesRequest struct {
	DataScopes []dataScopeInput `json:"dataScopes"`
}

// SetRoleDataScopes handles PUT /v1/tenants/{tenantId}/roles/{roleId}/data-scopes.
func (h *Handlers) SetRoleDataScopes(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.role.write") {
		return
	}
	roleID, ok := pathID(w, r, "roleId", ids.Role)
	if !ok {
		return
	}
	body, ok := decodeBody[setRoleDataScopesRequest](w, r)
	if !ok {
		return
	}
	scopes, err := toDataScopeInputs(body.DataScopes)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	view, err := h.service.SetRoleDataScopes(r.Context(), roleID, scopes)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type setMembershipRolesRequest struct {
	RoleIDs []string `json:"roleIds"`
}

// SetMembershipRoles handles PUT /v1/tenants/{tenantId}/memberships/{membershipId}/roles.
func (h *Handlers) SetMembershipRoles(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.member.write") {
		return
	}
	membershipID, ok := pathID(w, r, "membershipId", ids.Membership)
	if !ok {
		return
	}
	body, ok := decodeBody[setMembershipRolesRequest](w, r)
	if !ok {
		return
	}
	roleIDs := make([]uint64, 0, len(body.RoleIDs))
	for _, raw := range body.RoleIDs {
		roleID, err := ids.Decode(ids.Role, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.Validation(apperr.FieldError{Field: "roleIds", Code: "INVALID_ID", Message: "角色标识格式不正确。"}))
			return
		}
		roleIDs = append(roleIDs, roleID)
	}
	if err := h.service.SetMembershipRoles(r.Context(), membershipID, roleIDs); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- settings

// GetSettings handles GET /v1/tenants/{tenantId}/settings.
func (h *Handlers) GetSettings(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.settings.read") {
		return
	}
	view, err := h.service.GetSettings(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateSettingsRequest struct {
	Name       string `json:"name"`
	Timezone   string `json:"timezone"`
	Locale     string `json:"locale"`
	DateFormat string `json:"dateFormat"`
}

// UpdateSettings handles PATCH /v1/tenants/{tenantId}/settings.
func (h *Handlers) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.settings.write") {
		return
	}
	body, ok := decodeBody[updateSettingsRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateSettings(r.Context(), UpdateSettingsInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// GetAISettings handles GET /v1/tenants/{tenantId}/settings/ai.
func (h *Handlers) GetAISettings(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.ai_config.read") {
		return
	}
	view, err := h.service.GetAISettings(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

type updateAISettingsRequest struct {
	ModelConfigID         string          `json:"modelConfigId"`
	AllowedDataCategories []string        `json:"allowedDataCategories"`
	Features              map[string]bool `json:"features"`
}

// UpdateAISettings handles PATCH /v1/tenants/{tenantId}/settings/ai.
func (h *Handlers) UpdateAISettings(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.ai_config.write") {
		return
	}
	body, ok := decodeBody[updateAISettingsRequest](w, r)
	if !ok {
		return
	}
	view, err := h.service.UpdateAISettings(r.Context(), UpdateAISettingsInput(body))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- audit

// ListAuditEvents handles GET /v1/tenants/{tenantId}/audit/events.
func (h *Handlers) ListAuditEvents(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, "tenant.audit.read") {
		return
	}
	query := r.URL.Query()
	filter := AuditFilter{
		ActionCode: query.Get("actionCode"),
		Outcome:    query.Get("outcome"),
		Category:   query.Get("category"),
		Cursor:     query.Get("cursor"),
	}
	if raw := query.Get("from"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("from 需为 RFC 3339 时间。"))
			return
		}
		filter.From = &parsed
	}
	if raw := query.Get("to"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("to 需为 RFC 3339 时间。"))
			return
		}
		filter.To = &parsed
	}
	if raw := query.Get("actorMembershipId"); raw != "" {
		decoded, err := ids.Decode(ids.Membership, raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.BadRequest.WithDetail("actorMembershipId 格式不正确。"))
			return
		}
		filter.ActorMembershipID = decoded
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		httpx.WriteError(w, r, apperr.BadRequest.WithDetail("from 不能晚于 to。"))
		return
	}
	pageSize, cursor, err := httpx.PageParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	filter.Limit = pageSize
	if filter.Cursor == "" {
		filter.Cursor = cursor
	}
	items, nextCursor, err := h.service.ListAuditEvents(r.Context(), filter)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(items, pageSize, next))
}

// ---------------------------------------------------------------- platform

// ListPlatformTenants handles GET /v1/platform/tenants.
func (h *Handlers) ListPlatformTenants(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformCapability(w, r, permission.PlatformTenantRead) {
		return
	}
	pageSize, cursor, err := httpx.PageParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, nextCursor, err := h.service.ListPlatformTenants(r.Context(), pageSize, cursor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.NewList(items, pageSize, next))
}

// GetPlatformTenant handles GET /v1/platform/tenants/{tenantId}.
func (h *Handlers) GetPlatformTenant(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformCapability(w, r, permission.PlatformTenantRead) {
		return
	}
	tenantID, ok := pathID(w, r, "tenantId", ids.Tenant)
	if !ok {
		return
	}
	view, err := h.service.GetPlatformTenant(r.Context(), tenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// GetPlatformTenantUsage handles GET /v1/platform/tenants/{tenantId}/usage.
func (h *Handlers) GetPlatformTenantUsage(w http.ResponseWriter, r *http.Request) {
	if !h.requirePlatformCapability(w, r, permission.PlatformUsageRead) {
		return
	}
	tenantID, ok := pathID(w, r, "tenantId", ids.Tenant)
	if !ok {
		return
	}
	view, err := h.service.GetPlatformTenantUsage(r.Context(), tenantID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

func (h *Handlers) requirePlatformCapability(w http.ResponseWriter, r *http.Request, code permission.Code) bool {
	principal, ok := guard.PrincipalFrom(r.Context())
	if !ok || !principal.Platform {
		httpx.WriteError(w, r, apperr.PermissionDenied)
		return false
	}
	codes, _, err := h.service.store.PlatformCapabilities(r.Context(), principal.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	if !slices.Contains(codes, string(code)) {
		httpx.WriteError(w, r, apperr.PermissionDenied)
		return false
	}
	return true
}

func jsonMarshal(value any) (types.JSON, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return types.JSON(encoded), nil
}
