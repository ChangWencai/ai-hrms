package auth

import (
	"context"
	"testing"
	"time"
)

// TestMemoryVerificationStoreLimitsAttempts 验证内存实现与 Redis 实现的语义一致:
// 错误尝试达到上限后验证码作废,避免六位验证码被逐个枚举。
func TestMemoryVerificationStoreLimitsAttempts(t *testing.T) {
	store := NewMemoryVerificationStore(nil)
	ctx := context.Background()
	key := "verify:test"
	correct := HashToken("123456")
	if err := store.SaveCode(ctx, key, correct, 10*time.Minute); err != nil {
		t.Fatalf("save: %v", err)
	}
	for attempt := 1; attempt < maxVerificationAttempts; attempt++ {
		ok, err := store.ConsumeCode(ctx, key, HashToken("000000"))
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if ok {
			t.Fatalf("attempt %d 不应通过", attempt)
		}
	}
	if ok, err := store.ConsumeCode(ctx, key, HashToken("000000")); err != nil || ok {
		t.Fatalf("达到上限的尝试应被拒绝: ok=%v err=%v", ok, err)
	}
	// 验证码已作废,正确的验证码也不能再通过。
	if ok, _ := store.ConsumeCode(ctx, key, correct); ok {
		t.Fatal("作废后正确验证码也不应通过")
	}
}

// TestMemoryVerificationStoreAcceptsCorrectCode 验证正常路径可用且只能用一次。
func TestMemoryVerificationStoreAcceptsCorrectCode(t *testing.T) {
	store := NewMemoryVerificationStore(nil)
	ctx := context.Background()
	key := "verify:ok"
	correct := HashToken("654321")
	if err := store.SaveCode(ctx, key, correct, 10*time.Minute); err != nil {
		t.Fatalf("save: %v", err)
	}
	if ok, err := store.ConsumeCode(ctx, key, correct); err != nil || !ok {
		t.Fatalf("正确验证码应通过: ok=%v err=%v", ok, err)
	}
	if ok, _ := store.ConsumeCode(ctx, key, correct); ok {
		t.Fatal("验证码不应可重复使用")
	}
}

// TestMemoryVerificationStoreExpires 验证过期验证码被拒绝。
func TestMemoryVerificationStoreExpires(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryVerificationStore(func() time.Time { return now })
	ctx := context.Background()
	key := "verify:expired"
	correct := HashToken("111111")
	if err := store.SaveCode(ctx, key, correct, time.Minute); err != nil {
		t.Fatalf("save: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if ok, _ := store.ConsumeCode(ctx, key, correct); ok {
		t.Fatal("过期验证码不应通过")
	}
}
