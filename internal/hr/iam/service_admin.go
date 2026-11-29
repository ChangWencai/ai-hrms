package iam

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

var roleCodePattern = regexp.MustCompile("^[a-z][a-z0-9_]{1,63}$")

// PermissionDefinitionView is one catalog entry.
type PermissionDefinitionView struct {
	Code             string `json:"code"`
	Resource         string `json:"resource"`
	Action           string `json:"action"`
	Description      string `json:"description"`
	TenantManageable bool   `json:"tenantManageable"`
}

// ListPermissionDefinitions returns the platform permission catalog.
func (s *Service) ListPermissionDefinitions() []PermissionDefinitionView {
	result := make([]PermissionDefinitionView, 0, len(permission.Catalog))
	for _, definition := range permission.Catalog {
		result = append(result, PermissionDefinitionView{
			Code:             string(definition.Code),
			Resource:         definition.Resource,
			Action:           definition.Action,
			Description:      definition.Description,
			TenantManageable: definition.TenantManage,
		})
	}
	return result
}

// DataScopeView is one data scope rule of a role.
type DataScopeView struct {
	ResourceCode string     `json:"resourceCode"`
	ScopeType    string     `json:"scopeType"`
	ScopeConfig  types.JSON `json:"scopeConfig"`
}

// RoleView is the public representation of a role.
type RoleView struct {
	ID          string          `json:"id"`
	Code        string          `json:"code"`
	Name        string          `json:"name"`
	IsSystem    bool            `json:"isSystem"`
	Status      string          `json:"status"`
	Permissions []string        `json:"permissions"`
	DataScopes  []DataScopeView `json:"dataScopes"`
}

// RoleInput creates a custom role.
type RoleInput struct {
	Code            string
	Name            string
	PermissionCodes []string
	DataScopes      []DataScopeInput
}

// DataScopeInput replaces one role data scope.
type DataScopeInput struct {
	ResourceCode string
	ScopeType    string
	ScopeConfig  types.JSON
}

func (s *Service) actorContext(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

// ListRoles returns tenant roles with their grants.
func (s *Service) ListRoles(ctx context.Context) ([]RoleView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.store.RolesForTenant(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	result := make([]RoleView, 0, len(roles))
	for _, role := range roles {
		view, viewErr := s.roleView(ctx, actor.TenantID, role)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

// GetRole returns one role view.
func (s *Service) GetRole(ctx context.Context, roleID uint64) (RoleView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return RoleView{}, err
	}
	role, err := s.store.RoleByID(ctx, actor.TenantID, roleID)
	if err != nil {
		return RoleView{}, err
	}
	return s.roleView(ctx, actor.TenantID, role)
}

func (s *Service) roleView(ctx context.Context, tenantID uint64, role Role) (RoleView, error) {
	codes, err := s.store.PermissionCodesForRole(ctx, tenantID, role.ID)
	if err != nil {
		return RoleView{}, err
	}
	rules, err := s.store.DataScopeRulesForRole(ctx, tenantID, role.ID)
	if err != nil {
		return RoleView{}, err
	}
	scopes := make([]DataScopeView, 0, len(rules))
	for _, rule := range rules {
		scopes = append(scopes, DataScopeView{ResourceCode: rule.ResourceCode, ScopeType: rule.ScopeType, ScopeConfig: rule.ScopeConfigJSON})
	}
	return RoleView{
		ID:          ids.Encode(ids.Role, role.ID),
		Code:        role.Code,
		Name:        role.Name,
		IsSystem:    role.IsSystem,
		Status:      role.Status,
		Permissions: codes,
		DataScopes:  scopes,
	}, nil
}

func (s *Service) resolvePermissionIDs(ctx context.Context, codes []string) ([]uint64, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	records, err := s.store.PermissionsByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]uint64, len(records))
	for _, record := range records {
		byCode[record.Code] = record.ID
	}
	result := make([]uint64, 0, len(codes))
	seen := map[string]struct{}{}
	for _, code := range codes {
		definition, ok := permission.Lookup(permission.Code(code))
		if !ok || !definition.TenantManage {
			return nil, apperr.Validation(apperr.FieldError{Field: "permissionCodes", Code: "UNKNOWN_PERMISSION", Message: "包含未知或不可授予的权限码。"})
		}
		if _, duplicate := seen[code]; duplicate {
			continue
		}
		seen[code] = struct{}{}
		permissionID, exists := byCode[code]
		if !exists {
			return nil, apperr.Validation(apperr.FieldError{Field: "permissionCodes", Code: "UNKNOWN_PERMISSION", Message: "权限目录尚未初始化。"})
		}
		result = append(result, permissionID)
	}
	return result, nil
}

// CreateRole creates a custom tenant role.
func (s *Service) CreateRole(ctx context.Context, input RoleInput) (RoleView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return RoleView{}, err
	}
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if !roleCodePattern.MatchString(code) {
		return RoleView{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "角色编码需以小写字母开头，仅含小写字母、数字和下划线。"})
	}
	if len([]rune(name)) < 1 || len([]rune(name)) > 60 {
		return RoleView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "LENGTH", Message: "角色名称长度需在 1 到 60 个字符之间。"})
	}
	permissionIDs, err := s.resolvePermissionIDs(ctx, input.PermissionCodes)
	if err != nil {
		return RoleView{}, err
	}
	scopes, err := s.validateScopes(input.DataScopes)
	if err != nil {
		return RoleView{}, err
	}
	roleID := uint64(0)
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		allocatedID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		roleID = allocatedID
		role := Role{TenantID: actor.TenantID, ID: roleID, Code: code, Name: name, IsSystem: false, Status: StatusActive}
		if createErr := s.store.CreateRole(tx, role); createErr != nil {
			return createErr
		}
		if grantErr := s.store.ReplaceRolePermissions(tx, actor.TenantID, roleID, permissionIDs); grantErr != nil {
			return grantErr
		}
		if scopeErr := s.store.ReplaceDataScopes(tx, actor.TenantID, roleID, scopes); scopeErr != nil {
			return scopeErr
		}
		if _, bumpErr := s.store.BumpPolicyVersion(tx, actor.TenantID, actor.MembershipID); bumpErr != nil {
			return bumpErr
		}
		return nil
	})
	if err != nil {
		if appError, ok := apperr.As(err); ok {
			return RoleView{}, appError
		}
		return RoleView{}, apperr.Internal
	}
	return s.GetRole(ctx, roleID)
}

