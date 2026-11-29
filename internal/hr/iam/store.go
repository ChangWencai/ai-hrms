package iam

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// Setting keys stored in tenant_settings.
const (
	SettingPolicyVersion = "policy_version"
	SettingDateFormat    = "date_format"
	SettingAIConfig      = "ai_config"
)

// DefaultPlanCode is the trial plan created for every new tenant.
const DefaultPlanCode = "trial"

// Store provides tenant-scoped persistence for the IAM domain.
type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
	now    func() time.Time
}

// NewStore builds an IAM store.
func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil {
		return nil, errors.New("IAM store requires a database")
	}
	if nextID == nil {
		return nil, errors.New("IAM store requires an ID generator")
	}
	return &Store{db: db, nextID: nextID, now: time.Now}, nil
}

func (s *Store) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return s.db
}

// NewID allocates an internal identifier.
func (s *Store) NewID() (uint64, error) {
	return s.nextID()
}

// Now returns the store clock.
func (s *Store) Now() time.Time {
	return s.now().UTC()
}

// Bootstrap inserts the platform permission catalog and the default plan.
func (s *Store) Bootstrap(ctx context.Context, defaultPlan string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, definition := range permission.Catalog {
			var existing Permission
			err := tx.Where("code = ?", string(definition.Code)).First(&existing).Error
			if err == nil {
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("could not read permission catalog")
			}
			id, idErr := s.nextID()
			if idErr != nil {
				return errors.New("could not allocate permission ID")
			}
			record := Permission{
				ID:           id,
				Code:         string(definition.Code),
				ResourceCode: definition.Resource,
				ActionCode:   definition.Action,
			}
			if definition.Description != "" {
				description := definition.Description
				record.Description = &description
			}
			if createErr := tx.Create(&record).Error; createErr != nil {
				if store.IsDuplicate(createErr) {
					continue
				}
				return errors.New("could not seed permission catalog")
			}
		}
		var planCount int64
		if err := tx.Model(&SaasPlan{}).Where("code = ?", DefaultPlanCode).Count(&planCount).Error; err != nil {
			return errors.New("could not read default plan")
		}
		if planCount == 0 {
			planID, idErr := s.nextID()
			if idErr != nil {
				return errors.New("could not allocate plan ID")
			}
			plan := SaasPlan{
				ID:           planID,
				Code:         DefaultPlanCode,
				Name:         "试用版",
				Status:       StatusActive,
				LimitsJSON:   types.JSON([]byte("{\"maxEmployees\":50,\"maxAdmins\":3,\"aiRunsPerMonth\":200,\"storageBytes\":1073741824}")),
				FeaturesJSON: types.JSON([]byte("{}")),
			}
			if err := tx.Create(&plan).Error; err != nil {
				return errors.New("could not seed default plan")
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------- tenants

// TenantByID loads a tenant.
func (s *Store) TenantByID(ctx context.Context, tenantID uint64) (Tenant, error) {
	var tenant Tenant
	if err := s.db.WithContext(ctx).Where("id = ?", tenantID).First(&tenant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Tenant{}, apperr.NotFound
		}
		return Tenant{}, errors.New("could not read tenant")
	}
	return tenant, nil
}

// CreateTenant inserts a tenant.
func (s *Store) CreateTenant(tx *gorm.DB, tenant Tenant) error {
	if err := s.conn(tx).Create(&tenant).Error; err != nil {
		return errors.New("could not create tenant")
	}
	return nil
}

// UpdateTenantProfile updates editable tenant profile fields.
func (s *Store) UpdateTenantProfile(tx *gorm.DB, tenantID uint64, name, timezone, locale string) error {
	updates := map[string]any{}
	if name != "" {
		updates["name"] = name
	}
	if timezone != "" {
		updates["timezone"] = timezone
	}
	if locale != "" {
		updates["locale"] = locale
	}
	if len(updates) == 0 {
		return nil
	}
	result := s.conn(tx).Model(&Tenant{}).Where("id = ?", tenantID).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update tenant profile")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// TenantCodeExists reports whether a tenant code is taken.
func (s *Store) TenantCodeExists(ctx context.Context, code string) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&Tenant{}).Where("code = ?", code).Count(&count).Error; err != nil {
		return false, errors.New("could not check tenant code")
	}
	return count > 0, nil
}

// Setting returns a raw tenant setting value.
func (s *Store) Setting(ctx context.Context, tenantID uint64, key string) (types.JSON, error) {
	var setting TenantSetting
	err := s.conn(nil).WithContext(ctx).
		Where("tenant_id = ? AND setting_key = ?", tenantID, key).
		First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("could not read tenant setting")
	}
	return setting.SettingValueJSON, nil
}

