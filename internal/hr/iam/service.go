package iam

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// Mailer delivers invitations and email verification codes.
type Mailer interface {
	SendInvitation(ctx context.Context, message InvitationMessage) error
	SendEmailVerificationCode(ctx context.Context, message VerificationMessage) error
}

// InvitationMessage is an outbound tenant invitation.
type InvitationMessage struct {
	TenantID     string
	TenantName   string
	InvitationID string
	Email        string
	Token        string
	ExpiresAt    time.Time
}

// VerificationMessage is an outbound email verification code.
type VerificationMessage struct {
	Email     string
	Code      string
	ExpiresAt time.Time
}

// SMSender delivers phone verification codes.
type SMSender interface {
	SendVerificationCode(ctx context.Context, phone, code, purpose string) error
	// SendOnboardingNotice 在员工入职完成后发送欢迎短信。
	// 未配置入职模板的实现返回错误,由调用方决定是否忽略。
	SendOnboardingNotice(ctx context.Context, phone, name, company string) error
}

// Provisioner bootstraps domain data for a new tenant inside the registration
// transaction (default legal entity, workflow templates, leave types).
type Provisioner interface {
	ProvisionTenant(ctx context.Context, tx *gorm.DB, bootstrap TenantBootstrap) error
}

// TenantBootstrap is the data passed to tenant provisioners.
type TenantBootstrap struct {
	TenantID          uint64
	TenantName        string
	OwnerMembershipID uint64
	OwnerDisplayName  string
	Timezone          string
}

// EmployeeDirectory verifies employee records for invitations.
type EmployeeDirectory interface {
	ValidateInvitableEmployee(ctx context.Context, tenantID, employeeID uint64, email string) error
}

// Options configures the IAM service.
type Options struct {
	Store         *Store
	Cipher        *secrets.Cipher
	Issuer        *auth.Issuer
	Sessions      auth.SessionStore
	Verifications auth.VerificationStore
	LoginAttempts auth.LoginAttemptStore
	Mailer        Mailer
	SMSender      SMSender
	Audit         *audit.Store
	Security      config.Security
	Provisioners  []Provisioner
	Employees     EmployeeDirectory
	Log           *slog.Logger
}

// Service implements the IAM use cases.
type Service struct {
	store         *Store
	cipher        *secrets.Cipher
	issuer        *auth.Issuer
	sessions      auth.SessionStore
	verifications auth.VerificationStore
	loginAttempts auth.LoginAttemptStore
	mailer        Mailer
	sms           SMSender
	audit         *audit.Store
	security      config.Security
	provisioners  []Provisioner
	employees     EmployeeDirectory
	log           *slog.Logger
	now           func() time.Time

	usageWorkforce ActiveEmployeeUsageSource
	usageDocuments DocumentUsageSource
}

// NewService builds the IAM service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("IAM store is required")
	case options.Cipher == nil:
		return nil, errors.New("IAM cipher is required")
	case options.Issuer == nil:
		return nil, errors.New("IAM token issuer is required")
	case options.Sessions == nil:
		return nil, errors.New("IAM session store is required")
	case options.Verifications == nil:
		return nil, errors.New("IAM verification store is required")
	}
	log := options.Log
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		log:           log,
		store:         options.Store,
		cipher:        options.Cipher,
		issuer:        options.Issuer,
		sessions:      options.Sessions,
		verifications: options.Verifications,
		loginAttempts: options.LoginAttempts,
		mailer:        options.Mailer,
		sms:           options.SMSender,
		audit:         options.Audit,
		security:      options.Security,
		provisioners:  options.Provisioners,
		employees:     options.Employees,
		now:           time.Now,
	}, nil
}

// Store exposes the IAM store to sibling domains that need identity lookups.
func (s *Service) Store() *Store { return s.store }

// AddProvisioner registers an additional tenant provisioner. Provisioners are
// invoked inside the tenant registration transaction, so domains constructed
// after IAM (for example attendance) attach themselves here.
func (s *Service) AddProvisioner(provisioner Provisioner) {
	if provisioner != nil {
		s.provisioners = append(s.provisioners, provisioner)
	}
}

// ---------------------------------------------------------------- DTOs

// UserSummary is the public representation of a global user.
type UserSummary struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// MembershipSummary is the public representation of a tenant membership.
type MembershipSummary struct {
	TenantID     string   `json:"tenantId"`
	MembershipID string   `json:"membershipId"`
	TenantName   string   `json:"tenantName"`
	DisplayName  string   `json:"displayName"`
	Status       string   `json:"status"`
	EmployeeID   string   `json:"employeeId,omitempty"`
	Roles        []string `json:"roles"`
}

