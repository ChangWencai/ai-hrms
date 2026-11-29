package iam

import (
	"context"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/idgen"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

const testVerificationCode = "246810"

type testEnv struct {
	service *Service
	store   *Store
	db      *gorm.DB
	mailer  *DevMailer
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	connections, err := store.OpenSQLite(t.TempDir() + "/hrms.db")
	if err != nil {
		t.Fatalf("OpenSQLite() error = %v", err)
	}
	t.Cleanup(func() { _ = connections.Close() })
	if err := store.AutoMigrate(connections.DB, Models()...); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	identifier, err := idgen.New(1)
	if err != nil {
		t.Fatalf("idgen.New() error = %v", err)
	}
	cipher, err := secrets.New(
		base64ToBytes(t, base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))),
		base64ToBytes(t, base64.StdEncoding.EncodeToString([]byte("lookup-key-material-0123456789"))),
	)
	if err != nil {
		t.Fatalf("secrets.New() error = %v", err)
	}
	issuer, err := auth.NewIssuer(make([]byte, 32), 15*time.Minute, identifier.Next)
	if err != nil {
		t.Fatalf("auth.NewIssuer() error = %v", err)
	}
	auditStore, err := audit.NewStore(connections.DB, identifier.Next)
	if err != nil {
		t.Fatalf("audit.NewStore() error = %v", err)
	}
	iamStore, err := NewStore(connections.DB, identifier.Next)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	if err := iamStore.Bootstrap(context.Background(), ""); err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	mailer := NewDevMailer(slog.New(slog.NewTextHandler(testWriter{t}, nil)))
	service, err := NewService(Options{
		Store:         iamStore,
		Cipher:        cipher,
		Issuer:        issuer,
		Sessions:      auth.NewMemorySessionStore(time.Now),
		Verifications: auth.NewMemoryVerificationStore(time.Now),
		Mailer:        mailer,
		SMSender:      NewLogSMS(nil),
		Audit:         auditStore,
		Security: config.Security{
			VerificationCodeTTL: 10 * time.Minute,
			RefreshTokenTTL:     time.Hour,
			DevVerificationCode: testVerificationCode,
		},
	})
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return &testEnv{service: service, store: iamStore, db: connections.DB, mailer: mailer}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(data []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(data)))
	return len(data), nil
}

func base64ToBytes(t *testing.T, encoded string) []byte {
	t.Helper()
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("could not decode test key: %v", err)
	}
	return decoded
}