// PutSetting upserts a tenant setting.
func (s *Store) PutSetting(tx *gorm.DB, tenantID, membershipID uint64, key string, value types.JSON) error {
	conn := s.conn(tx)
	var existing TenantSetting
	err := conn.Where("tenant_id = ? AND setting_key = ?", tenantID, key).First(&existing).Error
	if err == nil {
		updates := map[string]any{"setting_value_json": value}
		if membershipID != 0 {
			updates["updated_by_membership_id"] = membershipID
		}
		if updateErr := conn.Model(&TenantSetting{}).
			Where("tenant_id = ? AND id = ?", tenantID, existing.ID).
			Updates(updates).Error; updateErr != nil {
			return errors.New("could not update tenant setting")
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New("could not read tenant setting")
	}
	id, idErr := s.nextID()
	if idErr != nil {
		return errors.New("could not allocate setting ID")
	}
	record := TenantSetting{TenantID: tenantID, ID: id, SettingKey: key, SettingValueJSON: value}
	if membershipID != 0 {
		record.UpdatedByMembershipID = &membershipID
	}
	if createErr := conn.Create(&record).Error; createErr != nil {
		return errors.New("could not create tenant setting")
	}
	return nil
}

// PolicyVersion returns the current tenant policy version.
func (s *Store) PolicyVersion(ctx context.Context, tenantID uint64) (string, error) {
	raw, err := s.Setting(ctx, tenantID, SettingPolicyVersion)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "0", nil
	}
	return strings.Trim(string(raw), "\""), nil
}

// BumpPolicyVersion increments the tenant policy version so cached capability
// snapshots and outstanding AI tool grants become stale.
func (s *Store) BumpPolicyVersion(tx *gorm.DB, tenantID, membershipID uint64) (string, error) {
	current, err := s.PolicyVersion(context.Background(), tenantID)
	if err != nil {
		return "", err
	}
	value, parseErr := strconv.Atoi(current)
	if parseErr != nil {
		value = 0
	}
	next := value + 1
	encoded := types.JSON([]byte(strconv.Itoa(next)))
	if err := s.PutSetting(tx, tenantID, membershipID, SettingPolicyVersion, encoded); err != nil {
		return "", err
	}
	return strconv.Itoa(next), nil
}

// ---------------------------------------------------------------- plans

// DefaultPlan loads the trial plan.
func (s *Store) DefaultPlan(ctx context.Context) (SaasPlan, error) {
	var plan SaasPlan
	if err := s.db.WithContext(ctx).Where("code = ?", DefaultPlanCode).First(&plan).Error; err != nil {
		return SaasPlan{}, errors.New("default plan is not provisioned")
	}
	return plan, nil
}

// CreateSubscription inserts a tenant subscription.
func (s *Store) CreateSubscription(tx *gorm.DB, subscription TenantSubscription) error {
	if err := s.conn(tx).Create(&subscription).Error; err != nil {
		return errors.New("could not create subscription")
	}
	return nil
}

// Subscription returns the tenant subscription with its plan.
func (s *Store) Subscription(ctx context.Context, tenantID uint64) (TenantSubscription, SaasPlan, error) {
	var subscription TenantSubscription
	err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("created_at DESC").First(&subscription).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantSubscription{}, SaasPlan{}, nil
	}
	if err != nil {
		return TenantSubscription{}, SaasPlan{}, errors.New("could not read subscription")
	}
	var plan SaasPlan
	if err := s.db.WithContext(ctx).Where("id = ?", subscription.PlanID).First(&plan).Error; err != nil {
		return TenantSubscription{}, SaasPlan{}, errors.New("could not read subscription plan")
	}
	return subscription, plan, nil
}

// ---------------------------------------------------------------- users

// CreateUser inserts a global user.
func (s *Store) CreateUser(tx *gorm.DB, user User) error {
	if err := s.conn(tx).Create(&user).Error; err != nil {
		return errors.New("could not create user")
	}
	return nil
}

// UserByID loads a global user.
func (s *Store) UserByID(ctx context.Context, userID uint64) (User, error) {
	var user User
	if err := s.db.WithContext(ctx).Where("id = ?", userID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return User{}, apperr.NotFound
		}
		return User{}, errors.New("could not read user")
	}
	return user, nil
}

// TouchLogin records a successful login time.
func (s *Store) TouchLogin(tx *gorm.DB, userID uint64, at time.Time) error {
	if err := s.conn(tx).Model(&User{}).Where("id = ?", userID).Update("last_login_at", at).Error; err != nil {
		return errors.New("could not update login time")
	}
	return nil
}

// ---------------------------------------------------------------- identities

// CreateIdentity inserts a login credential.
func (s *Store) CreateIdentity(tx *gorm.DB, identity AuthIdentity) error {
	if err := s.conn(tx).Create(&identity).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "IDENTITY_ALREADY_BOUND", "Identity already bound", "该登录标识已绑定其他账号。")
		}
		return errors.New("could not create login identity")
	}
	return nil
}