// UpdateRole updates a role name.
func (s *Service) UpdateRole(ctx context.Context, roleID uint64, name string) (RoleView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return RoleView{}, err
	}
	role, err := s.store.RoleByID(ctx, actor.TenantID, roleID)
	if err != nil {
		return RoleView{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return RoleView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "REQUIRED", Message: "角色名称不能为空。"})
	}
	if len([]rune(name)) > 60 {
		return RoleView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "LENGTH", Message: "角色名称不能超过 60 个字符。"})
	}
	if err := s.store.UpdateRole(nil, actor.TenantID, role.ID, name, ""); err != nil {
		return RoleView{}, err
	}
	return s.GetRole(ctx, roleID)
}

// SetRolePermissions replaces a custom role's permission grants.
func (s *Service) SetRolePermissions(ctx context.Context, roleID uint64, codes []string) (RoleView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return RoleView{}, err
	}
	role, err := s.store.RoleByID(ctx, actor.TenantID, roleID)
	if err != nil {
		return RoleView{}, err
	}
	if role.IsSystem {
		return RoleView{}, apperr.PermissionDenied.WithDetail("系统角色的固定权限不可改写。")
	}
	permissionIDs, err := s.resolvePermissionIDs(ctx, codes)
	if err != nil {
		return RoleView{}, err
	}
	if err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if grantErr := s.store.ReplaceRolePermissions(tx, actor.TenantID, role.ID, permissionIDs); grantErr != nil {
			return grantErr
		}
		_, bumpErr := s.store.BumpPolicyVersion(tx, actor.TenantID, actor.MembershipID)
		return bumpErr
	}); err != nil {
		return RoleView{}, err
	}
	return s.GetRole(ctx, roleID)
}

// SetRoleDataScopes replaces a role's data scope rules.
func (s *Service) SetRoleDataScopes(ctx context.Context, roleID uint64, inputs []DataScopeInput) (RoleView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return RoleView{}, err
	}
	role, err := s.store.RoleByID(ctx, actor.TenantID, roleID)
	if err != nil {
		return RoleView{}, err
	}
	scopes, err := s.validateScopes(inputs)
	if err != nil {
		return RoleView{}, err
	}
	if err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if replaceErr := s.store.ReplaceDataScopes(tx, actor.TenantID, role.ID, scopes); replaceErr != nil {
			return replaceErr
		}
		_, bumpErr := s.store.BumpPolicyVersion(tx, actor.TenantID, actor.MembershipID)
		return bumpErr
	}); err != nil {
		return RoleView{}, err
	}
	return s.GetRole(ctx, roleID)
}

func (s *Service) validateScopes(inputs []DataScopeInput) ([]DataScopeRule, error) {
	result := make([]DataScopeRule, 0, len(inputs))
	seen := map[string]struct{}{}
	for _, input := range inputs {
		resourceCode := strings.TrimSpace(input.ResourceCode)
		if resourceCode == "" || len(resourceCode) > 96 {
			return nil, apperr.Validation(apperr.FieldError{Field: "dataScopes", Code: "INVALID_RESOURCE", Message: "数据范围资源码无效。"})
		}
		if _, duplicate := seen[resourceCode]; duplicate {
			return nil, apperr.Validation(apperr.FieldError{Field: "dataScopes", Code: "DUPLICATE_RESOURCE", Message: "同一资源只能配置一条数据范围。"})
		}
		seen[resourceCode] = struct{}{}
		switch permission.DataScope(input.ScopeType) {
		case permission.ScopeSelf, permission.ScopeDepartment, permission.ScopeOrganization, permission.ScopeTenant:
		default:
			return nil, apperr.Validation(apperr.FieldError{Field: "dataScopes", Code: "INVALID_SCOPE", Message: "数据范围类型仅支持 self、department、organization 或 tenant。"})
		}
		config := input.ScopeConfig
		if len(config) == 0 {
			config = types.JSON([]byte("{}"))
		}
		var decoded map[string]any
		if err := json.Unmarshal(config, &decoded); err != nil {
			return nil, apperr.Validation(apperr.FieldError{Field: "dataScopes", Code: "INVALID_CONFIG", Message: "数据范围配置必须是 JSON 对象。"})
		}
		result = append(result, DataScopeRule{ResourceCode: resourceCode, ScopeType: input.ScopeType, ScopeConfigJSON: config})
	}
	return result, nil
}

