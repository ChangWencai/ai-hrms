package guard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

const (
	tokenTenant = uint64(501)
	otherTenant = uint64(999)
	userID      = uint64(7001)
	memberID    = uint64(7002)
)

type stubVerifier struct {
	claims auth.AccessClaims
	err    error
}

func (s stubVerifier) VerifyAccessToken(string) (auth.AccessClaims, error) {
	if s.err != nil {
		return auth.AccessClaims{}, s.err
	}
	return s.claims, nil
}

type stubMembership struct {
	tenant tenant.Context
	err    error
	calls  int
}

func (s *stubMembership) ValidateMembership(context.Context, auth.AccessClaims) (tenant.Context, error) {
	s.calls++
	if s.err != nil {
		return tenant.Context{}, s.err
	}
	return s.tenant, nil
}

type stubPlatform struct{ err error }

func (s stubPlatform) ValidatePlatformOperator(context.Context, uint64) error { return s.err }

type stubAuthorizer struct{ err error }

func (s stubAuthorizer) Authorize(context.Context, string) error { return s.err }

func tenantClaims() auth.AccessClaims {
	return auth.AccessClaims{Kind: auth.AccessToken, UserID: userID, MembershipID: memberID, TenantID: tokenTenant}
}

// run applies the middleware chain and returns the recorded status code.
func run(t *testing.T, chain []Middleware, request *http.Request, reached *bool) int {
	t.Helper()
	handler := func(w http.ResponseWriter, r *http.Request) {
		if reached != nil {
			*reached = true
		}
		w.WriteHeader(http.StatusOK)
	}
	for index := len(chain) - 1; index >= 0; index-- {
		handler = chain[index](handler)
	}
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	return recorder.Code
}

func TestAuthenticateRejectsMissingOrInvalidToken(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/v1/session", nil)
	if status := run(t, []Middleware{Authenticate(stubVerifier{claims: tenantClaims()})}, request, nil); status != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d", status)
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/session", nil)
	request.Header.Set("Authorization", "Bearer broken")
	if status := run(t, []Middleware{Authenticate(stubVerifier{err: apperr.AuthenticationRequired})}, request, nil); status != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d", status)
	}
	// A prefixed but malformed header must not be treated as a token.
	request = httptest.NewRequest(http.MethodGet, "/v1/session", nil)
	request.Header.Set("Authorization", "Basic abc")
	if status := run(t, []Middleware{Authenticate(stubVerifier{claims: tenantClaims()})}, request, nil); status != http.StatusUnauthorized {
		t.Fatalf("non-bearer status = %d", status)
	}
}