func (e *testEnv) register(t *testing.T, tenantName, ownerName, phone string) SessionResponse {
	t.Helper()
	response, err := e.service.Register(context.Background(), RegisterInput{
		TenantName:       tenantName,
		OwnerName:        ownerName,
		Phone:            phone,
		Password:         "Passw0rd2026",
		VerificationCode: testVerificationCode,
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	return response
}

func tenantContextFrom(t *testing.T, response SessionResponse) context.Context {
	t.Helper()
	if response.ActiveMembership == nil {
		t.Fatal("response has no active membership")
	}
	tenantID, err := ids.Decode(ids.Tenant, response.ActiveMembership.TenantID)
	if err != nil {
		t.Fatalf("decode tenant: %v", err)
	}
	membershipID, err := ids.Decode(ids.Membership, response.ActiveMembership.MembershipID)
	if err != nil {
		t.Fatalf("decode membership: %v", err)
	}
	userID, err := ids.Decode(ids.User, response.User.ID)
	if err != nil {
		t.Fatalf("decode user: %v", err)
	}
	return tenant.WithContext(context.Background(), tenant.Context{
		TenantID:     tenantID,
		UserID:       userID,
		MembershipID: membershipID,
	})
}

func TestRegistrationCreatesTenantOwnerRolesAndTrial(t *testing.T) {
	env := newTestEnv(t)
	response := env.register(t, "示例科技", "张老板", "13800001111")

	if response.AccessToken == "" || response.RefreshToken == "" {
		t.Fatal("registration did not issue session tokens")
	}
	if response.ActiveMembership == nil || !containsString(response.ActiveMembership.Roles, "owner") {
		t.Fatalf("active membership roles = %+v", response.ActiveMembership)
	}
	if len(response.Permissions.Codes) == 0 {
		t.Fatal("registration returned no permission snapshot")
	}

	ctx := tenantContextFrom(t, response)
	roles, err := env.service.ListRoles(ctx)
	if err != nil {
		t.Fatalf("ListRoles() error = %v", err)
	}
	if len(roles) != 6 {
		t.Fatalf("role templates = %d, want 6", len(roles))
	}
	for _, role := range roles {
		if !role.IsSystem {
			t.Fatalf("role %q is not a system template", role.Code)
		}
	}

	settings, err := env.service.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings() error = %v", err)
	}
	if settings.PlanCode != DefaultPlanCode || settings.TrialEndsAt == nil {
		t.Fatalf("settings = %+v", settings)
	}

	var subscriptionCount int64
	if err := env.db.Model(&TenantSubscription{}).Count(&subscriptionCount).Error; err != nil {
		t.Fatalf("count subscriptions: %v", err)
	}
	if subscriptionCount != 1 {
		t.Fatalf("subscriptions = %d, want 1", subscriptionCount)
	}
}

func TestRegistrationRejectsDuplicatePhoneAndBadCode(t *testing.T) {
	env := newTestEnv(t)
	env.register(t, "示例科技", "张老板", "13800001111")

	if _, err := env.service.Register(context.Background(), RegisterInput{
		TenantName: "另一家", OwnerName: "李四", Phone: "13800001111",
		Password: "Passw0rd2026", VerificationCode: testVerificationCode,
	}); !apperr.Is(err, "PHONE_ALREADY_REGISTERED") {
		t.Fatalf("duplicate phone error = %v", err)
	}

	if _, err := env.service.Register(context.Background(), RegisterInput{
		TenantName: "另一家", OwnerName: "李四", Phone: "13800002222",
		Password: "Passw0rd2026", VerificationCode: "000000",
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("bad verification code error = %v", err)
	}

	if _, err := env.service.Register(context.Background(), RegisterInput{
		TenantName: "另", OwnerName: "李四", Phone: "13800002222",
		Password: "weak",
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("weak password error = %v", err)
	}
}

func TestLoginAndRefreshRotation(t *testing.T) {
	env := newTestEnv(t)
	env.register(t, "示例科技", "张老板", "13800001111")

	if _, err := env.service.Login(context.Background(), LoginInput{Phone: "13800001111", Password: "wrong-password"}); !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		t.Fatalf("wrong password error = %v", err)
	}
	login, err := env.service.Login(context.Background(), LoginInput{Phone: "13800001111", Password: "Passw0rd2026"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	refreshed, err := env.service.Refresh(context.Background(), login.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if refreshed.AccessToken == "" || refreshed.RefreshToken == login.RefreshToken {
		t.Fatal("refresh did not rotate tokens")
	}
	if _, err := env.service.Refresh(context.Background(), login.RefreshToken); !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		t.Fatalf("reused refresh token error = %v", err)
	}
}

func TestEmployeeRoleCannotReadTenantMembers(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ownerCtx := tenantContextFrom(t, owner)

	invited := env.inviteAndAccept(t, ownerCtx, env.mailer, "invitee@example.com", "13800002222", "员工甲", "employee")

	if err := env.service.Authorize(invited.ctx, "tenant.member.read"); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("employee read members error = %v", err)
	}
	if err := env.service.Authorize(invited.ctx, "attendance.leave.create_self"); err != nil {
		t.Fatalf("employee self permission error = %v", err)
	}
}

type invitedResult struct {
	ctx          context.Context
	user         uint64
	tenant       uint64
	invitationID uint64
	token        string
}

func (e *testEnv) inviteAndAccept(t *testing.T, ownerCtx context.Context, mailer *DevMailer, email, phone, displayName, roleCode string) invitedResult {
	t.Helper()
	actor, err := tenant.FromContext(ownerCtx)
	if err != nil {
		t.Fatalf("tenant context: %v", err)
	}
	role, err := e.store.RoleByCode(ownerCtx, actor.TenantID, roleCode)
	if err != nil {
		t.Fatalf("RoleByCode(%q) error = %v", roleCode, err)
	}
	invitation, err := e.service.CreateInvitation(ownerCtx, CreateInvitationInput{Email: email, RoleID: role.ID})
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v", err)
	}
	message, ok := mailer.LastInvitation()
	if !ok {
		t.Fatal("invitation message was not delivered")
	}

	second := e.register(t, "另一家公司", "受邀者", phone)
	secondUser, err := ids.Decode(ids.User, second.User.ID)
	if err != nil {
		t.Fatalf("decode invited user: %v", err)
	}
	if err := e.service.RequestEmailVerification(context.Background(), secondUser, email); err != nil {
		t.Fatalf("RequestEmailVerification() error = %v", err)
	}
	verification, ok := mailer.LastVerification()
	if !ok {
		t.Fatal("verification code was not delivered")
	}
	if err := e.service.ConfirmEmailVerification(context.Background(), secondUser, email, verification.Code); err != nil {
		t.Fatalf("ConfirmEmailVerification() error = %v", err)
	}
	invitationID, err := ids.Decode(ids.Invitation, invitation.InvitationID)
	if err != nil {
		t.Fatalf("decode invitation: %v", err)
	}
	session, err := e.service.AcceptInvitation(context.Background(), secondUser, AcceptInvitationInput{
		TenantID:     actor.TenantID,
		InvitationID: invitationID,
		Token:        message.Token,
	})
	if err != nil {
		t.Fatalf("AcceptInvitation() error = %v", err)
	}
	if session.ActiveMembership == nil || session.ActiveMembership.TenantID != ids.Encode(ids.Tenant, actor.TenantID) {
		t.Fatalf("accepted session = %+v", session.ActiveMembership)
	}
	if !containsString(session.ActiveMembership.Roles, roleCode) {
		t.Fatalf("accepted roles = %v, want %q", session.ActiveMembership.Roles, roleCode)
	}
	ctx := tenantContextFrom(t, session)
	return invitedResult{ctx: ctx, user: secondUser, tenant: actor.TenantID, invitationID: invitationID, token: message.Token}
}

func TestInvitationTokenCannotBeReused(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ownerCtx := tenantContextFrom(t, owner)
	invited := env.inviteAndAccept(t, ownerCtx, env.mailer, "invitee@example.com", "13800002222", "员工甲", "employee")

	if _, err := env.service.AcceptInvitation(context.Background(), invited.user, AcceptInvitationInput{
		TenantID:     invited.tenant,
		InvitationID: invited.invitationID,
		Token:        invited.token,
	}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("reused invitation error = %v", err)
	}
}

func TestLastOwnerCannotBeDemoted(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ctx := tenantContextFrom(t, owner)
	actor, _ := tenant.FromContext(ctx)
	employeeRole, err := env.store.RoleByCode(ctx, actor.TenantID, "employee")
	if err != nil {
		t.Fatalf("RoleByCode() error = %v", err)
	}
	if err := env.service.SetMembershipRoles(ctx, actor.MembershipID, []uint64{employeeRole.ID}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("last owner demotion error = %v", err)
	}
}

func TestSystemRolePermissionsAreImmutable(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ctx := tenantContextFrom(t, owner)
	actor, _ := tenant.FromContext(ctx)
	role, err := env.store.RoleByCode(ctx, actor.TenantID, "manager")
	if err != nil {
		t.Fatalf("RoleByCode() error = %v", err)
	}
	if _, err := env.service.SetRolePermissions(ctx, role.ID, []string{"tenant.audit.read"}); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("system role mutation error = %v", err)
	}
}

func TestCreateRoleValidatesCatalogAndScopes(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ctx := tenantContextFrom(t, owner)

	if _, err := env.service.CreateRole(ctx, RoleInput{Code: "Bad Code", Name: "x"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid role code error = %v", err)
	}
	if _, err := env.service.CreateRole(ctx, RoleInput{Code: "custom", Name: "自定义", PermissionCodes: []string{"platform.tenant.manage"}}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("unknown permission error = %v", err)
	}
	if _, err := env.service.CreateRole(ctx, RoleInput{Code: "custom", Name: "自定义", DataScopes: []DataScopeInput{{ResourceCode: "employee", ScopeType: "everything"}}}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid scope error = %v", err)
	}
	view, err := env.service.CreateRole(ctx, RoleInput{Code: "custom", Name: "自定义", PermissionCodes: []string{"employee.profile.read"}})
	if err != nil {
		t.Fatalf("CreateRole() error = %v", err)
	}
	if view.IsSystem || len(view.Permissions) != 1 {
		t.Fatalf("created role = %+v", view)
	}
}

func TestTenantIsolationStopsCrossTenantAuthorization(t *testing.T) {
	env := newTestEnv(t)
	first := env.register(t, "甲公司", "甲老板", "13800001111")
	second := env.register(t, "乙公司", "乙老板", "13800002222")
	firstCtx := tenantContextFrom(t, first)
	firstActor, _ := tenant.FromContext(firstCtx)

	secondMembership, err := env.store.MembershipByUser(context.Background(), mustTenantID(t, second), mustUserID(t, second))
	if err != nil {
		t.Fatalf("MembershipByUser() error = %v", err)
	}
	crossCtx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID:     mustTenantID(t, second),
		UserID:       mustUserID(t, second),
		MembershipID: firstActor.MembershipID,
	})
	if err := env.service.Authorize(crossCtx, "tenant.role.write"); err == nil {
		t.Fatal("cross-tenant authorization unexpectedly succeeded")
	}
	if secondMembership.TenantID == firstActor.TenantID {
		t.Fatal("test tenants are not distinct")
	}
}