// SetMembershipRoles replaces the roles assigned to a membership.
func (s *Service) SetMembershipRoles(ctx context.Context, membershipID uint64, roleIDs []uint64) error {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return err
	}
	membership, err := s.store.MembershipByID(ctx, actor.TenantID, membershipID)
	if err != nil {
		return err
	}
	if len(roleIDs) == 0 {
		return apperr.Validation(apperr.FieldError{Field: "roleIds", Code: "REQUIRED", Message: "成员至少需要一个角色。"})
	}
	for _, roleID := range roleIDs {
		role, roleErr := s.store.RoleByID(ctx, actor.TenantID, roleID)
		if roleErr != nil {
			return roleErr
		}
		if role.Status != StatusActive {
			return apperr.Validation(apperr.FieldError{Field: "roleIds", Code: "INACTIVE_ROLE", Message: "不能分配已停用的角色。"})
		}
	}
	current, err := s.store.RoleIDsForMembership(ctx, actor.TenantID, membership.ID)
	if err != nil {
		return err
	}
	ownerRole, ownerErr := s.store.RoleByCode(ctx, actor.TenantID, "owner")
	if ownerErr == nil {
		hadOwner := containsID(current, ownerRole.ID)
		wantsOwner := containsID(roleIDs, ownerRole.ID)
		if hadOwner && !wantsOwner {
			owners, countErr := s.store.CountMembershipsWithRole(ctx, actor.TenantID, ownerRole.ID)
			if countErr != nil {
				return countErr
			}
			if owners <= 1 {
				return apperr.InvalidState.WithDetail("企业至少需要保留一名所有者。")
			}
		}
	}
	if err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if replaceErr := s.store.ReplaceMembershipRoles(tx, actor.TenantID, membership.ID, roleIDs); replaceErr != nil {
			return replaceErr
		}
		_, bumpErr := s.store.BumpPolicyVersion(tx, actor.TenantID, actor.MembershipID)
		return bumpErr
	}); err != nil {
		return err
	}
	return nil
}

func containsID(values []uint64, target uint64) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// MemberView is a tenant member with assigned role codes.
type MemberView struct {
	MembershipID string     `json:"membershipId"`
	UserID       string     `json:"userId"`
	EmployeeID   string     `json:"employeeId,omitempty"`
	DisplayName  string     `json:"displayName"`
	MemberCode   string     `json:"memberCode,omitempty"`
	Status       string     `json:"status"`
	JoinedAt     *time.Time `json:"joinedAt,omitempty"`
	Roles        []string   `json:"roles"`
}

// ListMembers returns a cursor page of tenant members.
func (s *Service) ListMembers(ctx context.Context, limit int, cursor string) ([]MemberView, string, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	beforeCreatedAt, beforeID, err := decodePageCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	records, err := s.store.MembershipsForTenant(ctx, actor.TenantID, limit+1, beforeCreatedAt, beforeID)
	if err != nil {
		return nil, "", err
	}
	nextCursor := ""
	if len(records) > limit {
		records = records[:limit]
		last := records[len(records)-1]
		nextCursor = encodePageCursor(last.CreatedAt, last.ID)
	}
	membershipIDs := make([]uint64, 0, len(records))
	for _, record := range records {
		membershipIDs = append(membershipIDs, record.ID)
	}
	roles, err := s.store.RolesForMemberships(ctx, actor.TenantID, membershipIDs)
	if err != nil {
		return nil, "", err
	}
	result := make([]MemberView, 0, len(records))
	for _, record := range records {
		view := MemberView{
			MembershipID: ids.Encode(ids.Membership, record.ID),
			UserID:       ids.Encode(ids.User, record.UserID),
			DisplayName:  record.DisplayName,
			Status:       record.Status,
			JoinedAt:     record.JoinedAt,
			Roles:        []string{},
		}
		if record.EmployeeID != nil {
			view.EmployeeID = ids.Encode(ids.Employee, *record.EmployeeID)
		}
		if record.MemberCode != nil {
			view.MemberCode = *record.MemberCode
		}
		for _, role := range roles[record.ID] {
			view.Roles = append(view.Roles, role.Code)
		}
		result = append(result, view)
	}
	return result, nextCursor, nil
}

func encodePageCursor(createdAt time.Time, id uint64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", createdAt.UnixNano(), id)))
}