// PermissionSummary is a client capability snapshot. It is used for display
// gating only and is never an authorization credential.
type PermissionSummary struct {
	Codes         []string `json:"codes"`
	PolicyVersion string   `json:"policyVersion"`
}

// SessionResponse is returned by registration, login, refresh and tenant switch.
type SessionResponse struct {
	IdentityType     string              `json:"identityType"`
	User             UserSummary         `json:"user"`
	ActiveMembership *MembershipSummary  `json:"activeMembership"`
	Memberships      []MembershipSummary `json:"memberships"`
	Permissions      *PermissionSummary  `json:"permissions,omitempty"`
	AccessToken      string              `json:"accessToken,omitempty"`
	RefreshToken     string              `json:"refreshToken,omitempty"`
	ExpiresAt        *time.Time          `json:"expiresAt,omitempty"`
}

// RegisterInput describes a tenant self-registration request.
type RegisterInput struct {
	TenantName       string
	OwnerName        string
	Phone            string
	Password         string
	VerificationCode string
	Timezone         string
	Locale           string
}

// LoginInput describes a phone/password login.
type LoginInput struct {
	Phone    string
	Password string
}

var phonePattern = regexp.MustCompile("^1[3-9][0-9]{9}$")

// ---------------------------------------------------------------- registration

// Register creates a tenant, its first legal entity, owner user, membership,
// default roles and a trial subscription in a single transaction.
func (s *Service) Register(ctx context.Context, input RegisterInput) (SessionResponse, error) {
	tenantName := strings.TrimSpace(input.TenantName)
	ownerName := strings.TrimSpace(input.OwnerName)
	phone := secrets.NormalizePhone(input.Phone)
	if len([]rune(tenantName)) < 2 || len([]rune(tenantName)) > 120 {
		return SessionResponse{}, apperr.Validation(apperr.FieldError{Field: "tenantName", Code: "LENGTH", Message: "企业名称长度需在 2 到 120 个字符之间。"})
	}
	if len([]rune(ownerName)) < 1 || len([]rune(ownerName)) > 60 {
		return SessionResponse{}, apperr.Validation(apperr.FieldError{Field: "ownerName", Code: "LENGTH", Message: "联系人姓名不能为空且不超过 60 个字符。"})
	}
	if !phonePattern.MatchString(phone) {
		return SessionResponse{}, apperr.Validation(apperr.FieldError{Field: "phone", Code: "INVALID_PHONE", Message: "请输入有效的中国大陆手机号。"})
	}
	if err := auth.ValidatePasswordPolicy(input.Password); err != nil {
		return SessionResponse{}, apperr.Validation(apperr.FieldError{Field: "password", Code: "WEAK_PASSWORD", Message: "密码至少 10 位，需同时包含字母和数字。"})
	}
	if err := s.verifyCode(ctx, "tenant_registration", []byte(phone), input.VerificationCode); err != nil {
		return SessionResponse{}, err
	}
	phoneHash := s.cipher.LookupHash(phone)
	if _, err := s.store.IdentityByProviderSubject(ctx, ProviderPhone, phoneHash); err == nil {
		return SessionResponse{}, apperr.New(409, "PHONE_ALREADY_REGISTERED", "Phone already registered", "该手机号已注册，请直接登录。")
	} else if !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		return SessionResponse{}, err
	}

	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return SessionResponse{}, apperr.Validation(apperr.FieldError{Field: "timezone", Code: "INVALID_TIMEZONE", Message: "时区无效。"})
	}
	locale := strings.TrimSpace(input.Locale)
	if locale == "" {
		locale = "zh-CN"
	}

	passwordHash, err := auth.HashPassword(input.Password)
	if err != nil {
		return SessionResponse{}, apperr.DependencyUnavailable
	}
	identityHint, err := s.cipher.EncryptString(phone)
	if err != nil {
		return SessionResponse{}, apperr.Internal
	}
	permissionIDs, err := s.permissionIDsByCode(ctx)
	if err != nil {
		return SessionResponse{}, err
	}

	var (
		tenantRecord Tenant
		user         User
		membership   TenantMembership
	)
	now := s.now().UTC()
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenantID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		tenantRecord = Tenant{
			ID:       tenantID,
			Code:     "T" + strings.ToUpper(strconv.FormatUint(tenantID, 36)),
			Name:     tenantName,
			Status:   StatusActive,
			Timezone: timezone,
			Locale:   locale,
		}
		if createErr := s.store.CreateTenant(tx, tenantRecord); createErr != nil {
			return createErr
		}
		if putErr := s.initialSettings(tx, tenantID, timezone, locale); putErr != nil {
			return putErr
		}

		userID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		user = User{ID: userID, DisplayName: ownerName, Status: StatusActive}
		if createErr := s.store.CreateUser(tx, user); createErr != nil {
			return createErr
		}
		identityID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		identity := AuthIdentity{
			ID:                    identityID,
			UserID:                userID,
			ProviderCode:          ProviderPhone,
			ProviderSubjectHash:   phoneHash,
			SubjectHintCiphertext: identityHint,
			SecretHash:            &passwordHash,
			VerifiedAt:            &now,
			Status:                StatusActive,
		}
		if createErr := s.store.CreateIdentity(tx, identity); createErr != nil {
			return createErr
		}

		membershipID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		membership = TenantMembership{
			TenantID:    tenantID,
			ID:          membershipID,
			UserID:      userID,
			DisplayName: ownerName,
			Status:      StatusActive,
			JoinedAt:    &now,
		}
		if createErr := s.store.CreateMembership(tx, membership); createErr != nil {
			return createErr
		}
		if seedErr := s.seedTenantRoles(tx, tenantID, membershipID, permissionIDs); seedErr != nil {
			return seedErr
		}
		if subErr := s.createTrialSubscription(ctx, tx, tenantID, now); subErr != nil {
			return subErr
		}
		for _, provisioner := range s.provisioners {
			if provisionErr := provisioner.ProvisionTenant(ctx, tx, TenantBootstrap{
				TenantID:          tenantID,
				TenantName:        tenantName,
				OwnerMembershipID: membershipID,
				OwnerDisplayName:  ownerName,
				Timezone:          timezone,
			}); provisionErr != nil {
				return provisionErr
			}
		}
		return nil
	})
	if err != nil {
		if appError, ok := apperr.As(err); ok {
			return SessionResponse{}, appError
		}
		s.log.Error("tenant registration failed", "error", err.Error())
		return SessionResponse{}, apperr.Internal.WithDetail("企业注册失败，未创建任何数据。")
	}

	s.recordAudit(ctx, tenantRecord.ID, user.ID, membership.ID, "tenant.registration", "tenant", tenantRecord.ID)
	response, err := s.openSession(ctx, user, membership)
	if err != nil {
		return SessionResponse{}, err
	}
	return response, nil
}