func TestAuthorizeInstallsVerifiedTenantContext(t *testing.T) {
	validator := &stubMembership{tenant: tenant.Context{TenantID: tokenTenant, UserID: userID, MembershipID: memberID}}
	var captured tenant.Context
	handler := func(w http.ResponseWriter, r *http.Request) {
		verified, err := tenant.FromContext(r.Context())
		if err != nil {
			t.Errorf("tenant context: %v", err)
			return
		}
		captured = verified
		w.WriteHeader(http.StatusOK)
	}
	request := httptest.NewRequest(http.MethodGet, "/v1/tenants/x/employees", nil)
	request = request.WithContext(WithPrincipal(request.Context(), Principal{
		UserID: userID, MembershipID: memberID, TenantID: tokenTenant,
	}))
	recorder := httptest.NewRecorder()
	Authorize(validator)(handler)(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if captured.TenantID != tokenTenant || captured.MembershipID != memberID {
		t.Fatalf("captured tenant context = %+v", captured)
	}
	if validator.calls != 1 {
		t.Fatalf("membership validator calls = %d", validator.calls)
	}
}

func TestAuthorizeRejectsPlatformTokenOnTenantRoute(t *testing.T) {
	validator := &stubMembership{tenant: tenant.Context{TenantID: tokenTenant}}
	request := httptest.NewRequest(http.MethodGet, "/v1/tenants/x/employees", nil)
	request = request.WithContext(WithPrincipal(request.Context(), Principal{Platform: true}))
	reached := false
	if status := run(t, []Middleware{Authorize(validator)}, request, &reached); status != http.StatusUnauthorized || reached {
		t.Fatalf("platform token on tenant route = %d reached=%v", status, reached)
	}
	if validator.calls != 0 {
		t.Fatal("platform tokens must not reach membership validation")
	}
}

func TestTenantPathBlocksCrossTenantAccess(t *testing.T) {
	contextRouter := func(tenantID uint64) *http.Request {
		encoded := ids.Encode(ids.Tenant, tenantID)
		request := httptest.NewRequest(http.MethodGet, "/v1/tenants/"+encoded+"/employees", nil)
		request = request.WithContext(tenant.WithContext(request.Context(), verifiedContext()))
		// Path variables are normally populated by the router; inject them here.
		return pathvar.WithVars(request, map[string]string{"tenantId": encoded})
	}
	// Same tenant passes; a different tenant in the path is rejected.
	reached := false
	if status := run(t, []Middleware{TenantPath()}, contextRouter(tokenTenant), &reached); status != http.StatusOK || !reached {
		t.Fatalf("same tenant = %d reached=%v", status, reached)
	}
	reached = false
	if status := run(t, []Middleware{TenantPath()}, contextRouter(otherTenant), &reached); status != http.StatusForbidden || reached {
		t.Fatalf("cross tenant = %d reached=%v", status, reached)
	}
	// An unparsable tenant segment is rejected as well.
	request := httptest.NewRequest(http.MethodGet, "/v1/tenants/not-an-id/employees", nil)
	request = request.WithContext(tenant.WithContext(request.Context(), tenant.Context{TenantID: tokenTenant}))
	request = pathvar.WithVars(request, map[string]string{"tenantId": "not-an-id"})
	reached = false
	if status := run(t, []Middleware{TenantPath()}, request, &reached); status == http.StatusOK || reached {
		t.Fatalf("invalid tenant path = %d reached=%v", status, reached)
	}
}

func TestRequirePermissionPropagatesDenial(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/v1/tenants/x/employees", nil)
	reached := false
	status := run(t, []Middleware{RequirePermission(stubAuthorizer{err: apperr.PermissionDenied}, "org.department.read")}, request, &reached)
	if status != http.StatusForbidden || reached {
		t.Fatalf("denied permission = %d reached=%v", status, reached)
	}
	reached = false
	if status := run(t, []Middleware{RequirePermission(stubAuthorizer{}, "org.department.read")}, request, &reached); status != http.StatusOK || !reached {
		t.Fatalf("allowed permission = %d reached=%v", status, reached)
	}
}

// verifiedContext builds a complete verified tenant context; FromContext requires
// tenant, user and membership identifiers to all be present.
func verifiedContext() tenant.Context {
	return tenant.Context{TenantID: tokenTenant, UserID: userID, MembershipID: memberID}
}

func TestAuthorizePlatformRequiresOperator(t *testing.T) {
	route := func(platform bool) *http.Request {
		request := httptest.NewRequest(http.MethodGet, "/v1/platform/tenants", nil)
		return request.WithContext(WithPrincipal(request.Context(), Principal{UserID: userID, Platform: platform}))
	}
	// Tenant tokens must not reach platform routes.
	reached := false
	if status := run(t, []Middleware{AuthorizePlatform(stubPlatform{})}, route(false), &reached); status != http.StatusForbidden || reached {
		t.Fatalf("tenant token on platform route = %d reached=%v", status, reached)
	}
	// A platform token whose operator record was revoked is rejected.
	reached = false
	if status := run(t, []Middleware{AuthorizePlatform(stubPlatform{err: apperr.PermissionDenied})}, route(true), &reached); status != http.StatusForbidden || reached {
		t.Fatalf("revoked operator = %d reached=%v", status, reached)
	}
	// A valid operator passes.
	reached = false
	if status := run(t, []Middleware{AuthorizePlatform(stubPlatform{})}, route(true), &reached); status != http.StatusOK || !reached {
		t.Fatalf("platform operator = %d reached=%v", status, reached)
	}
}