func decodePageCursor(raw string) (*time.Time, uint64, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, 0, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	parts := strings.SplitN(string(payload), ":", 2)
	if len(parts) != 2 {
		return nil, 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	var nanos int64
	if _, scanErr := fmt.Sscanf(parts[0], "%d", &nanos); scanErr != nil {
		return nil, 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	var id uint64
	if _, scanErr := fmt.Sscanf(parts[1], "%d", &id); scanErr != nil {
		return nil, 0, apperr.BadRequest.WithDetail("分页游标格式不正确。")
	}
	at := time.Unix(0, nanos).UTC()
	return &at, id, nil
}

// ---------------------------------------------------------------- settings

// SettingsView is the tenant settings response.
type SettingsView struct {
	TenantID    string     `json:"tenantId"`
	Name        string     `json:"name"`
	Timezone    string     `json:"timezone"`
	Locale      string     `json:"locale"`
	DateFormat  string     `json:"dateFormat"`
	Status      string     `json:"status"`
	PlanCode    string     `json:"planCode,omitempty"`
	PlanName    string     `json:"planName,omitempty"`
	TrialEndsAt *time.Time `json:"trialEndsAt,omitempty"`
}

// GetSettings returns tenant profile settings.
func (s *Service) GetSettings(ctx context.Context) (SettingsView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	record, err := s.store.TenantByID(ctx, actor.TenantID)
	if err != nil {
		return SettingsView{}, err
	}
	dateFormat := "YYYY-MM-DD"
	if raw, settingErr := s.store.Setting(ctx, actor.TenantID, SettingDateFormat); settingErr == nil && len(raw) > 0 {
		var decoded string
		if json.Unmarshal(raw, &decoded) == nil && decoded != "" {
			dateFormat = decoded
		}
	}
	view := SettingsView{
		TenantID:   ids.Encode(ids.Tenant, record.ID),
		Name:       record.Name,
		Timezone:   record.Timezone,
		Locale:     record.Locale,
		DateFormat: dateFormat,
		Status:     record.Status,
	}
	if subscription, plan, subErr := s.store.Subscription(ctx, actor.TenantID); subErr == nil && subscription.ID != 0 {
		view.PlanCode = plan.Code
		view.PlanName = plan.Name
		view.TrialEndsAt = subscription.EndsAt
	}
	return view, nil
}

// UpdateSettingsInput updates editable tenant settings.
type UpdateSettingsInput struct {
	Name       string
	Timezone   string
	Locale     string
	DateFormat string
}

// UpdateSettings updates tenant profile settings.
func (s *Service) UpdateSettings(ctx context.Context, input UpdateSettingsInput) (SettingsView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	name := strings.TrimSpace(input.Name)
	timezone := strings.TrimSpace(input.Timezone)
	locale := strings.TrimSpace(input.Locale)
	dateFormat := strings.TrimSpace(input.DateFormat)
	if name != "" && (len([]rune(name)) < 2 || len([]rune(name)) > 120) {
		return SettingsView{}, apperr.Validation(apperr.FieldError{Field: "name", Code: "LENGTH", Message: "企业名称长度需在 2 到 120 个字符之间。"})
	}
	if timezone != "" {
		if _, err := time.LoadLocation(timezone); err != nil {
			return SettingsView{}, apperr.Validation(apperr.FieldError{Field: "timezone", Code: "INVALID_TIMEZONE", Message: "时区无效。"})
		}
	}
	if locale != "" {
		switch locale {
		case "zh-CN", "en-US":
		default:
			return SettingsView{}, apperr.Validation(apperr.FieldError{Field: "locale", Code: "INVALID_LOCALE", Message: "语言仅支持 zh-CN 或 en-US。"})
		}
	}
	if dateFormat != "" {
		switch dateFormat {
		case "YYYY-MM-DD", "YYYY/MM/DD", "DD/MM/YYYY", "MM/DD/YYYY":
		default:
			return SettingsView{}, apperr.Validation(apperr.FieldError{Field: "dateFormat", Code: "INVALID_FORMAT", Message: "日期格式不受支持。"})
		}
	}
	if err := s.store.UpdateTenantProfile(nil, actor.TenantID, name, timezone, locale); err != nil {
		return SettingsView{}, err
	}
	if dateFormat != "" {
		encoded, _ := json.Marshal(dateFormat)
		if err := s.store.PutSetting(nil, actor.TenantID, actor.MembershipID, SettingDateFormat, types.JSON(encoded)); err != nil {
			return SettingsView{}, err
		}
	}
	return s.GetSettings(ctx)
}

// AISettingsView is the tenant AI configuration.
type AISettingsView struct {
	ModelConfigID         string          `json:"modelConfigId"`
	AllowedDataCategories []string        `json:"allowedDataCategories"`
	Features              map[string]bool `json:"features"`
	PolicyVersion         string          `json:"policyVersion"`
}

type storedAIConfig struct {
	ModelConfigID         string          `json:"modelConfigId"`
	AllowedDataCategories []string        `json:"allowedDataCategories"`
	Features              map[string]bool `json:"features"`
}

// GetAISettings returns tenant AI configuration.
func (s *Service) GetAISettings(ctx context.Context) (AISettingsView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return AISettingsView{}, err
	}
	config := storedAIConfig{AllowedDataCategories: []string{}, Features: map[string]bool{}}
	raw, err := s.store.Setting(ctx, actor.TenantID, SettingAIConfig)
	if err != nil {
		return AISettingsView{}, err
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &config)
	}
	if config.AllowedDataCategories == nil {
		config.AllowedDataCategories = []string{}
	}
	if config.Features == nil {
		config.Features = map[string]bool{}
	}
	policyVersion, err := s.store.PolicyVersion(ctx, actor.TenantID)
	if err != nil {
		return AISettingsView{}, err
	}
	return AISettingsView{
		ModelConfigID:         config.ModelConfigID,
		AllowedDataCategories: config.AllowedDataCategories,
		Features:              config.Features,
		PolicyVersion:         policyVersion,
	}, nil
}

