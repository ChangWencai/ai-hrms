package auth

import (
	"errors"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

func testIssuer(t *testing.T, now func() time.Time) *Issuer {
	t.Helper()
	counter := uint64(0)
	issuer, err := NewIssuerWithClock(make([]byte, 32), 15*time.Minute, func() (uint64, error) {
		counter++
		return counter, nil
	}, now)
	if err != nil {
		t.Fatalf("NewIssuerWithClock() error = %v", err)
	}
	return issuer
}

func TestIssueAndVerifyAccessToken(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	issuer := testIssuer(t, func() time.Time { return now })
	token, expiresAt, err := issuer.IssueAccess(11, 15, 7, "2026-11-01")
	if err != nil {
		t.Fatalf("IssueAccess() error = %v", err)
	}
	if !expiresAt.Equal(now.Add(15 * time.Minute)) {
		t.Fatalf("expiresAt = %v", expiresAt)
	}
	claims, err := issuer.VerifyAccessToken(token)
	if err != nil {
		t.Fatalf("VerifyAccessToken() error = %v", err)
	}
	if claims.UserID != 11 || claims.MembershipID != 15 || claims.TenantID != 7 {
		t.Fatalf("claims = %+v", claims)
	}
	if claims.Kind != AccessToken || claims.PolicyVersion != "2026-11-01" || claims.TokenID == "" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	issuer := testIssuer(t, func() time.Time { return now })
	token, _, err := issuer.IssueAccess(11, 15, 7, "v1")
	if err != nil {
		t.Fatalf("IssueAccess() error = %v", err)
	}
	now = now.Add(16 * time.Minute)
	if _, err := issuer.VerifyAccessToken(token); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("VerifyAccessToken() error = %v, want expired", err)
	}
}

func TestTamperedOrForeignTokenIsRejected(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	issuer := testIssuer(t, func() time.Time { return now })
	token, _, err := issuer.IssueAccess(11, 15, 7, "v1")
	if err != nil {
		t.Fatalf("IssueAccess() error = %v", err)
	}
	tampered := token[:len(token)-2] + "xy"
	if _, err := issuer.VerifyAccessToken(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("tampered token error = %v, want invalid", err)
	}

	other := testIssuer(t, func() time.Time { return now })
	otherToken, _, err := other.IssueAccess(11, 15, 7, "v1")
	if err != nil {
		t.Fatalf("IssueAccess() error = %v", err)
	}
	foreign, err := NewIssuerWithClock(make([]byte, 32), 15*time.Minute, func() (uint64, error) { return 1, nil }, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewIssuerWithClock() error = %v", err)
	}
	foreignWithDifferentKey, err := newIssuerWithKey(t, []byte("a-different-signing-key-that-is-32b"), func() time.Time { return now })
	if err != nil {
		t.Fatalf("newIssuerWithKey() error = %v", err)
	}
	_ = otherToken
	_ = foreign
	if _, err := foreignWithDifferentKey.VerifyAccessToken(token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("foreign key token error = %v, want invalid", err)
	}
}

func newIssuerWithKey(t *testing.T, key []byte, now func() time.Time) (*Issuer, error) {
	t.Helper()
	counter := uint64(0)
	return NewIssuerWithClock(key, 15*time.Minute, func() (uint64, error) {
		counter++
		return counter, nil
	}, now)
}

func TestPlatformTokenHasNoTenantIdentity(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	issuer := testIssuer(t, func() time.Time { return now })
	token, _, err := issuer.IssuePlatform(3, "platform-v1")
	if err != nil {
		t.Fatalf("IssuePlatform() error = %v", err)
	}
	claims, err := issuer.VerifyAccessToken(token)
	if err != nil {
		t.Fatalf("VerifyAccessToken() error = %v", err)
	}
	if claims.Kind != PlatformToken || claims.TenantID != 0 || claims.MembershipID != 0 {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestRefreshTokenHashing(t *testing.T) {
	token, hash, err := NewRefreshToken()
	if err != nil {
		t.Fatalf("NewRefreshToken() error = %v", err)
	}
	if token == "" || len(hash) != 64 {
		t.Fatalf("token/hash = %q/%q", token, hash)
	}
	if HashToken(token) != hash {
		t.Fatal("HashToken is not deterministic")
	}
	other, _, err := NewRefreshToken()
	if err != nil {
		t.Fatalf("NewRefreshToken() error = %v", err)
	}
	if other == token {
		t.Fatal("refresh tokens are not unique")
	}
}

func TestVerifyAccessTokenRequiresTokenValue(t *testing.T) {
	issuer := testIssuer(t, time.Now)
	if _, err := issuer.VerifyAccessToken(""); err == nil {
		t.Fatal("VerifyAccessToken accepted an empty token")
	}
	if _, err := issuer.VerifyAccessToken("not-a-token"); err == nil {
		t.Fatal("VerifyAccessToken accepted an invalid token")
	}
	_ = apperr.AuthenticationRequired
}
