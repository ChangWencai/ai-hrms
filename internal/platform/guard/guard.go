// Package guard provides authentication and authorization middleware that turns
// verified access tokens into an immutable tenant context. Routes only receive
// a tenant context after both the token and the live membership were verified.
package guard

import (
	"context"
	"net/http"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/auth"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// Middleware matches the shared HTTP middleware signature.
type Middleware = httpx.Middleware

// Principal is the token-derived actor identity before membership validation.
type Principal struct {
	UserID        uint64
	MembershipID  uint64
	TenantID      uint64
	PolicyVersion string
	Platform      bool
	UserScoped    bool
}

type principalKey struct{}

// WithPrincipal stores the token principal on the context.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// PrincipalFrom reads the token principal from a context.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

// TokenVerifier verifies access tokens.
type TokenVerifier interface {
	VerifyAccessToken(token string) (auth.AccessClaims, error)
}

// MembershipValidator re-verifies the live membership on every request.
type MembershipValidator interface {
	ValidateMembership(ctx context.Context, claims auth.AccessClaims) (tenant.Context, error)
}

// PlatformValidator verifies platform operator status.
type PlatformValidator interface {
	ValidatePlatformOperator(ctx context.Context, userID uint64) error
}

// Authenticate verifies the bearer token and stores the principal.
func Authenticate(verifier TokenVerifier) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			raw := bearerToken(r)
			if raw == "" {
				httpx.WriteError(w, r, apperr.AuthenticationRequired)
				return
			}
			claims, err := verifier.VerifyAccessToken(raw)
			if err != nil {
				httpx.WriteError(w, r, apperr.AuthenticationRequired.WithDetail("登录凭据无效或已过期。"))
				return
			}
			principal := Principal{
				UserID:        claims.UserID,
				MembershipID:  claims.MembershipID,
				TenantID:      claims.TenantID,
				PolicyVersion: claims.PolicyVersion,
				Platform:      claims.Kind == auth.PlatformToken,
			}
			next(w, r.WithContext(WithPrincipal(r.Context(), principal)))
		}
	}
}

func bearerToken(r *http.Request) string {
	value := r.Header.Get("Authorization")
	if len(value) < 7 || value[0:7] != "Bearer " {
		return ""
	}
	return value[7:]
}

// Authorize verifies the live tenant membership and installs the tenant context.
func Authorize(validator MembershipValidator) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFrom(r.Context())
			if !ok || principal.Platform {
				httpx.WriteError(w, r, apperr.AuthenticationRequired)
				return
			}
			verified, err := validator.ValidateMembership(r.Context(), auth.AccessClaims{
				Kind:          auth.AccessToken,
				UserID:        principal.UserID,
				MembershipID:  principal.MembershipID,
				TenantID:      principal.TenantID,
				PolicyVersion: principal.PolicyVersion,
			})
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			metadata := httpx.MetadataFrom(r.Context())
			if verified.RequestID == "" {
				verified.RequestID = metadata.RequestID
			}
			if verified.TraceID == "" {
				verified.TraceID = metadata.TraceID
			}
			next(w, r.WithContext(tenant.WithContext(r.Context(), verified)))
		}
	}
}

// AuthorizePlatform verifies platform operator status and clears tenant identity.
func AuthorizePlatform(validator PlatformValidator) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFrom(r.Context())
			if !ok || !principal.Platform {
				httpx.WriteError(w, r, apperr.PermissionDenied)
				return
			}
			if err := validator.ValidatePlatformOperator(r.Context(), principal.UserID); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			next(w, r)
		}
	}
}

// TenantPath enforces that the path tenant matches the token tenant.
func TenantPath() Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			tenantContext, err := tenant.FromContext(r.Context())
			if err != nil {
				httpx.WriteError(w, r, apperr.AuthenticationRequired)
				return
			}
			raw := httpx.PathParam(r, "tenantId")
			if raw == "" {
				next(w, r)
				return
			}
			pathTenant, ok := decodeTenant(raw)
			if !ok || pathTenant != tenantContext.TenantID {
				httpx.WriteError(w, r, apperr.PermissionDenied)
				return
			}
			next(w, r)
		}
	}
}

// RequirePermission checks a permission code against an authorization service.
func RequirePermission(authorizer Authorizer, code string) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := authorizer.Authorize(r.Context(), code); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			next(w, r)
		}
	}
}

// Authorizer evaluates a permission code for the current tenant context.
type Authorizer interface {
	Authorize(ctx context.Context, permissionCode string) error
}

func decodeTenant(raw string) (uint64, bool) {
	value, err := ids.Decode(ids.Tenant, raw)
	if err != nil {
		return 0, false
	}
	return value, true
}