// IdentityByProviderSubject loads a credential by provider and lookup hash.
func (s *Store) IdentityByProviderSubject(ctx context.Context, provider string, subjectHash []byte) (AuthIdentity, error) {
	var identity AuthIdentity
	err := s.db.WithContext(ctx).
		Where("provider_code = ? AND provider_subject_hash = ?", provider, subjectHash).
		First(&identity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AuthIdentity{}, apperr.AuthenticationRequired.WithDetail("手机号或密码不正确。")
	}
	if err != nil {
		return AuthIdentity{}, errors.New("could not read login identity")
	}
	return identity, nil
}

// IdentityByUserProvider loads a user's credential for a provider.
func (s *Store) IdentityByUserProvider(ctx context.Context, userID uint64, provider string) (AuthIdentity, error) {
	var identity AuthIdentity
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND provider_code = ?", userID, provider).
		First(&identity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AuthIdentity{}, apperr.NotFound
	}
	if err != nil {
		return AuthIdentity{}, errors.New("could not read login identity")
	}
	return identity, nil
}

// MarkIdentityVerified marks an identity verified.
func (s *Store) MarkIdentityVerified(tx *gorm.DB, identityID uint64, at time.Time) error {
	if err := s.conn(tx).Model(&AuthIdentity{}).Where("id = ?", identityID).
		Updates(map[string]any{"verified_at": at, "status": StatusActive}).Error; err != nil {
		return errors.New("could not verify login identity")
	}
	return nil
}

// ---------------------------------------------------------------- memberships

// CreateMembership inserts a tenant membership.
func (s *Store) CreateMembership(tx *gorm.DB, membership TenantMembership) error {
	if err := s.conn(tx).Create(&membership).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "MEMBERSHIP_EXISTS", "Membership exists", "该用户或员工已加入当前企业。")
		}
		return errors.New("could not create membership")
	}
	return nil
}

// MembershipByID loads one membership.
func (s *Store) MembershipByID(ctx context.Context, tenantID, membershipID uint64) (TenantMembership, error) {
	var membership TenantMembership
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, membershipID).
		First(&membership).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantMembership{}, apperr.NotFound
	}
	if err != nil {
		return TenantMembership{}, errors.New("could not read membership")
	}
	return membership, nil
}

// MembershipByUser loads a user's membership in a tenant.
func (s *Store) MembershipByUser(ctx context.Context, tenantID, userID uint64) (TenantMembership, error) {
	var membership TenantMembership
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID).
		First(&membership).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantMembership{}, apperr.NotFound
	}
	if err != nil {
		return TenantMembership{}, errors.New("could not read membership")
	}
	return membership, nil
}

// MembershipByEmployee loads the membership bound to an employee.
func (s *Store) MembershipByEmployee(ctx context.Context, tenantID, employeeID uint64) (TenantMembership, error) {
	var membership TenantMembership
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND employee_id = ?", tenantID, employeeID).
		First(&membership).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantMembership{}, apperr.NotFound
	}
	if err != nil {
		return TenantMembership{}, errors.New("could not read membership")
	}
	return membership, nil
}

// MembershipView is a membership joined with its tenant.
type MembershipView struct {
	TenantMembership
	TenantName string
	TenantCode string
}

// MembershipsForUser lists every membership of a user.
func (s *Store) MembershipsForUser(ctx context.Context, userID uint64) ([]MembershipView, error) {
	var rows []MembershipView
	err := s.db.WithContext(ctx).
		Table("tenant_memberships AS m").
		Select("m.tenant_id, m.id, m.user_id, m.employee_id, m.member_code, m.display_name, m.status, m.joined_at, m.created_at, m.updated_at, t.name AS tenant_name, t.code AS tenant_code").
		Joins("JOIN tenants AS t ON t.id = m.tenant_id").
		Where("m.user_id = ?", userID).
		Order("m.created_at ASC, m.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, errors.New("could not read memberships")
	}
	return rows, nil
}

// MembershipsForTenant lists tenant memberships ordered by creation.
func (s *Store) MembershipsForTenant(ctx context.Context, tenantID uint64, limit int, beforeCreatedAt *time.Time, beforeID uint64) ([]TenantMembership, error) {
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if beforeCreatedAt != nil && beforeID != 0 {
		query = query.Where("(created_at < ?) OR (created_at = ? AND id < ?)", *beforeCreatedAt, *beforeCreatedAt, beforeID)
	}
	var rows []TenantMembership
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, errors.New("could not list memberships")
	}
	return rows, nil
}

