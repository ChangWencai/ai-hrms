package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPasswordHashingAndVerification(t *testing.T) {
	hash, err := HashPassword("correct-horse-1")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if hash == "correct-horse-1" {
		t.Fatal("password was not hashed")
	}
	if !VerifyPassword(hash, "correct-horse-1") {
		t.Fatal("VerifyPassword() rejected the correct password")
	}
	if VerifyPassword(hash, "wrong-password-1") {
		t.Fatal("VerifyPassword() accepted the wrong password")
	}
	if VerifyPassword("", "x") {
		t.Fatal("VerifyPassword() accepted an empty hash")
	}
}

func TestPasswordPolicy(t *testing.T) {
	if err := ValidatePasswordPolicy("short1"); err == nil {
		t.Fatal("policy accepted a short password")
	}
	if err := ValidatePasswordPolicy("alllettersonly"); err == nil {
		t.Fatal("policy accepted a password without digits")
	}
	if err := ValidatePasswordPolicy("1234567890123"); err == nil {
		t.Fatal("policy accepted a password without letters")
	}
	if err := ValidatePasswordPolicy("long-enough-1"); err != nil {
		t.Fatalf("policy rejected a valid password: %v", err)
	}
}

func TestMemorySessionStoreLifecycle(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	store := NewMemorySessionStore(func() time.Time { return now })
	tokenHash := HashToken("refresh-token")
	session := Session{UserID: 1, MembershipID: 2, TenantID: 3, ExpiresAt: now.Add(time.Hour)}
	if err := store.Save(context.Background(), tokenHash, session); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.Get(context.Background(), tokenHash)
	if err != nil || loaded.MembershipID != 2 {
		t.Fatalf("Get() = %+v, %v", loaded, err)
	}
	now = now.Add(2 * time.Hour)
	if _, err := store.Get(context.Background(), tokenHash); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Get() expired error = %v", err)
	}
	if err := store.Delete(context.Background(), tokenHash); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
}
