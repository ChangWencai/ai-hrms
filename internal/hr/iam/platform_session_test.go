package iam

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/guard"
	"example.com/aihr/hrms/internal/platform/httpx"
)

func TestPlatformSessionAndUsage(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	const phone = "13800139000"
	member := env.register(t, "平台测试企业", "运营", phone)
	if ok, err := env.store.BootstrapPlatformAdmin(ctx, env.service.cipher.LookupHash(phone)); !ok || err != nil {
		t.Fatalf("grant platform role: %v, %v", ok, err)
	}
	issued, err := env.service.Login(ctx, LoginInput{Phone: phone, Password: "Passw0rd2026"})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := env.service.issuer.VerifyAccessToken(issued.AccessToken)
	if err != nil || claims.Kind != auth.PlatformToken || claims.TenantID != 0 || claims.MembershipID != 0 {
		t.Fatalf("platform token: %+v, %v", claims, err)
	}
	handlers, err := NewHandlers(env.service)
	if err != nil {
		t.Fatal(err)
	}
	request := func(handler http.HandlerFunc, token, path string, vars map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httpx.SetPathParams(httptest.NewRequest(http.MethodGet, path, nil), vars)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		guard.Authenticate(env.service.issuer)(handler)(w, r)
		return w
	}
	w := request(handlers.Session, issued.AccessToken, "/v1/session", nil)
	var session SessionResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &session) != nil || session.IdentityType != "platform" ||
		session.ActiveMembership != nil || len(session.Memberships) != 1 || session.AccessToken != "" || session.Permissions == nil ||
		!slices.Contains(session.Permissions.Codes, "platform.usage.read") || slices.Contains(session.Permissions.Codes, "tenant.ai_config.write") {
		t.Fatalf("platform session: %d %s", w.Code, w.Body)
	}

	tenantID := mustTenantID(t, member)
	if err := env.db.Create(&TenantUsageMonthly{
		TenantID: tenantID, ID: 1, PeriodStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		ActiveEmployees: 2, AIRuns: 3, AIInputTokens: 100, AIOutputTokens: 20, ParsedDocuments: 4, FileBytes: 8192,
	}).Error; err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"tenantId": member.ActiveMembership.TenantID}
	list := guard.AuthorizePlatform(env.service)(handlers.ListPlatformTenants)
	w = request(list, issued.AccessToken, "/v1/platform/tenants?pageSize=1", nil)
	var tenants httpx.List[PlatformTenantView]
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &tenants) != nil || len(tenants.Items) != 1 ||
		tenants.Items[0].PlanCode != DefaultPlanCode || tenants.Items[0].TrialEndsAt == nil || tenants.Page.PageSize != 1 {
		t.Fatalf("platform tenant page: %d %s", w.Code, w.Body)
	}
	usage := guard.AuthorizePlatform(env.service)(handlers.GetPlatformTenantUsage)
	w = request(usage, issued.AccessToken, "/v1/platform/tenants/tenant/usage", vars)
	var totals PlatformUsageView
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &totals) != nil || totals.PeriodStart != "2026-11-01" || totals.AIRuns != 3 || totals.FileBytes != 8192 {
		t.Fatalf("platform usage: %d %s", w.Code, w.Body)
	}
	if w := request(usage, member.AccessToken, "/v1/platform/tenants/tenant/usage", vars); w.Code != http.StatusForbidden {
		t.Fatalf("member accessed platform: %d", w.Code)
	}
	if w := request(guard.Authorize(env.service)(handlers.GetAISettings), issued.AccessToken, "/v1/tenants/tenant/settings/ai", vars); w.Code != http.StatusUnauthorized {
		t.Fatalf("platform accessed tenant settings: %d", w.Code)
	}

	switched, err := env.service.SwitchTenant(ctx, claims.UserID, tenantID)
	if err != nil || switched.IdentityType != "member" || switched.ActiveMembership == nil {
		t.Fatalf("switch to a verified membership: %+v %v", switched, err)
	}
	rotated, err := env.service.Refresh(ctx, issued.RefreshToken)
	if err != nil || rotated.IdentityType != "platform" || rotated.RefreshToken == issued.RefreshToken || rotated.ActiveMembership != nil {
		t.Fatalf("rotate platform session: %+v %v", rotated, err)
	}
	if err := env.db.Model(&PlatformRole{}).Where("code = ?", platformAdminRole).Update("status", StatusSuspended).Error; err != nil {
		t.Fatal(err)
	}
	if w := request(handlers.Session, rotated.AccessToken, "/v1/session", nil); w.Code != http.StatusForbidden {
		t.Fatalf("revoked role restored platform session: %d", w.Code)
	}
	if _, err := env.service.Refresh(ctx, rotated.RefreshToken); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("revoked role refreshed platform session: %v", err)
	}
}