// UpdateMembershipStatus updates membership status.
func (s *Store) UpdateMembershipStatus(tx *gorm.DB, tenantID, membershipID uint64, status string) error {
	result := s.conn(tx).Model(&TenantMembership{}).
		Where("tenant_id = ? AND id = ?", tenantID, membershipID).
		Update("status", status)
	if result.Error != nil {
		return errors.New("could not update membership status")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// UpdateMembershipProfile updates display name and employee link.
func (s *Store) UpdateMembershipProfile(tx *gorm.DB, tenantID, membershipID uint64, displayName string, employeeID *uint64) error {
	updates := map[string]any{}
	if displayName != "" {
		updates["display_name"] = displayName
	}
	if employeeID != nil {
		updates["employee_id"] = *employeeID
	}
	if len(updates) == 0 {
		return nil
	}
	result := s.conn(tx).Model(&TenantMembership{}).
		Where("tenant_id = ? AND id = ?", tenantID, membershipID).
		Updates(updates)
	if result.Error != nil {
		return errors.New("could not update membership")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// ActiveMembershipCount counts active memberships in a tenant.
func (s *Store) ActiveMembershipCount(ctx context.Context, tenantID uint64) (int64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&TenantMembership{}).
		Where("tenant_id = ? AND status = ?", tenantID, StatusActive).Count(&count).Error; err != nil {
		return 0, errors.New("could not count memberships")
	}
	return count, nil
}

// ---------------------------------------------------------------- roles

// CreateRole inserts a role.
func (s *Store) CreateRole(tx *gorm.DB, role Role) error {
	if err := s.conn(tx).Create(&role).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "ROLE_CODE_EXISTS", "Role code exists", "角色编码已存在。")
		}
		return errors.New("could not create role")
	}
	return nil
}

// RoleByID loads a role.
func (s *Store) RoleByID(ctx context.Context, tenantID, roleID uint64) (Role, error) {
	var role Role
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, roleID).First(&role).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Role{}, apperr.NotFound
	}
	if err != nil {
		return Role{}, errors.New("could not read role")
	}
	return role, nil
}

// RoleByCode loads a role by stable code.
func (s *Store) RoleByCode(ctx context.Context, tenantID uint64, code string) (Role, error) {
	var role Role
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND code = ?", tenantID, code).First(&role).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Role{}, apperr.NotFound
	}
	if err != nil {
		return Role{}, errors.New("could not read role")
	}
	return role, nil
}

// RolesForTenant lists tenant roles.
func (s *Store) RolesForTenant(ctx context.Context, tenantID uint64) ([]Role, error) {
	var roles []Role
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("is_system DESC, code ASC").Find(&roles).Error; err != nil {
		return nil, errors.New("could not list roles")
	}
	return roles, nil
}

// UpdateRole updates role name and status.
func (s *Store) UpdateRole(tx *gorm.DB, tenantID, roleID uint64, name, status string) error {
	updates := map[string]any{}
	if name != "" {
		updates["name"] = name
	}
	if status != "" {
		updates["status"] = status
	}
	if len(updates) == 0 {
		return nil
	}
	result := s.conn(tx).Model(&Role{}).Where("tenant_id = ? AND id = ?", tenantID, roleID).Updates(updates)
	if result.Error != nil {
		return errors.New("could not update role")
	}
	if result.RowsAffected == 0 {
		return apperr.NotFound
	}
	return nil
}

// PermissionByCode loads a catalog permission.
func (s *Store) PermissionByCode(ctx context.Context, code string) (Permission, error) {
	var record Permission
	if err := s.db.WithContext(ctx).Where("code = ?", code).First(&record).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Permission{}, apperr.NotFound
		}
		return Permission{}, errors.New("could not read permission")
	}
	return record, nil
}

// PermissionsByCodes loads catalog permissions for the given codes.
func (s *Store) PermissionsByCodes(ctx context.Context, codes []string) ([]Permission, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	var records []Permission
	if err := s.db.WithContext(ctx).Where("code IN ?", codes).Find(&records).Error; err != nil {
		return nil, errors.New("could not read permissions")
	}
	return records, nil
}

// ReplaceRolePermissions replaces a role's permission grants.
func (s *Store) ReplaceRolePermissions(tx *gorm.DB, tenantID, roleID uint64, permissionIDs []uint64) error {
	conn := s.conn(tx)
	if err := conn.Where("tenant_id = ? AND role_id = ?", tenantID, roleID).Delete(&RolePermission{}).Error; err != nil {
		return errors.New("could not clear role permissions")
	}
	for _, permissionID := range permissionIDs {
		row := RolePermission{TenantID: tenantID, RoleID: roleID, PermissionID: permissionID}
		if err := conn.Create(&row).Error; err != nil {
			return errors.New("could not grant role permission")
		}
	}
	return nil
}

// PermissionCodesForRole lists permission codes granted to a role.
func (s *Store) PermissionCodesForRole(ctx context.Context, tenantID, roleID uint64) ([]string, error) {
	var codes []string
	err := s.db.WithContext(ctx).
		Table("role_permissions AS rp").
		Select("p.code").
		Joins("JOIN permissions AS p ON p.id = rp.permission_id").
		Where("rp.tenant_id = ? AND rp.role_id = ?", tenantID, roleID).
		Order("p.code ASC").
		Scan(&codes).Error
	if err != nil {
		return nil, errors.New("could not read role permissions")
	}
	return codes, nil
}