// UpdateAISettingsInput updates tenant AI configuration.
type UpdateAISettingsInput struct {
	ModelConfigID         string
	AllowedDataCategories []string
	Features              map[string]bool
}

// UpdateAISettings writes tenant AI configuration and bumps the policy version.
func (s *Service) UpdateAISettings(ctx context.Context, input UpdateAISettingsInput) (AISettingsView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return AISettingsView{}, err
	}
	allowed := []string{}
	seen := map[string]struct{}{}
	for _, category := range input.AllowedDataCategories {
		if _, ok := map[string]struct{}{"public": {}, "internal": {}, "confidential": {}}[category]; !ok {
			return AISettingsView{}, apperr.Validation(apperr.FieldError{Field: "allowedDataCategories", Code: "INVALID_CATEGORY", Message: "数据分类仅支持 public、internal 或 confidential。"})
		}
		if _, duplicate := seen[category]; duplicate {
			continue
		}
		seen[category] = struct{}{}
		allowed = append(allowed, category)
	}
	features := map[string]bool{}
	for key, value := range input.Features {
		if key == "" || len(key) > 64 {
			return AISettingsView{}, apperr.Validation(apperr.FieldError{Field: "features", Code: "INVALID_FEATURE", Message: "AI 功能开关名称无效。"})
		}
		features[key] = value
	}
	config := storedAIConfig{ModelConfigID: strings.TrimSpace(input.ModelConfigID), AllowedDataCategories: allowed, Features: features}
	payload, err := json.Marshal(config)
	if err != nil {
		return AISettingsView{}, apperr.Internal
	}
	if err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if putErr := s.store.PutSetting(tx, actor.TenantID, actor.MembershipID, SettingAIConfig, types.JSON(payload)); putErr != nil {
			return putErr
		}
		_, bumpErr := s.store.BumpPolicyVersion(tx, actor.TenantID, actor.MembershipID)
		return bumpErr
	}); err != nil {
		return AISettingsView{}, err
	}
	return s.GetAISettings(ctx)
}

// ---------------------------------------------------------------- invitations

