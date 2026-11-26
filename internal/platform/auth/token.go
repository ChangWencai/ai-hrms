// Package auth issues and verifies session credentials. Access tokens are
// short-lived HS256 JWTs; refresh tokens are opaque, rotating secrets stored
// only as hashes. No token value is ever written to logs.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"github.com/golang-jwt/jwt/v4"
)

// TokenKind distinguishes tenant-member sessions from platform operator sessions.
type TokenKind string

const (
	// AccessToken is a tenant-member access token.
	AccessToken TokenKind = "access"
	// PlatformToken is a platform operator access token.
	PlatformToken TokenKind = "platform"
	// UserToken is a global user token without a tenant membership.
	UserToken TokenKind = "user"
)

var (
	// ErrInvalidToken is returned for any unusable access token.
	ErrInvalidToken = errors.New("invalid access token")
	// ErrExpiredToken is returned for an expired access token.
	ErrExpiredToken = errors.New("expired access token")
)

// AccessClaims is the verified identity carried by an access token.
type AccessClaims struct {
	Kind          TokenKind
	UserID        uint64
	MembershipID  uint64
	TenantID      uint64
	PolicyVersion string
	TokenID       string
	IssuedAt      time.Time
	ExpiresAt     time.Time
}

type tokenClaims struct {
	Kind          string `json:"kind"`
	UserID        string `json:"uid"`
	MembershipID  string `json:"mid,omitempty"`
	TenantID      string `json:"tid,omitempty"`
	PolicyVersion string `json:"pv,omitempty"`
	jwt.RegisteredClaims
}

// Issuer signs and verifies access tokens.
type Issuer struct {
	key       []byte
	accessTTL time.Duration
	now       func() time.Time
	nextID    func() (uint64, error)
}

// NewIssuer builds a token issuer. The signing key must be at least 32 bytes.
func NewIssuer(signingKey []byte, accessTTL time.Duration, nextID func() (uint64, error)) (*Issuer, error) {
	if len(signingKey) < 32 {
		return nil, errors.New("token signing key must be at least 32 bytes")
	}
	if accessTTL <= 0 {
		return nil, errors.New("access token TTL must be positive")
	}
	if nextID == nil {
		return nil, errors.New("token ID generator is required")
	}
	return &Issuer{key: append([]byte(nil), signingKey...), accessTTL: accessTTL, now: time.Now, nextID: nextID}, nil
}

// NewIssuerWithClock builds a token issuer with an injectable clock for tests.
func NewIssuerWithClock(signingKey []byte, accessTTL time.Duration, nextID func() (uint64, error), now func() time.Time) (*Issuer, error) {
	issuer, err := NewIssuer(signingKey, accessTTL, nextID)
	if err != nil {
		return nil, err
	}
	if now == nil {
		return nil, errors.New("clock is required")
	}
	issuer.now = now
	return issuer, nil
}

// IssueAccess signs a tenant-member access token.
func (i *Issuer) IssueAccess(userID, membershipID, tenantID uint64, policyVersion string) (string, time.Time, error) {
	if userID == 0 || membershipID == 0 || tenantID == 0 {
		return "", time.Time{}, errors.New("access token requires a verified user, membership and tenant")
	}
	return i.issue(AccessToken, userID, membershipID, tenantID, policyVersion)
}

// IssueUser signs a global user token for tenant-independent operations such
// as accepting an invitation or choosing a tenant.
func (i *Issuer) IssueUser(userID uint64, policyVersion string) (string, time.Time, error) {
	if userID == 0 {
		return "", time.Time{}, errors.New("user token requires a user")
	}
	return i.issue(UserToken, userID, 0, 0, policyVersion)
}

// IssuePlatform signs a platform operator access token.
func (i *Issuer) IssuePlatform(userID uint64, policyVersion string) (string, time.Time, error) {
	if userID == 0 {
		return "", time.Time{}, errors.New("platform token requires a user")
	}
	return i.issue(PlatformToken, userID, 0, 0, policyVersion)
}