// PermissionCodesForMembership lists effective permission codes for a membership.
func (s *Store) PermissionCodesForMembership(ctx context.Context, tenantID, membershipID uint64) ([]string, error) {
	var codes []string
	err := s.db.WithContext(ctx).
		Table("membership_roles AS mr").
		Select("DISTINCT p.code").
		Joins("JOIN role_permissions AS rp ON rp.tenant_id = mr.tenant_id AND rp.role_id = mr.role_id").
		Joins("JOIN permissions AS p ON p.id = rp.permission_id").
		Joins("JOIN roles AS r ON r.tenant_id = mr.tenant_id AND r.id = mr.role_id").
		Where("mr.tenant_id = ? AND mr.membership_id = ? AND r.status = ?", tenantID, membershipID, StatusActive).
		Order("p.code ASC").
		Scan(&codes).Error
	if err != nil {
		return nil, errors.New("could not read membership permissions")
	}
	return codes, nil
}

// RoleIDsForMembership lists role identifiers assigned to a membership.
func (s *Store) RoleIDsForMembership(ctx context.Context, tenantID, membershipID uint64) ([]uint64, error) {
	var ids []uint64
	if err := s.db.WithContext(ctx).Model(&MembershipRole{}).
		Where("tenant_id = ? AND membership_id = ?", tenantID, membershipID).
		Pluck("role_id", &ids).Error; err != nil {
		return nil, errors.New("could not read membership roles")
	}
	return ids, nil
}

// ReplaceMembershipRoles replaces the role set of a membership.
func (s *Store) ReplaceMembershipRoles(tx *gorm.DB, tenantID, membershipID uint64, roleIDs []uint64) error {
	conn := s.conn(tx)
	if err := conn.Where("tenant_id = ? AND membership_id = ?", tenantID, membershipID).Delete(&MembershipRole{}).Error; err != nil {
		return errors.New("could not clear membership roles")
	}
	for _, roleID := range roleIDs {
		row := MembershipRole{TenantID: tenantID, MembershipID: membershipID, RoleID: roleID}
		if err := conn.Create(&row).Error; err != nil {
			return errors.New("could not assign membership role")
		}
	}
	return nil
}

// RolesForMemberships loads roles for the given memberships.
func (s *Store) RolesForMemberships(ctx context.Context, tenantID uint64, membershipIDs []uint64) (map[uint64][]Role, error) {
	result := map[uint64][]Role{}
	if len(membershipIDs) == 0 {
		return result, nil
	}
	type row struct {
		MembershipID uint64
		Role
	}
	var rows []row
	err := s.db.WithContext(ctx).
		Table("membership_roles AS mr").
		Select("mr.membership_id, r.tenant_id, r.id, r.code, r.name, r.is_system, r.status, r.created_at, r.updated_at").
		Joins("JOIN roles AS r ON r.tenant_id = mr.tenant_id AND r.id = mr.role_id").
		Where("mr.tenant_id = ? AND mr.membership_id IN ?", tenantID, membershipIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, errors.New("could not read membership roles")
	}
	for _, item := range rows {
		result[item.MembershipID] = append(result[item.MembershipID], item.Role)
	}
	return result, nil
}

// ---------------------------------------------------------------- data scopes

// ReplaceDataScopes replaces the data scope rules of a role.
func (s *Store) ReplaceDataScopes(tx *gorm.DB, tenantID, roleID uint64, rules []DataScopeRule) error {
	conn := s.conn(tx)
	if err := conn.Where("tenant_id = ? AND role_id = ?", tenantID, roleID).Delete(&DataScopeRule{}).Error; err != nil {
		return errors.New("could not clear data scope rules")
	}
	for index := range rules {
		rules[index].TenantID = tenantID
		rules[index].RoleID = roleID
		if rules[index].ID == 0 {
			id, idErr := s.nextID()
			if idErr != nil {
				return errors.New("could not allocate data scope ID")
			}
			rules[index].ID = id
		}
		if err := conn.Create(&rules[index]).Error; err != nil {
			return errors.New("could not create data scope rule")
		}
	}
	return nil
}

// DataScopesForMembership returns the most permissive scope per resource.
func (s *Store) DataScopesForMembership(ctx context.Context, tenantID, membershipID uint64) (map[string]string, error) {
	var rows []DataScopeRule
	err := s.db.WithContext(ctx).
		Table("data_scope_rules AS dsr").
		Select("dsr.*").
		Joins("JOIN membership_roles AS mr ON mr.tenant_id = dsr.tenant_id AND mr.role_id = dsr.role_id").
		Where("dsr.tenant_id = ? AND mr.membership_id = ?", tenantID, membershipID).
		Scan(&rows).Error
	if err != nil {
		return nil, errors.New("could not read data scopes")
	}
	result := map[string]string{}
	for _, row := range rows {
		current, ok := result[row.ResourceCode]
		if !ok || scopeRank(row.ScopeType) > scopeRank(current) {
			result[row.ResourceCode] = row.ScopeType
		}
	}
	return result, nil
}

