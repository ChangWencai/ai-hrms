// Package iam owns SaaS tenants, global users, tenant memberships, roles,
// permission grants, invitations, tenant settings and subscription records.
package iam

import (
	"time"

	"example.com/aihr/hrms/internal/platform/types"
)

// Status values shared by IAM records.
const (
	StatusActive    = "active"
	StatusInvited   = "invited"
	StatusSuspended = "suspended"
	StatusRevoked   = "revoked"
	StatusPending   = "pending"
	StatusAccepted  = "accepted"
	StatusExpired   = "expired"
	StatusTrial     = "trial"
	StatusCancelled = "cancelled"
)

// Auth provider codes.
const (
	ProviderPhone = "phone"
	ProviderEmail = "email"
)

// Tenant is a SaaS customer workspace.
type Tenant struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code      string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_tenants_code"`
	Name      string    `gorm:"column:name;size:255;not null"`
	Status    string    `gorm:"column:status;size:24;not null;default:active"`
	Timezone  string    `gorm:"column:timezone;size:64;not null"`
	Locale    string    `gorm:"column:locale;size:16;not null"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Tenant) TableName() string { return "tenants" }

// TenantSetting stores a tenant-scoped JSON setting.
type TenantSetting struct {
	TenantID              uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_tenant_settings_key,priority:1"`
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	SettingKey            string     `gorm:"column:setting_key;size:96;not null;uniqueIndex:uq_tenant_settings_key,priority:2"`
	SettingValueJSON      types.JSON `gorm:"column:setting_value_json;type:text"`
	UpdatedByMembershipID *uint64    `gorm:"column:updated_by_membership_id"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (TenantSetting) TableName() string { return "tenant_settings" }

// SaasPlan is a platform package definition.
type SaasPlan struct {
	ID           uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code         string     `gorm:"column:code;size:64;not null;uniqueIndex:uq_saas_plans_code"`
	Name         string     `gorm:"column:name;size:128;not null"`
	Status       string     `gorm:"column:status;size:24;not null;default:active"`
	LimitsJSON   types.JSON `gorm:"column:limits_json;type:text"`
	FeaturesJSON types.JSON `gorm:"column:features_json;type:text"`
	CreatedAt    time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (SaasPlan) TableName() string { return "saas_plans" }

// TenantSubscription is a tenant subscription period.
type TenantSubscription struct {
	TenantID                uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                      uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	PlanID                  uint64     `gorm:"column:plan_id;not null"`
	Status                  string     `gorm:"column:status;size:24;not null"`
	StartsAt                time.Time  `gorm:"column:starts_at;not null"`
	EndsAt                  *time.Time `gorm:"column:ends_at"`
	BillingPeriod           string     `gorm:"column:billing_period;size:24;not null"`
	ExternalSubscriptionRef *string    `gorm:"column:external_subscription_ref;size:128"`
	CreatedAt               time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt               time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (TenantSubscription) TableName() string { return "tenant_subscriptions" }

// User is a global login identity that can join multiple tenants.
type User struct {
	ID          uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	DisplayName string     `gorm:"column:display_name;size:128;not null"`
	Status      string     `gorm:"column:status;size:24;not null;default:active"`
	LastLoginAt *time.Time `gorm:"column:last_login_at"`
	CreatedAt   time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (User) TableName() string { return "users" }

// AuthIdentity is a login credential bound to a global user.
type AuthIdentity struct {
	ID                    uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	UserID                uint64     `gorm:"column:user_id;not null"`
	ProviderCode          string     `gorm:"column:provider_code;size:48;not null;uniqueIndex:uq_auth_provider_subject,priority:1"`
	ProviderSubjectHash   []byte     `gorm:"column:provider_subject_hash;type:binary(32);not null;uniqueIndex:uq_auth_provider_subject,priority:2"`
	SubjectHintCiphertext []byte     `gorm:"column:subject_hint_ciphertext;type:varbinary(512)"`
	SecretHash            *string    `gorm:"column:secret_hash;size:255"`
	VerifiedAt            *time.Time `gorm:"column:verified_at"`
	Status                string     `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt             time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (AuthIdentity) TableName() string { return "auth_identities" }

// TenantMembership links a global user to a tenant.
type TenantMembership struct {
	TenantID    uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_membership_user,priority:1;uniqueIndex:uq_membership_code,priority:1;uniqueIndex:uq_membership_employee,priority:1"`
	ID          uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	UserID      uint64     `gorm:"column:user_id;not null;uniqueIndex:uq_membership_user,priority:2"`
	EmployeeID  *uint64    `gorm:"column:employee_id;uniqueIndex:uq_membership_employee,priority:2"`
	MemberCode  *string    `gorm:"column:member_code;size:64;uniqueIndex:uq_membership_code,priority:2"`
	DisplayName string     `gorm:"column:display_name;size:128;not null"`
	Status      string     `gorm:"column:status;size:24;not null;default:invited"`
	JoinedAt    *time.Time `gorm:"column:joined_at"`
	CreatedAt   time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (TenantMembership) TableName() string { return "tenant_memberships" }

// TenantInvitation is a one-time invitation bound to an email address.
type TenantInvitation struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_tenant_invitation_token,priority:1"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmployeeID             *uint64    `gorm:"column:employee_id"`
	EmailLookupHash        []byte     `gorm:"column:email_lookup_hash;type:binary(32);not null"`
	EmailDisplayCiphertext []byte     `gorm:"column:email_display_ciphertext;type:varbinary(512);not null"`
	RoleID                 *uint64    `gorm:"column:role_id"`
	InvitedByMembershipID  uint64     `gorm:"column:invited_by_membership_id;not null"`
	TokenHash              []byte     `gorm:"column:token_hash;type:binary(32);not null;uniqueIndex:uq_tenant_invitation_token,priority:2"`
	Status                 string     `gorm:"column:status;size:24;not null;default:pending"`
	ExpiresAt              time.Time  `gorm:"column:expires_at;not null"`
	AcceptedAt             *time.Time `gorm:"column:accepted_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (TenantInvitation) TableName() string { return "tenant_invitations" }

// Role is a tenant-defined role.
type Role struct {
	TenantID  uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_roles_code,priority:1"`
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code      string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_roles_code,priority:2"`
	Name      string    `gorm:"column:name;size:128;not null"`
	IsSystem  bool      `gorm:"column:is_system;not null;default:false"`
	Status    string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Role) TableName() string { return "roles" }