func (s *Service) verifyCode(ctx context.Context, purpose string, subject []byte, code string) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return apperr.Validation(apperr.FieldError{Field: "verificationCode", Code: "REQUIRED", Message: "请输入验证码。"})
	}
	if s.security.DevVerificationCode != "" && subtle.ConstantTimeCompare([]byte(code), []byte(s.security.DevVerificationCode)) == 1 {
		return nil
	}
	key := verificationKey(purpose, subject)
	codeHash := hex.EncodeToString(s.cipher.LookupHash(code))
	ok, err := s.verifications.ConsumeCode(ctx, key, codeHash)
	if err != nil {
		return apperr.DependencyUnavailable
	}
	if !ok {
		return apperr.Validation(apperr.FieldError{Field: "verificationCode", Code: "INVALID_CODE", Message: "验证码不正确或已过期。"})
	}
	return nil
}

func verificationKey(purpose string, subject []byte) string {
	return "hr:auth:verify:" + purpose + ":" + hex.EncodeToString(subject)
}

// RequestPhoneVerification issues a phone verification code for registration.
func (s *Service) RequestPhoneVerification(ctx context.Context, phone, purpose string) error {
	phone = secrets.NormalizePhone(phone)
	if !phonePattern.MatchString(phone) {
		return apperr.Validation(apperr.FieldError{Field: "phone", Code: "INVALID_PHONE", Message: "请输入有效的中国大陆手机号。"})
	}
	if purpose == "" {
		purpose = "tenant_registration"
	}
	code, err := randomDigits(6)
	if err != nil {
		return apperr.Internal
	}
	key := verificationKey(purpose, []byte(phone))
	codeHash := hex.EncodeToString(s.cipher.LookupHash(code))
	if err := s.verifications.SaveCode(ctx, key, codeHash, s.security.VerificationCodeTTL); err != nil {
		return apperr.DependencyUnavailable
	}
	if s.sms != nil {
		if err := s.sms.SendVerificationCode(ctx, phone, code, purpose); err != nil {
			return apperr.DependencyUnavailable
		}
	}
	return nil
}