func scopeRank(scope string) int {
	switch scope {
	case permission.ScopeTenant.String():
		return 4
	case permission.ScopeOrganization.String():
		return 3
	case permission.ScopeDepartment.String():
		return 2
	case permission.ScopeSelf.String():
		return 1
	default:
		return 0
	}
}

// DataScopeRulesForRole lists rules of a role.
func (s *Store) DataScopeRulesForRole(ctx context.Context, tenantID, roleID uint64) ([]DataScopeRule, error) {
	var rules []DataScopeRule
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND role_id = ?", tenantID, roleID).
		Order("resource_code ASC").Find(&rules).Error; err != nil {
		return nil, errors.New("could not read data scope rules")
	}
	return rules, nil
}

// ---------------------------------------------------------------- invitations

// CreateInvitation inserts an invitation.
func (s *Store) CreateInvitation(tx *gorm.DB, invitation TenantInvitation) error {
	if err := s.conn(tx).Create(&invitation).Error; err != nil {
		if store.IsDuplicate(err) {
			return apperr.New(409, "INVITATION_EXISTS", "Invitation exists", "该邮箱已有待处理邀请。")
		}
		return errors.New("could not create invitation")
	}
	return nil
}

// PendingInvitationByEmail finds a pending invitation by lookup hash.
func (s *Store) PendingInvitationByEmail(ctx context.Context, tenantID uint64, emailHash []byte) (TenantInvitation, error) {
	var invitation TenantInvitation
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND email_lookup_hash = ? AND status = ?", tenantID, emailHash, StatusPending).
		Order("created_at DESC").First(&invitation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantInvitation{}, apperr.NotFound
	}
	if err != nil {
		return TenantInvitation{}, errors.New("could not read invitation")
	}
	return invitation, nil
}

// InvitationByID loads an invitation.
func (s *Store) InvitationByID(ctx context.Context, tenantID, invitationID uint64) (TenantInvitation, error) {
	var invitation TenantInvitation
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, invitationID).First(&invitation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantInvitation{}, apperr.NotFound
	}
	if err != nil {
		return TenantInvitation{}, errors.New("could not read invitation")
	}
	return invitation, nil
}

// AcceptedInvitationByToken loads an invitation by token hash for acceptance.
func (s *Store) InvitationByToken(ctx context.Context, tenantID uint64, tokenHash []byte) (TenantInvitation, error) {
	var invitation TenantInvitation
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND token_hash = ?", tenantID, tokenHash).
		First(&invitation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TenantInvitation{}, apperr.NotFound.WithDetail("邀请不存在或已失效。")
	}
	if err != nil {
		return TenantInvitation{}, errors.New("could not read invitation")
	}
	return invitation, nil
}

// MarkInvitationAccepted marks an invitation accepted.
func (s *Store) MarkInvitationAccepted(tx *gorm.DB, tenantID, invitationID uint64, at time.Time) error {
	result := s.conn(tx).Model(&TenantInvitation{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, invitationID, StatusPending).
		Updates(map[string]any{"status": StatusAccepted, "accepted_at": at})
	if result.Error != nil {
		return errors.New("could not accept invitation")
	}
	if result.RowsAffected == 0 {
		return apperr.InvalidState.WithDetail("邀请已处理或已失效。")
	}
	return nil
}

// UpdateInvitationToken refreshes the token hash of a pending invitation.
func (s *Store) UpdateInvitationToken(tx *gorm.DB, tenantID, invitationID uint64, tokenHash []byte, expiresAt time.Time) error {
	result := s.conn(tx).Model(&TenantInvitation{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, invitationID, StatusPending).
		Updates(map[string]any{"token_hash": tokenHash, "expires_at": expiresAt})
	if result.Error != nil {
		return errors.New("could not refresh invitation")
	}
	if result.RowsAffected == 0 {
		return apperr.InvalidState.WithDetail("邀请已处理或已失效。")
	}
	return nil
}

// MembershipsCountByEmployee counts memberships bound to an employee.
func (s *Store) MembershipsCountByEmployee(ctx context.Context, tenantID, employeeID uint64) (int64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&TenantMembership{}).
		Where("tenant_id = ? AND employee_id = ?", tenantID, employeeID).Count(&count).Error; err != nil {
		return 0, errors.New("could not count employee memberships")
	}
	return count, nil
}

// TenantIntegrationInfo returns tenant display data for invitations.
func (s *Store) TenantIntegrationInfo(ctx context.Context, tenantID uint64) (Tenant, error) {
	return s.TenantByID(ctx, tenantID)
}

// MembershipsWithPermission lists active memberships holding a permission code.
func (s *Store) MembershipsWithPermission(ctx context.Context, tenantID uint64, code string) ([]TenantMembership, error) {
	var rows []TenantMembership
	err := s.db.WithContext(ctx).
		Table("tenant_memberships AS m").
		Select("m.*").
		Joins("JOIN membership_roles AS mr ON mr.tenant_id = m.tenant_id AND mr.membership_id = m.id").
		Joins("JOIN role_permissions AS rp ON rp.tenant_id = mr.tenant_id AND rp.role_id = mr.role_id").
		Joins("JOIN permissions AS p ON p.id = rp.permission_id").
		Joins("JOIN roles AS r ON r.tenant_id = mr.tenant_id AND r.id = mr.role_id").
		Where("m.tenant_id = ? AND m.status = ? AND r.status = ? AND p.code = ?", tenantID, StatusActive, StatusActive, code).
		Order("m.created_at ASC, m.id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, errors.New("could not resolve members with permission")
	}
	return rows, nil
}

// CountMembershipsWithRole counts active memberships holding a role.
func (s *Store) CountMembershipsWithRole(ctx context.Context, tenantID, roleID uint64) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).
		Table("membership_roles AS mr").
		Joins("JOIN tenant_memberships AS m ON m.tenant_id = mr.tenant_id AND m.id = mr.membership_id").
		Where("mr.tenant_id = ? AND mr.role_id = ? AND m.status = ?", tenantID, roleID, StatusActive).
		Count(&count).Error
	if err != nil {
		return 0, errors.New("could not count role memberships")
	}
	return count, nil
}