// Permission is a platform-published permission definition.
type Permission struct {
	ID           uint64  `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code         string  `gorm:"column:code;size:128;not null;uniqueIndex:uq_permissions_code"`
	ResourceCode string  `gorm:"column:resource_code;size:96;not null"`
	ActionCode   string  `gorm:"column:action_code;size:48;not null"`
	Description  *string `gorm:"column:description;size:255"`
}

// TableName binds the model to the baseline table.
func (Permission) TableName() string { return "permissions" }

// RolePermission grants a permission to a role.
type RolePermission struct {
	TenantID     uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	RoleID       uint64    `gorm:"column:role_id;primaryKey;autoIncrement:false"`
	PermissionID uint64    `gorm:"column:permission_id;primaryKey;autoIncrement:false"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (RolePermission) TableName() string { return "role_permissions" }

// MembershipRole assigns a role to a membership.
type MembershipRole struct {
	TenantID     uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	MembershipID uint64    `gorm:"column:membership_id;primaryKey;autoIncrement:false"`
	RoleID       uint64    `gorm:"column:role_id;primaryKey;autoIncrement:false"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (MembershipRole) TableName() string { return "membership_roles" }

// DataScopeRule bounds a role's row-level data access.
type DataScopeRule struct {
	TenantID        uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_data_scope_role_resource,priority:1"`
	ID              uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	RoleID          uint64     `gorm:"column:role_id;not null;uniqueIndex:uq_data_scope_role_resource,priority:2"`
	ResourceCode    string     `gorm:"column:resource_code;size:96;not null;uniqueIndex:uq_data_scope_role_resource,priority:3"`
	ScopeType       string     `gorm:"column:scope_type;size:32;not null"`
	ScopeConfigJSON types.JSON `gorm:"column:scope_config_json;type:text"`
	CreatedAt       time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (DataScopeRule) TableName() string { return "data_scope_rules" }

// TenantUsageMonthly is a monthly tenant usage rollup.
type TenantUsageMonthly struct {
	TenantID        uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_tenant_usage_period,priority:1"`
	ID              uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	PeriodStart     time.Time `gorm:"column:period_start;type:date;not null;uniqueIndex:uq_tenant_usage_period,priority:2"`
	ActiveEmployees int64     `gorm:"column:active_employees;not null;default:0"`
	AIInputTokens   int64     `gorm:"column:ai_input_tokens;not null;default:0"`
	AIOutputTokens  int64     `gorm:"column:ai_output_tokens;not null;default:0"`
	AIRuns          int64     `gorm:"column:ai_runs;not null;default:0"`
	ParsedDocuments int64     `gorm:"column:parsed_documents;not null;default:0"`
	FileBytes       int64     `gorm:"column:file_bytes;not null;default:0"`
	CreatedAt       time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt       time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (TenantUsageMonthly) TableName() string { return "tenant_usage_monthly" }

// PlatformRole is a SaaS operator role.
type PlatformRole struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	Code      string    `gorm:"column:code;size:64;not null;uniqueIndex:uq_platform_roles_code"`
	Name      string    `gorm:"column:name;size:128;not null"`
	Status    string    `gorm:"column:status;size:24;not null;default:active"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (PlatformRole) TableName() string { return "platform_roles" }

// PlatformRolePermission grants a permission to a platform role.
type PlatformRolePermission struct {
	RoleID       uint64    `gorm:"column:role_id;primaryKey;autoIncrement:false"`
	PermissionID uint64    `gorm:"column:permission_id;primaryKey;autoIncrement:false"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (PlatformRolePermission) TableName() string { return "platform_role_permissions" }

// PlatformUserRole assigns a platform role to a global user.
type PlatformUserRole struct {
	UserID    uint64    `gorm:"column:user_id;primaryKey;autoIncrement:false"`
	RoleID    uint64    `gorm:"column:role_id;primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (PlatformUserRole) TableName() string { return "platform_user_roles" }

// Models returns the IAM models for the embedded development schema.
func Models() []any {
	return []any{
		&Tenant{}, &TenantSetting{}, &SaasPlan{}, &TenantSubscription{},
		&User{}, &AuthIdentity{}, &TenantMembership{}, &TenantInvitation{},
		&Role{}, &Permission{}, &RolePermission{}, &MembershipRole{}, &DataScopeRule{},
		&PlatformRole{}, &PlatformRolePermission{}, &PlatformUserRole{}, &TenantUsageMonthly{},
	}
}