func TestRefreshRejectsMembershipThatWasSuspended(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ctx := tenantContextFrom(t, owner)
	actor, _ := tenant.FromContext(ctx)
	if err := env.store.UpdateMembershipStatus(nil, actor.TenantID, actor.MembershipID, StatusSuspended); err != nil {
		t.Fatalf("UpdateMembershipStatus() error = %v", err)
	}
	if _, err := env.service.Refresh(context.Background(), owner.RefreshToken); !apperr.Is(err, "AUTHENTICATION_REQUIRED") {
		t.Fatalf("suspended membership refresh error = %v", err)
	}
}

func TestPermissionSnapshotChangesAfterRoleUpdate(t *testing.T) {
	env := newTestEnv(t)
	owner := env.register(t, "示例科技", "张老板", "13800001111")
	ctx := tenantContextFrom(t, owner)
	actor, _ := tenant.FromContext(ctx)
	before, err := env.store.PolicyVersion(context.Background(), actor.TenantID)
	if err != nil {
		t.Fatalf("PolicyVersion() error = %v", err)
	}
	if _, err := env.service.CreateRole(ctx, RoleInput{Code: "helper", Name: "协助", PermissionCodes: []string{"employee.profile.read"}}); err != nil {
		t.Fatalf("CreateRole() error = %v", err)
	}
	after, err := env.store.PolicyVersion(context.Background(), actor.TenantID)
	if err != nil {
		t.Fatalf("PolicyVersion() error = %v", err)
	}
	if before == after {
		t.Fatal("policy version did not change after a role update")
	}
}