// InvitationView is the public representation of an invitation.
type InvitationView struct {
	InvitationID string    `json:"invitationId"`
	Email        string    `json:"email"`
	RoleID       string    `json:"roleId"`
	EmployeeID   string    `json:"employeeId,omitempty"`
	Status       string    `json:"status"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// CreateInvitationInput creates a tenant invitation.
type CreateInvitationInput struct {
	Email      string
	RoleID     uint64
	EmployeeID uint64
}

// CreateInvitation creates an invitation and sends the one-time token by email.
func (s *Service) CreateInvitation(ctx context.Context, input CreateInvitationInput) (InvitationView, error) {
	actor, err := s.actorContext(ctx)
	if err != nil {
		return InvitationView{}, err
	}
	email := secrets.NormalizeEmail(input.Email)
	address, parseErr := mail.ParseAddress(email)
	if parseErr != nil || address.Address != email {
		return InvitationView{}, apperr.Validation(apperr.FieldError{Field: "email", Code: "INVALID_EMAIL", Message: "请输入有效的邮箱地址。"})
	}
	role, err := s.store.RoleByID(ctx, actor.TenantID, input.RoleID)
	if err != nil {
		return InvitationView{}, err
	}
	if role.Status != StatusActive || role.Code == "owner" {
		return InvitationView{}, apperr.Validation(apperr.FieldError{Field: "roleId", Code: "INVALID_ROLE", Message: "不能使用该角色创建邀请。"})
	}
	if input.EmployeeID != 0 && s.employees != nil {
		if verifyErr := s.employees.ValidateInvitableEmployee(ctx, actor.TenantID, input.EmployeeID, email); verifyErr != nil {
			return InvitationView{}, verifyErr
		}
	}
	token, tokenHashHex, err := auth.NewRefreshToken()
	if err != nil {
		return InvitationView{}, apperr.Internal
	}
	tokenHash, err := hex.DecodeString(tokenHashHex)
	if err != nil {
		return InvitationView{}, apperr.Internal
	}
	emailCipher, err := s.cipher.EncryptString(email)
	if err != nil {
		return InvitationView{}, apperr.Internal
	}
	tenantRecord, err := s.store.TenantByID(ctx, actor.TenantID)
	if err != nil {
		return InvitationView{}, err
	}
	expiresAt := s.now().UTC().Add(7 * 24 * time.Hour)
	var invitationID uint64
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		id, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		invitationID = id
		roleID := role.ID
		invitation := TenantInvitation{
			TenantID:               actor.TenantID,
			ID:                     id,
			EmailLookupHash:        s.cipher.LookupHash(email),
			EmailDisplayCiphertext: emailCipher,
			RoleID:                 &roleID,
			InvitedByMembershipID:  actor.MembershipID,
			TokenHash:              tokenHash,
			Status:                 StatusPending,
			ExpiresAt:              expiresAt,
		}
		if input.EmployeeID != 0 {
			employeeID := input.EmployeeID
			invitation.EmployeeID = &employeeID
		}
		return s.store.CreateInvitation(tx, invitation)
	})
	if err != nil {
		return InvitationView{}, err
	}
	publicInvitationID := ids.Encode(ids.Invitation, invitationID)
	if s.mailer != nil {
		message := InvitationMessage{
			TenantID: ids.Encode(ids.Tenant, actor.TenantID), TenantName: tenantRecord.Name,
			InvitationID: publicInvitationID, Email: email, Token: token, ExpiresAt: expiresAt,
		}
		if sendErr := s.mailer.SendInvitation(ctx, message); sendErr != nil {
			return InvitationView{}, apperr.DependencyUnavailable.WithDetail("邀请已创建，但邮件发送失败，可稍后重试。")
		}
	}
	view := InvitationView{
		InvitationID: publicInvitationID,
		Email:        email,
		RoleID:       ids.Encode(ids.Role, role.ID),
		Status:       StatusPending,
		ExpiresAt:    expiresAt,
	}
	if input.EmployeeID != 0 {
		view.EmployeeID = ids.Encode(ids.Employee, input.EmployeeID)
	}
	return view, nil
}

// AcceptInvitationInput accepts a pending invitation.
type AcceptInvitationInput struct {
	TenantID     uint64
	InvitationID uint64
	Token        string
}

// AcceptInvitation binds the current user to the inviting tenant.
func (s *Service) AcceptInvitation(ctx context.Context, userID uint64, input AcceptInvitationInput) (SessionResponse, error) {
	if userID == 0 || input.TenantID == 0 || input.InvitationID == 0 {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	invitation, err := s.store.InvitationByID(ctx, input.TenantID, input.InvitationID)
	if err != nil {
		return SessionResponse{}, err
	}
	if invitation.Status != StatusPending {
		return SessionResponse{}, apperr.InvalidState.WithDetail("邀请已处理或已失效。")
	}
	if !s.now().UTC().Before(invitation.ExpiresAt) {
		return SessionResponse{}, apperr.InvalidState.WithDetail("邀请已过期，请联系管理员重新发送。")
	}
	if input.Token == "" {
		return SessionResponse{}, apperr.Validation(apperr.FieldError{Field: "token", Code: "REQUIRED", Message: "邀请令牌不能为空。"})
	}
	providedHash := auth.HashToken(input.Token)
	if subtle.ConstantTimeCompare([]byte(providedHash), []byte(hex.EncodeToString(invitation.TokenHash))) != 1 {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("邀请令牌不正确。")
	}
	emailIdentity, err := s.store.IdentityByUserProvider(ctx, userID, ProviderEmail)
	if err != nil || emailIdentity.VerifiedAt == nil {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("请先验证受邀邮箱后再接受邀请。")
	}
	if !equalBytes(emailIdentity.ProviderSubjectHash, invitation.EmailLookupHash) {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("当前已验证邮箱与邀请邮箱不一致。")
	}
	if _, existingErr := s.store.MembershipByUser(ctx, input.TenantID, userID); existingErr == nil {
		return SessionResponse{}, apperr.InvalidState.WithDetail("当前账号已加入该企业。")
	}
	user, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	if invitation.EmployeeID != nil {
		count, countErr := s.store.MembershipsCountByEmployee(ctx, input.TenantID, *invitation.EmployeeID)
		if countErr != nil {
			return SessionResponse{}, countErr
		}
		if count > 0 {
			return SessionResponse{}, apperr.InvalidState.WithDetail("该员工档案已关联其他成员账号。")
		}
	}
	now := s.now().UTC()
	membershipID := uint64(0)
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		id, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		membershipID = id
		membership := TenantMembership{
			TenantID:    input.TenantID,
			ID:          id,
			UserID:      userID,
			DisplayName: user.DisplayName,
			Status:      StatusActive,
			JoinedAt:    &now,
		}
		if invitation.EmployeeID != nil {
			employeeID := *invitation.EmployeeID
			membership.EmployeeID = &employeeID
		}
		if createErr := s.store.CreateMembership(tx, membership); createErr != nil {
			return createErr
		}
		if invitation.RoleID != nil {
			if assignErr := s.store.ReplaceMembershipRoles(tx, input.TenantID, id, []uint64{*invitation.RoleID}); assignErr != nil {
				return assignErr
			}
		}
		if acceptErr := s.store.MarkInvitationAccepted(tx, input.TenantID, invitation.ID, now); acceptErr != nil {
			return acceptErr
		}
		if _, bumpErr := s.store.BumpPolicyVersion(tx, input.TenantID, membershipID); bumpErr != nil {
			return bumpErr
		}
		return nil
	})
	if err != nil {
		if appError, ok := apperr.As(err); ok {
			return SessionResponse{}, appError
		}
		return SessionResponse{}, apperr.Internal
	}
	s.recordAudit(ctx, input.TenantID, userID, membershipID, "tenant.invitation.accepted", "tenant_invitation", invitation.ID)
	membership, err := s.store.MembershipByID(ctx, input.TenantID, membershipID)
	if err != nil {
		return SessionResponse{}, err
	}
	return s.openSession(ctx, user, membership)
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	match := 0
	for i := range left {
		match |= int(left[i] ^ right[i])
	}
	return subtle.ConstantTimeByteEq(uint8(match), 0) == 1
}

// RequestEmailVerification issues a one-time code to verify and bind an email.
func (s *Service) RequestEmailVerification(ctx context.Context, userID uint64, email string) error {
	email = secrets.NormalizeEmail(email)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return apperr.Validation(apperr.FieldError{Field: "email", Code: "INVALID_EMAIL", Message: "请输入有效的邮箱地址。"})
	}
	code, err := randomDigits(6)
	if err != nil {
		return apperr.Internal
	}
	emailHash := s.cipher.LookupHash(email)
	key := verificationKey("email_binding", append(emailHash, []byte(fmt.Sprintf(":%d", userID))...))
	codeHash := hex.EncodeToString(s.cipher.LookupHash(code))
	if err := s.verifications.SaveCode(ctx, key, codeHash, s.security.VerificationCodeTTL); err != nil {
		return apperr.DependencyUnavailable
	}
	if s.mailer != nil {
		if sendErr := s.mailer.SendEmailVerificationCode(ctx, VerificationMessage{Email: email, Code: code, ExpiresAt: s.now().UTC().Add(s.security.VerificationCodeTTL)}); sendErr != nil {
			return apperr.DependencyUnavailable
		}
	}
	return nil
}

// ConfirmEmailVerification verifies the code and binds the email identity.
func (s *Service) ConfirmEmailVerification(ctx context.Context, userID uint64, email, code string) error {
	email = secrets.NormalizeEmail(email)
	if userID == 0 || code == "" {
		return apperr.Validation(apperr.FieldError{Field: "code", Code: "REQUIRED", Message: "验证码不能为空。"})
	}
	emailHash := s.cipher.LookupHash(email)
	key := verificationKey("email_binding", append(emailHash, []byte(fmt.Sprintf(":%d", userID))...))
	codeHash := hex.EncodeToString(s.cipher.LookupHash(strings.TrimSpace(code)))
	ok, err := s.verifications.ConsumeCode(ctx, key, codeHash)
	if err != nil {
		return apperr.DependencyUnavailable
	}
	if !ok {
		return apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Message: "验证码不正确或已过期。"})
	}
	existing, err := s.store.IdentityByProviderSubject(ctx, ProviderEmail, emailHash)
	if err == nil {
		if existing.UserID != userID {
			return apperr.New(409, "EMAIL_ALREADY_BOUND", "Email already bound", "该邮箱已绑定其他账号。")
		}
		if markErr := s.store.MarkIdentityVerified(nil, existing.ID, s.now().UTC()); markErr != nil {
			return markErr
		}
		return nil
	}
	if !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		return err
	}
	hint, err := s.cipher.EncryptString(email)
	if err != nil {
		return apperr.Internal
	}
	now := s.now().UTC()
	identityID, err := s.store.NewID()
	if err != nil {
		return apperr.Internal
	}
	return s.store.CreateIdentity(nil, AuthIdentity{
		ID:                    identityID,
		UserID:                userID,
		ProviderCode:          ProviderEmail,
		ProviderSubjectHash:   emailHash,
		SubjectHintCiphertext: hint,
		VerifiedAt:            &now,
		Status:                StatusActive,
	})
}

// ---------------------------------------------------------------- audit

// AuditEventView is a sanitized audit row.
type AuditEventView struct {
	ID                string    `json:"id"`
	ActorType         string    `json:"actorType"`
	ActorMembershipID string    `json:"actorMembershipId,omitempty"`
	ActionCode        string    `json:"actionCode"`
	ResourceType      string    `json:"resourceType"`
	ResourceID        string    `json:"resourceId,omitempty"`
	Outcome           string    `json:"outcome"`
	Category          string    `json:"category"`
	RequestID         string    `json:"requestId,omitempty"`
	TraceID           string    `json:"traceId,omitempty"`
	OccurredAt        time.Time `json:"occurredAt"`
}

// AuditFilter narrows the audit query.
type AuditFilter struct {
	From              *time.Time
	To                *time.Time
	ActorMembershipID uint64
	ActionCode        string
	Outcome           string
	Category          string
	Cursor            string
	Limit             int
}

// ListAuditEvents returns a cursor page of sanitized audit events.
func (s *Service) ListAuditEvents(ctx context.Context, filter AuditFilter) ([]AuditEventView, string, error) {
	if s.audit == nil {
		return nil, "", apperr.DependencyUnavailable
	}
	beforeOccurredAt, beforeID, err := decodePageCursor(filter.Cursor)
	if err != nil {
		return nil, "", err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.audit.List(ctx, audit.ListFilter{
		From:              filter.From,
		To:                filter.To,
		ActorMembershipID: filter.ActorMembershipID,
		ActionCode:        filter.ActionCode,
		Outcome:           filter.Outcome,
		Category:          filter.Category,
		BeforeOccurredAt:  beforeOccurredAt,
		BeforeID:          beforeID,
		Limit:             limit + 1,
	})
	if err != nil {
		return nil, "", err
	}
	nextCursor := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = encodePageCursor(last.OccurredAt, last.ID)
	}
	result := make([]AuditEventView, 0, len(rows))
	for _, row := range rows {
		view := AuditEventView{
			ID:           ids.Encode(ids.AuditEvent, row.ID),
			ActorType:    row.ActorType,
			ActionCode:   row.ActionCode,
			ResourceType: row.ResourceType,
			Outcome:      row.Outcome,
			Category:     row.Category,
			RequestID:    row.RequestID,
			TraceID:      row.TraceID,
			OccurredAt:   row.OccurredAt,
		}
		if row.ActorMembershipID != 0 {
			view.ActorMembershipID = ids.Encode(ids.Membership, row.ActorMembershipID)
		}
		if row.ResourceID != 0 {
			view.ResourceID = ids.Encode(ids.Reference, row.ResourceID)
		}
		result = append(result, view)
	}
	return result, nextCursor, nil
}

// ---------------------------------------------------------------- platform

// PlatformTenantView is a tenant row in the platform console.
type PlatformTenantView struct {
	TenantID    string     `json:"tenantId"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Timezone    string     `json:"timezone"`
	PlanCode    string     `json:"planCode,omitempty"`
	PlanName    string     `json:"planName,omitempty"`
	MemberCount int64      `json:"memberCount"`
	TrialEndsAt *time.Time `json:"trialEndsAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// ListPlatformTenants lists tenants for platform operators.
func (s *Service) ListPlatformTenants(ctx context.Context, limit int, cursor string) ([]PlatformTenantView, string, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	beforeCreatedAt, beforeID, err := decodePageCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	records, err := s.store.ListTenants(ctx, limit+1, beforeCreatedAt, beforeID)
	if err != nil {
		return nil, "", err
	}
	nextCursor := ""
	if len(records) > limit {
		records = records[:limit]
		last := records[len(records)-1]
		nextCursor = encodePageCursor(last.CreatedAt, last.ID)
	}
	result := make([]PlatformTenantView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.platformTenantView(ctx, record)
		if viewErr != nil {
			return nil, "", viewErr
		}
		result = append(result, view)
	}
	return result, nextCursor, nil
}

// GetPlatformTenant returns one tenant for platform operators.
func (s *Service) GetPlatformTenant(ctx context.Context, tenantID uint64) (PlatformTenantView, error) {
	record, err := s.store.TenantByID(ctx, tenantID)
	if err != nil {
		return PlatformTenantView{}, err
	}
	return s.platformTenantView(ctx, record)
}

func (s *Service) platformTenantView(ctx context.Context, record Tenant) (PlatformTenantView, error) {
	count, err := s.store.MembershipCount(ctx, record.ID)
	if err != nil {
		return PlatformTenantView{}, err
	}
	view := PlatformTenantView{
		TenantID:    ids.Encode(ids.Tenant, record.ID),
		Code:        record.Code,
		Name:        record.Name,
		Status:      record.Status,
		Timezone:    record.Timezone,
		MemberCount: count,
		CreatedAt:   record.CreatedAt,
	}
	subscription, plan, err := s.store.Subscription(ctx, record.ID)
	if err != nil {
		return PlatformTenantView{}, err
	}
	if subscription.ID != 0 {
		view.PlanCode = plan.Code
		view.PlanName = plan.Name
		if subscription.Status == StatusTrial {
			view.TrialEndsAt = subscription.EndsAt
		}
	}
	return view, nil
}

// PlatformUsageView is the platform usage summary of a tenant.
type PlatformUsageView struct {
	TenantID        string `json:"tenantId"`
	MemberCount     int64  `json:"memberCount"`
	PeriodStart     string `json:"periodStart,omitempty"`
	ActiveEmployees int64  `json:"activeEmployees"`
	AIRuns          int64  `json:"aiRuns"`
	AIInputTokens   int64  `json:"aiInputTokens"`
	AIOutputTokens  int64  `json:"aiOutputTokens"`
	ParsedDocuments int64  `json:"parsedDocuments"`
	FileBytes       int64  `json:"fileBytes"`
}

// GetPlatformTenantUsage returns tenant usage counters.
func (s *Service) GetPlatformTenantUsage(ctx context.Context, tenantID uint64) (PlatformUsageView, error) {
	record, err := s.store.TenantByID(ctx, tenantID)
	if err != nil {
		return PlatformUsageView{}, err
	}
	count, err := s.store.MembershipCount(ctx, record.ID)
	if err != nil {
		return PlatformUsageView{}, err
	}
	view := PlatformUsageView{TenantID: ids.Encode(ids.Tenant, record.ID), MemberCount: count}
	usage, err := s.platformMonthlyUsage(ctx, record.ID)
	if err != nil {
		return PlatformUsageView{}, err
	}
	if usage != nil {
		view.PeriodStart = usage.PeriodStart.Format("2006-01-02")
		view.ActiveEmployees = usage.ActiveEmployees
		view.AIRuns = usage.AIRuns
		view.AIInputTokens = usage.AIInputTokens
		view.AIOutputTokens = usage.AIOutputTokens
		view.ParsedDocuments = usage.ParsedDocuments
		view.FileBytes = usage.FileBytes
	}
	return view, nil
}