func randomDigits(length int) (string, error) {
	buffer := make([]byte, length)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	digits := make([]byte, length)
	for i, value := range buffer {
		digits[i] = '0' + value%10
	}
	return string(digits), nil
}

func (s *Service) initialSettings(tx *gorm.DB, tenantID uint64, timezone, locale string) error {
	if err := s.store.PutSetting(tx, tenantID, 0, SettingPolicyVersion, types.JSON([]byte("1"))); err != nil {
		return err
	}
	dateFormat := types.JSON([]byte("\"YYYY-MM-DD\""))
	if err := s.store.PutSetting(tx, tenantID, 0, SettingDateFormat, dateFormat); err != nil {
		return err
	}
	defaultAI := types.JSON([]byte("{\"modelConfigId\":null,\"allowedDataCategories\":[\"public\",\"internal\"],\"features\":{\"knowledgeQa\":true,\"leaveAssistant\":true}}"))
	return s.store.PutSetting(tx, tenantID, 0, SettingAIConfig, defaultAI)
}

func (s *Service) permissionIDsByCode(ctx context.Context) (map[string]uint64, error) {
	codes := make([]string, 0, len(permission.Catalog))
	for _, definition := range permission.Catalog {
		codes = append(codes, string(definition.Code))
	}
	records, err := s.store.PermissionsByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	result := make(map[string]uint64, len(records))
	for _, record := range records {
		result[record.Code] = record.ID
	}
	if len(result) != len(codes) {
		return nil, errors.New("permission catalog is not provisioned")
	}
	return result, nil
}

func (s *Service) seedTenantRoles(tx *gorm.DB, tenantID, ownerMembershipID uint64, permissionIDs map[string]uint64) error {
	ownerRoleID := uint64(0)
	for _, template := range permission.RoleTemplates {
		roleID, err := s.store.NewID()
		if err != nil {
			return err
		}
		role := Role{TenantID: tenantID, ID: roleID, Code: template.Code, Name: template.Name, IsSystem: true, Status: StatusActive}
		if err := s.store.CreateRole(tx, role); err != nil {
			return err
		}
		grantIDs := make([]uint64, 0, len(template.Permissions))
		for _, code := range template.Permissions {
			if permissionID, ok := permissionIDs[string(code)]; ok {
				grantIDs = append(grantIDs, permissionID)
			}
		}
		if err := s.store.ReplaceRolePermissions(tx, tenantID, roleID, grantIDs); err != nil {
			return err
		}
		rules := make([]DataScopeRule, 0, len(template.DataScopes))
		for resource, scope := range template.DataScopes {
			rules = append(rules, DataScopeRule{
				ResourceCode:    resource,
				ScopeType:       scope.String(),
				ScopeConfigJSON: types.JSON([]byte("{}")),
			})
		}
		if err := s.store.ReplaceDataScopes(tx, tenantID, roleID, rules); err != nil {
			return err
		}
		if template.Code == "owner" {
			ownerRoleID = roleID
		}
	}
	if ownerRoleID == 0 {
		return errors.New("owner role template is missing")
	}
	return s.store.ReplaceMembershipRoles(tx, tenantID, ownerMembershipID, []uint64{ownerRoleID})
}

func (s *Service) createTrialSubscription(ctx context.Context, tx *gorm.DB, tenantID uint64, now time.Time) error {
	plan, err := s.store.DefaultPlan(ctx)
	if err != nil {
		return err
	}
	subscriptionID, err := s.store.NewID()
	if err != nil {
		return err
	}
	endsAt := now.AddDate(0, 0, 14)
	subscription := TenantSubscription{
		TenantID:      tenantID,
		ID:            subscriptionID,
		PlanID:        plan.ID,
		Status:        StatusTrial,
		StartsAt:      now,
		EndsAt:        &endsAt,
		BillingPeriod: "monthly",
	}
	return s.store.CreateSubscription(tx, subscription)
}

// ---------------------------------------------------------------- login and sessions

// Login verifies credentials and opens a session.

// loginAttemptKey 把手机号查找哈希映射为失败计数的存储键。
// 使用哈希而非明文手机号,避免在缓存中留存可直接识别个人的信息。
func (s *Service) loginAttemptKey(lookupHash []byte) string {
	return "login:failures:" + hex.EncodeToString(lookupHash)
}