func mustTenantID(t *testing.T, session SessionResponse) uint64 {
	t.Helper()
	value, err := ids.Decode(ids.Tenant, session.ActiveMembership.TenantID)
	if err != nil {
		t.Fatalf("decode tenant: %v", err)
	}
	return value
}

func mustUserID(t *testing.T, session SessionResponse) uint64 {
	t.Helper()
	value, err := ids.Decode(ids.User, session.User.ID)
	if err != nil {
		t.Fatalf("decode user: %v", err)
	}
	return value
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// 月度用量必须按 (tenant, 月) 累加而不是覆盖:账单与配额都依赖这个汇总。
func TestAddTenantUsageAccumulatesMonthlyTotals(t *testing.T) {
	env := newTestEnv(t)
	const tenantID uint64 = 4242
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: tenantID})
	first := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	second := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	nextMonth := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	for _, call := range []struct {
		at  time.Time
		in  uint64
		out uint64
	}{
		{first, 100, 20},
		{second, 50, 5},
		{nextMonth, 7, 3},
	} {
		if err := env.service.AddTenantUsage(ctx, tenantID, call.at, call.in, call.out); err != nil {
			t.Fatalf("add usage: %v", err)
		}
	}

	var rows []TenantUsageMonthly
	if err := env.db.Where("tenant_id = ?", tenantID).Order("period_start").Find(&rows).Error; err != nil {
		t.Fatalf("load usage: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (one per month)", len(rows))
	}
	if rows[0].AIRuns != 2 || rows[0].AIInputTokens != 150 || rows[0].AIOutputTokens != 25 {
		t.Fatalf("november = %+v", rows[0])
	}
	if rows[1].AIRuns != 1 || rows[1].AIInputTokens != 7 {
		t.Fatalf("december = %+v", rows[1])
	}
}