// IsPlatformOperator reports whether a user holds an active platform role.
func (s *Store) IsPlatformOperator(ctx context.Context, userID uint64) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).
		Table("platform_user_roles AS pur").
		Joins("JOIN platform_roles AS pr ON pr.id = pur.role_id").
		Joins("JOIN users AS u ON u.id = pur.user_id").
		Where("pur.user_id = ? AND pr.status = ? AND u.status = ?", userID, StatusActive, StatusActive).
		Count(&count).Error
	if err != nil {
		return false, errors.New("could not read platform roles")
	}
	return count > 0, nil
}

const platformAdminRole = "platform_admin"

// PlatformCapabilities returns the grants for active platform roles only.
func (s *Store) PlatformCapabilities(ctx context.Context, userID uint64) ([]string, bool, error) {
	var rows []struct {
		Role string
		Code *string
	}
	err := s.db.WithContext(ctx).Table("platform_user_roles AS pur").
		Select("pr.code AS role, p.code AS code").
		Joins("JOIN platform_roles AS pr ON pr.id = pur.role_id").
		Joins("LEFT JOIN platform_role_permissions AS prp ON prp.role_id = pr.id").
		Joins("LEFT JOIN permissions AS p ON p.id = prp.permission_id").
		Joins("JOIN users AS u ON u.id = pur.user_id").
		Where("pur.user_id = ? AND pr.status = ? AND u.status = ?", userID, StatusActive, StatusActive).
		Scan(&rows).Error
	if err != nil {
		return nil, false, errors.New("could not read platform capabilities")
	}
	codes := []string{}
	seen := map[string]bool{}
	add := func(code string) {
		if strings.HasPrefix(code, "platform.") && !seen[code] {
			codes = append(codes, code)
			seen[code] = true
		}
	}
	for _, row := range rows {
		if row.Role == platformAdminRole {
			for _, definition := range permission.Catalog {
				add(string(definition.Code))
			}
		}
		if row.Code != nil {
			add(*row.Code)
		}
	}
	slices.Sort(codes)
	return codes, len(rows) != 0, nil
}

// BootstrapPlatformAdmin creates the platform administrator role and grants it
// to the user registered with the given phone number.
func (s *Store) BootstrapPlatformAdmin(ctx context.Context, phoneHash []byte) (bool, error) {
	var identity AuthIdentity
	err := s.db.WithContext(ctx).
		Where("provider_code = ? AND provider_subject_hash = ?", ProviderPhone, phoneHash).
		First(&identity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, errors.New("could not read platform bootstrap identity")
	}
	roleID := uint64(0)
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var role PlatformRole
		roleErr := tx.Where("code = ?", platformAdminRole).First(&role).Error
		if errors.Is(roleErr, gorm.ErrRecordNotFound) {
			id, idErr := s.nextID()
			if idErr != nil {
				return idErr
			}
			role = PlatformRole{ID: id, Code: platformAdminRole, Name: "平台超级管理员", Status: StatusActive}
			if createErr := tx.Create(&role).Error; createErr != nil {
				return errors.New("could not create platform role")
			}
		} else if roleErr != nil {
			return errors.New("could not read platform role")
		}
		roleID = role.ID
		grant := PlatformUserRole{UserID: identity.UserID, RoleID: role.ID}
		if createErr := tx.Create(&grant).Error; createErr != nil && !store.IsDuplicate(createErr) {
			return errors.New("could not grant platform role")
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return roleID != 0, nil
}

// ListTenants lists tenants for the platform console.
func (s *Store) ListTenants(ctx context.Context, limit int, beforeCreatedAt *time.Time, beforeID uint64) ([]Tenant, error) {
	query := s.db.WithContext(ctx).Model(&Tenant{})
	if beforeCreatedAt != nil && beforeID != 0 {
		query = query.Where("(created_at < ?) OR (created_at = ? AND id < ?)", *beforeCreatedAt, *beforeCreatedAt, beforeID)
	}
	var records []Tenant
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, errors.New("could not list tenants")
	}
	return records, nil
}