// recordLoginFailure 记录一次密码错误;达到上限时返回锁定提示。
//
// 无论是否达到上限都返回同一句「手机号或密码不正确」,避免通过响应差异
// 判断账号是否存在;只有达到上限才切换为限流提示。
func (s *Service) recordLoginFailure(ctx context.Context, lookupHash []byte) error {
	if s.loginAttempts == nil {
		return apperr.AuthenticationRequired.WithDetail("手机号或密码不正确。")
	}
	failures, err := s.loginAttempts.RegisterFailure(ctx, s.loginAttemptKey(lookupHash))
	if err != nil {
		return err
	}
	if failures >= auth.MaxLoginFailures {
		return apperr.RateLimited.WithDetail("密码错误次数过多,请稍后再试或联系管理员重置密码。")
	}
	return apperr.AuthenticationRequired.WithDetail("手机号或密码不正确。")
}

func (s *Service) Login(ctx context.Context, input LoginInput) (SessionResponse, error) {
	phone := secrets.NormalizePhone(input.Phone)
	if !phonePattern.MatchString(phone) || input.Password == "" {
		return SessionResponse{}, apperr.AuthenticationRequired.WithDetail("手机号或密码不正确。")
	}
	lookupHash := s.cipher.LookupHash(phone)
	// 先判断是否处于锁定窗口,避免对已知账号继续枚举密码。
	if s.loginAttempts != nil {
		failures, attemptErr := s.loginAttempts.Failures(ctx, s.loginAttemptKey(lookupHash))
		if attemptErr != nil {
			return SessionResponse{}, attemptErr
		}
		if failures >= auth.MaxLoginFailures {
			return SessionResponse{}, apperr.RateLimited.WithDetail("密码错误次数过多,请稍后再试或联系管理员重置密码。")
		}
	}
	identity, err := s.store.IdentityByProviderSubject(ctx, ProviderPhone, lookupHash)
	if err != nil {
		return SessionResponse{}, err
	}
	if identity.Status != StatusActive || identity.SecretHash == nil || !auth.VerifyPassword(*identity.SecretHash, input.Password) {
		return SessionResponse{}, s.recordLoginFailure(ctx, lookupHash)
	}
	if s.loginAttempts != nil {
		if clearErr := s.loginAttempts.Clear(ctx, s.loginAttemptKey(lookupHash)); clearErr != nil {
			s.log.Warn("could not clear login failures", "error", clearErr)
		}
	}
	user, err := s.store.UserByID(ctx, identity.UserID)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	if user.Status != StatusActive {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("账号已停用。")
	}
	memberships, err := s.store.MembershipsForUser(ctx, user.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	now := s.now().UTC()
	if err := s.store.TouchLogin(nil, user.ID, now); err != nil {
		return SessionResponse{}, err
	}
	platformCodes, operator, err := s.store.PlatformCapabilities(ctx, user.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	if operator {
		return s.openPlatformSession(ctx, user, memberships, platformCodes)
	}
	active := s.firstActiveMembership(memberships)
	if active == nil {
		// Users without an accepted membership can still verify an invited email
		// and accept an invitation with a user-scoped token.
		return s.openUserSession(ctx, user, memberships)
	}
	tenantRecord, err := s.store.TenantByID(ctx, active.TenantID)
	if err != nil || tenantRecord.Status != StatusActive {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("企业已停用。")
	}
	membership := active.TenantMembership
	return s.finishSession(ctx, user, memberships, &membership, tenantRecord.Name)
}

func (s *Service) firstActiveMembership(memberships []MembershipView) *MembershipView {
	for index := range memberships {
		if memberships[index].Status == StatusActive {
			return &memberships[index]
		}
	}
	return nil
}

// Refresh rotates a refresh token and issues a new access token.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (SessionResponse, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	tokenHash := auth.HashToken(refreshToken)
	// 原子取出并删除旧会话:并发的同一刷新令牌只有第一个请求能拿到会话,
	// 否则会出现一个令牌换出多个有效会话的令牌双花问题。
	session, err := s.sessions.Consume(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, auth.ErrSessionNotFound) {
			return SessionResponse{}, apperr.AuthenticationRequired.WithDetail("登录已过期，请重新登录。")
		}
		return SessionResponse{}, apperr.DependencyUnavailable
	}
	user, err := s.store.UserByID(ctx, session.UserID)
	if err != nil || user.Status != StatusActive {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	if session.Platform {
		memberships, err := s.store.MembershipsForUser(ctx, user.ID)
		if err != nil {
			return SessionResponse{}, err
		}
		codes, operator, err := s.store.PlatformCapabilities(ctx, user.ID)
		if err != nil {
			return SessionResponse{}, err
		}
		if !operator {
			return SessionResponse{}, apperr.PermissionDenied
		}
		return s.openPlatformSession(ctx, user, memberships, codes)
	}
	var (
		membership *TenantMembership
		tenantName string
	)
	if session.MembershipID != 0 {
		record, err := s.store.MembershipByID(ctx, session.TenantID, session.MembershipID)
		if err != nil || record.Status != StatusActive {
			return SessionResponse{}, apperr.AuthenticationRequired.WithDetail("成员关系已失效。")
		}
		tenantRecord, err := s.store.TenantByID(ctx, session.TenantID)
		if err != nil || tenantRecord.Status != StatusActive {
			return SessionResponse{}, apperr.PermissionDenied.WithDetail("企业已停用。")
		}
		membership = &record
		tenantName = tenantRecord.Name
	}
	memberships, err := s.store.MembershipsForUser(ctx, user.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	response, _, err := s.buildAndStoreSession(ctx, user, memberships, membership, tenantName)
	if err != nil {
		return SessionResponse{}, err
	}
	return response, nil
}

// Logout revokes a refresh token. Repeated calls succeed.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if strings.TrimSpace(refreshToken) == "" {
		return nil
	}
	if err := s.sessions.Delete(ctx, auth.HashToken(refreshToken)); err != nil {
		return apperr.DependencyUnavailable
	}
	return nil
}