func (i *Issuer) issue(kind TokenKind, userID, membershipID, tenantID uint64, policyVersion string) (string, time.Time, error) {
	tokenID, err := i.nextID()
	if err != nil {
		return "", time.Time{}, errors.New("could not allocate token ID")
	}
	issuedAt := i.now().UTC()
	expiresAt := issuedAt.Add(i.accessTTL)
	claims := tokenClaims{
		Kind:          string(kind),
		UserID:        strconv.FormatUint(userID, 10),
		MembershipID:  encodeOptionalID(membershipID),
		TenantID:      encodeOptionalID(tenantID),
		PolicyVersion: policyVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        strconv.FormatUint(tokenID, 10),
			Subject:   strconv.FormatUint(userID, 10),
			IssuedAt:  jwt.NewNumericDate(issuedAt),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			Issuer:    "aihr",
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.key)
	if err != nil {
		return "", time.Time{}, errors.New("could not sign access token")
	}
	return signed, expiresAt, nil
}

func encodeOptionalID(value uint64) string {
	if value == 0 {
		return ""
	}
	return strconv.FormatUint(value, 10)
}

// VerifyAccessToken validates the signature, expiry and claim shape.
func (i *Issuer) VerifyAccessToken(raw string) (AccessClaims, error) {
	if raw == "" {
		return AccessClaims{}, apperr.AuthenticationRequired
	}
	claims := &tokenClaims{}
	parsed, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, ErrInvalidToken
		}
		return i.key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithoutClaimsValidation())
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return AccessClaims{}, ErrExpiredToken
		}
		return AccessClaims{}, ErrInvalidToken
	}
	_ = parsed
	result, err := claims.toAccessClaims(i.now())
	if err != nil {
		if errors.Is(err, ErrExpiredToken) {
			return AccessClaims{}, ErrExpiredToken
		}
		return AccessClaims{}, ErrInvalidToken
	}
	return result, nil
}

func (c *tokenClaims) toAccessClaims(now time.Time) (AccessClaims, error) {
	kind := TokenKind(c.Kind)
	if kind != AccessToken && kind != PlatformToken && kind != UserToken {
		return AccessClaims{}, ErrInvalidToken
	}
	userID, err := strconv.ParseUint(c.UserID, 10, 64)
	if err != nil || userID == 0 {
		return AccessClaims{}, ErrInvalidToken
	}
	result := AccessClaims{Kind: kind, UserID: userID, PolicyVersion: c.PolicyVersion}
	if c.MembershipID != "" {
		if result.MembershipID, err = strconv.ParseUint(c.MembershipID, 10, 64); err != nil {
			return AccessClaims{}, ErrInvalidToken
		}
	}
	if c.TenantID != "" {
		if result.TenantID, err = strconv.ParseUint(c.TenantID, 10, 64); err != nil {
			return AccessClaims{}, ErrInvalidToken
		}
	}
	if kind == AccessToken && (result.MembershipID == 0 || result.TenantID == 0) {
		return AccessClaims{}, ErrInvalidToken
	}
	if kind != AccessToken && (result.MembershipID != 0 || result.TenantID != 0) {
		return AccessClaims{}, ErrInvalidToken
	}
	if c.ID == "" {
		return AccessClaims{}, ErrInvalidToken
	}
	result.TokenID = c.ID
	if c.IssuedAt != nil {
		result.IssuedAt = c.IssuedAt.UTC()
	}
	if c.ExpiresAt == nil {
		return AccessClaims{}, ErrInvalidToken
	}
	result.ExpiresAt = c.ExpiresAt.UTC()
	if !now.UTC().Before(result.ExpiresAt) {
		return AccessClaims{}, ErrExpiredToken
	}
	return result, nil
}

// NewRefreshToken returns a fresh opaque refresh token and its storage hash.
func NewRefreshToken() (token string, tokenHash string, err error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", "", errors.New("could not generate refresh token")
	}
	token = base64.RawURLEncoding.EncodeToString(buffer)
	return token, HashToken(token), nil
}

// HashToken derives the storage digest for an opaque token.
func HashToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