// MembershipCount returns the number of memberships in a tenant.
func (s *Store) MembershipCount(ctx context.Context, tenantID uint64) (int64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&TenantMembership{}).Where("tenant_id = ?", tenantID).Count(&count).Error; err != nil {
		return 0, errors.New("could not count tenant memberships")
	}
	return count, nil
}

// LatestUsage returns the latest usage rollup of a tenant.
func (s *Store) LatestUsage(ctx context.Context, tenantID uint64) (*TenantUsageMonthly, error) {
	var usage TenantUsageMonthly
	err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("period_start DESC").First(&usage).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("could not read tenant usage")
	}
	return &usage, nil
}

// ReconcileRolePermissions backfills newly introduced permissions onto existing
// tenant roles according to permission.ReconciliationGrants. It is idempotent and
// runs at startup after Bootstrap has inserted the catalog rows.
func (s *Store) ReconcileRolePermissions(ctx context.Context) (int64, error) {
	var granted int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, rule := range permission.ReconciliationGrants {
			source, sourceErr := s.permissionByCode(tx, string(rule.Source))
			if sourceErr != nil {
				// Source permission missing means the catalog is not provisioned yet.
				continue
			}
			target, targetErr := s.permissionByCode(tx, string(rule.Granted))
			if targetErr != nil {
				continue
			}
			var roleIDs []uint64
			if err := tx.Model(&RolePermission{}).
				Where("permission_id = ?", source.ID).
				Distinct().Pluck("role_id", &roleIDs).Error; err != nil {
				return errors.New("could not read roles for reconciliation")
			}
			if len(roleIDs) == 0 {
				continue
			}
			var existing []uint64
			if err := tx.Model(&RolePermission{}).
				Where("permission_id = ? AND role_id IN ?", target.ID, roleIDs).
				Distinct().Pluck("role_id", &existing).Error; err != nil {
				return errors.New("could not read reconciled roles")
			}
			holds := make(map[uint64]struct{}, len(existing))
			for _, roleID := range existing {
				holds[roleID] = struct{}{}
			}
			for _, roleID := range roleIDs {
				if _, ok := holds[roleID]; ok {
					continue
				}
				var tenantID uint64
				if err := tx.Model(&RolePermission{}).
					Where("permission_id = ? AND role_id = ?", source.ID, roleID).
					Limit(1).Pluck("tenant_id", &tenantID).Error; err != nil {
					return errors.New("could not read role tenant")
				}
				if tenantID == 0 {
					continue
				}
				row := RolePermission{TenantID: tenantID, RoleID: roleID, PermissionID: target.ID}
				if err := tx.Create(&row).Error; err != nil {
					if store.IsDuplicate(err) {
						continue
					}
					return errors.New("could not backfill permission grant")
				}
				granted++
			}
		}
		return nil
	})
	return granted, err
}

// permissionByCode loads one catalog permission row.
func (s *Store) permissionByCode(tx *gorm.DB, code string) (Permission, error) {
	var record Permission
	if err := tx.Where("code = ?", code).First(&record).Error; err != nil {
		return Permission{}, err
	}
	return record, nil
}

// MembershipIDsForRoleCode lists active memberships holding the given role.
func (s *Store) MembershipIDsForRoleCode(ctx context.Context, tenantID uint64, roleCode string) ([]uint64, error) {
	role, err := s.RoleByCode(ctx, tenantID, roleCode)
	if err != nil {
		return nil, err
	}
	type row struct{ MembershipID uint64 }
	var rows []row
	if err := s.db.WithContext(ctx).Model(&MembershipRole{}).
		Select("membership_roles.membership_id AS membership_id").
		Joins("JOIN tenant_memberships m ON m.tenant_id = membership_roles.tenant_id AND m.id = membership_roles.membership_id").
		Where("membership_roles.tenant_id = ? AND membership_roles.role_id = ? AND m.status = ?", tenantID, role.ID, StatusActive).
		Find(&rows).Error; err != nil {
		return nil, errors.New("could not list memberships for role")
	}
	ids := make([]uint64, 0, len(rows))
	for _, item := range rows {
		ids = append(ids, item.MembershipID)
	}
	return ids, nil
}