// Session returns the current user session view for the active tenant.
func (s *Service) Session(ctx context.Context) (SessionResponse, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	user, err := s.store.UserByID(ctx, actor.UserID)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	membership, err := s.store.MembershipByID(ctx, actor.TenantID, actor.MembershipID)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	memberships, err := s.store.MembershipsForUser(ctx, user.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	tenantRecord, err := s.store.TenantByID(ctx, actor.TenantID)
	if err != nil {
		return SessionResponse{}, err
	}
	roles, err := s.membershipRoleCodes(ctx, actor.TenantID, []uint64{membership.ID})
	if err != nil {
		return SessionResponse{}, err
	}
	codes, err := s.store.PermissionCodesForMembership(ctx, actor.TenantID, membership.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	policyVersion, err := s.store.PolicyVersion(ctx, actor.TenantID)
	if err != nil {
		return SessionResponse{}, err
	}
	return SessionResponse{
		IdentityType:     "member",
		User:             UserSummary{ID: ids.Encode(ids.User, user.ID), DisplayName: user.DisplayName},
		ActiveMembership: membershipSummary(membership, tenantRecord.Name, roles[membership.ID]),
		Memberships:      membershipSummaries(memberships, map[uint64][]string{membership.ID: roles[membership.ID]}),
		Permissions:      &PermissionSummary{Codes: effectiveCodes(codes), PolicyVersion: policyVersion},
	}, nil
}

// SessionForUser returns the session view for a global user token that has no
// active tenant membership yet.
func (s *Service) SessionForUser(ctx context.Context, userID uint64) (SessionResponse, error) {
	user, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	memberships, err := s.store.MembershipsForUser(ctx, userID)
	if err != nil {
		return SessionResponse{}, err
	}
	return SessionResponse{
		IdentityType: "user",
		User:         UserSummary{ID: ids.Encode(ids.User, user.ID), DisplayName: user.DisplayName},
		Memberships:  membershipSummaries(memberships, map[uint64][]string{}),
	}, nil
}

// SwitchTenant issues a session bound to another verified membership.
func (s *Service) SwitchTenant(ctx context.Context, userID, tenantID uint64) (SessionResponse, error) {
	if userID == 0 || tenantID == 0 {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	tenantRecord, err := s.store.TenantByID(ctx, tenantID)
	if err != nil || tenantRecord.Status != StatusActive {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("企业不可用或当前身份无权访问。")
	}
	membership, err := s.store.MembershipByUser(ctx, tenantID, userID)
	if err != nil {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("当前身份未加入该企业。")
	}
	if membership.Status != StatusActive {
		return SessionResponse{}, apperr.PermissionDenied.WithDetail("成员关系已失效。")
	}
	user, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	memberships, err := s.store.MembershipsForUser(ctx, userID)
	if err != nil {
		return SessionResponse{}, err
	}
	return s.finishSession(ctx, user, memberships, &membership, tenantRecord.Name)
}

// ---------------------------------------------------------------- session helpers

func (s *Service) openSession(ctx context.Context, user User, membership TenantMembership) (SessionResponse, error) {
	memberships, err := s.store.MembershipsForUser(ctx, user.ID)
	if err != nil {
		return SessionResponse{}, err
	}
	tenantRecord, err := s.store.TenantByID(ctx, membership.TenantID)
	if err != nil {
		return SessionResponse{}, err
	}
	return s.finishSession(ctx, user, memberships, &membership, tenantRecord.Name)
}

func (s *Service) openUserSession(ctx context.Context, user User, memberships []MembershipView) (SessionResponse, error) {
	response, _, err := s.buildAndStoreSession(ctx, user, memberships, nil, "")
	return response, err
}

func (s *Service) SessionForPlatform(ctx context.Context, userID uint64) (SessionResponse, error) {
	user, err := s.store.UserByID(ctx, userID)
	if err != nil || user.Status != StatusActive {
		return SessionResponse{}, apperr.AuthenticationRequired
	}
	codes, operator, err := s.store.PlatformCapabilities(ctx, userID)
	if err != nil {
		return SessionResponse{}, err
	}
	if !operator {
		return SessionResponse{}, apperr.PermissionDenied
	}
	memberships, err := s.store.MembershipsForUser(ctx, userID)
	if err != nil {
		return SessionResponse{}, err
	}
	return platformSessionView(user, memberships, codes), nil
}

func platformSessionView(user User, memberships []MembershipView, codes []string) SessionResponse {
	return SessionResponse{
		IdentityType: "platform",
		User:         UserSummary{ID: ids.Encode(ids.User, user.ID), DisplayName: user.DisplayName},
		Memberships:  membershipSummaries(memberships, nil),
		Permissions:  &PermissionSummary{Codes: codes, PolicyVersion: "platform"},
	}
}

func (s *Service) openPlatformSession(ctx context.Context, user User, memberships []MembershipView, codes []string) (SessionResponse, error) {
	response := platformSessionView(user, memberships, codes)
	access, expires, err := s.issuer.IssuePlatform(user.ID, response.Permissions.PolicyVersion)
	if err != nil {
		return SessionResponse{}, apperr.Internal
	}
	refresh, hash, err := auth.NewRefreshToken()
	if err != nil {
		return SessionResponse{}, apperr.Internal
	}
	now := s.now().UTC()
	if err := s.sessions.Save(ctx, hash, auth.Session{
		UserID: user.ID, Platform: true, CreatedAt: now, ExpiresAt: now.Add(s.security.RefreshTokenTTL),
	}); err != nil {
		return SessionResponse{}, apperr.DependencyUnavailable
	}
	response.AccessToken, response.RefreshToken, response.ExpiresAt = access, refresh, &expires
	return response, nil
}

func (s *Service) finishSession(ctx context.Context, user User, memberships []MembershipView, membership *TenantMembership, tenantName string) (SessionResponse, error) {
	response, _, err := s.buildAndStoreSession(ctx, user, memberships, membership, tenantName)
	return response, err
}

func (s *Service) buildAndStoreSession(ctx context.Context, user User, memberships []MembershipView, membership *TenantMembership, tenantName string) (SessionResponse, string, error) {
	refreshToken, refreshHash, err := auth.NewRefreshToken()
	if err != nil {
		return SessionResponse{}, "", apperr.Internal
	}
	now := s.now().UTC()
	session := auth.Session{
		UserID:    user.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(s.security.RefreshTokenTTL),
	}
	var (
		accessToken string
		expiresAt   time.Time
		policyCode  string
	)
	if membership != nil {
		policyVersion, err := s.store.PolicyVersion(ctx, membership.TenantID)
		if err != nil {
			return SessionResponse{}, "", err
		}
		accessToken, expiresAt, err = s.issuer.IssueAccess(user.ID, membership.ID, membership.TenantID, policyVersion)
		if err != nil {
			return SessionResponse{}, "", apperr.Internal
		}
		session.MembershipID = membership.ID
		session.TenantID = membership.TenantID
		session.PolicyVersion = policyVersion
		policyCode = policyVersion
	} else {
		accessToken, expiresAt, err = s.issuer.IssueUser(user.ID, "")
		if err != nil {
			return SessionResponse{}, "", apperr.Internal
		}
	}
	if err := s.sessions.Save(ctx, refreshHash, session); err != nil {
		return SessionResponse{}, "", apperr.DependencyUnavailable
	}
	rolesByMembership, err := s.membershipRoleCodes(ctx, tenantOf(membership), membershipIDs(memberships))
	if err != nil {
		return SessionResponse{}, "", err
	}
	var activeSummary *MembershipSummary
	var permissions *PermissionSummary
	if membership != nil {
		activeSummary = membershipSummary(*membership, tenantName, rolesByMembership[membership.ID])
		codes, err := s.store.PermissionCodesForMembership(ctx, membership.TenantID, membership.ID)
		if err != nil {
			return SessionResponse{}, "", err
		}
		// The session snapshot must match the authorizer: self-scoped
		// permissions are implicit for every active member.
		codes = effectiveCodes(codes)
		permissions = &PermissionSummary{Codes: codes, PolicyVersion: policyCode}
	}
	response := SessionResponse{
		IdentityType:     "user",
		User:             UserSummary{ID: ids.Encode(ids.User, user.ID), DisplayName: user.DisplayName},
		ActiveMembership: activeSummary,
		Memberships:      membershipSummaries(memberships, rolesByMembership),
		Permissions:      permissions,
		AccessToken:      accessToken,
		RefreshToken:     refreshToken,
		ExpiresAt:        &expiresAt,
	}
	if membership != nil {
		response.IdentityType = "member"
	}
	return response, refreshHash, nil
}

func tenantOf(membership *TenantMembership) uint64 {
	if membership == nil {
		return 0
	}
	return membership.TenantID
}

func membershipIDs(memberships []MembershipView) []uint64 {
	result := make([]uint64, 0, len(memberships))
	for _, item := range memberships {
		result = append(result, item.ID)
	}
	return result
}

func (s *Service) membershipRoleCodes(ctx context.Context, tenantID uint64, membershipIDs []uint64) (map[uint64][]string, error) {
	result := map[uint64][]string{}
	if tenantID == 0 || len(membershipIDs) == 0 {
		return result, nil
	}
	roles, err := s.store.RolesForMemberships(ctx, tenantID, membershipIDs)
	if err != nil {
		return nil, err
	}
	for membershipID, roleList := range roles {
		for _, role := range roleList {
			result[membershipID] = append(result[membershipID], role.Code)
		}
	}
	return result, nil
}

func membershipSummary(record TenantMembership, tenantName string, roleCodes []string) *MembershipSummary {
	summary := &MembershipSummary{
		TenantID:     ids.Encode(ids.Tenant, record.TenantID),
		MembershipID: ids.Encode(ids.Membership, record.ID),
		TenantName:   tenantName,
		DisplayName:  record.DisplayName,
		Status:       record.Status,
		Roles:        roleCodes,
	}
	if summary.Roles == nil {
		summary.Roles = []string{}
	}
	if record.EmployeeID != nil {
		summary.EmployeeID = ids.Encode(ids.Employee, *record.EmployeeID)
	}
	return summary
}

func membershipSummaries(memberships []MembershipView, roles map[uint64][]string) []MembershipSummary {
	result := make([]MembershipSummary, 0, len(memberships))
	for _, item := range memberships {
		summary := membershipSummary(item.TenantMembership, item.TenantName, roles[item.ID])
		result = append(result, *summary)
	}
	return result
}

func (s *Service) recordAudit(ctx context.Context, tenantID, userID, membershipID uint64, actionCode, resourceType string, resourceID uint64) {
	if s.audit == nil || tenantID == 0 || membershipID == 0 {
		return
	}
	actor := tenant.Context{TenantID: tenantID, UserID: userID, MembershipID: membershipID, PolicyVersion: "1"}
	auditCtx := tenant.WithContext(context.WithoutCancel(ctx), actor)
	if err := s.audit.Execute(auditCtx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID}, func(*gorm.DB) error {
		return nil
	}); err != nil {
		// 业务已完成,不能因审计失败回滚;但必须留下痕迹,便于运维补录与告警。
		s.log.Warn("could not record audit event",
			"actionCode", actionCode, "resourceType", resourceType,
			"tenantId", tenantID, "resourceId", resourceID, "error", err.Error())
	}
}

// OwnerMembershipIDs lists the tenant owners used for platform-initiated
// notifications (for example subscription expiry reminders).
func (s *Service) OwnerMembershipIDs(ctx context.Context, tenantID uint64) ([]uint64, error) {
	return s.store.MembershipIDsForRoleCode(ctx, tenantID, "owner")
}
