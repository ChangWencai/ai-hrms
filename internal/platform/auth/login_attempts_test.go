package auth

import (
	"context"
	"testing"
	"time"
)

// TestMemoryLoginAttemptStoreLocksAfterLimit 验证连续失败达到上限后计数保持,
// 调用方据此拒绝后续登录。
func TestMemoryLoginAttemptStoreLocksAfterLimit(t *testing.T) {
	store := NewMemoryLoginAttemptStore(nil)
	ctx := context.Background()
	key := "login:failures:abc"
	for attempt := 1; attempt <= MaxLoginFailures; attempt++ {
		count, err := store.RegisterFailure(ctx, key)
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if count != attempt {
			t.Fatalf("attempt %d 计数错误: %d", attempt, count)
		}
	}
	failures, err := store.Failures(ctx, key)
	if err != nil || failures != MaxLoginFailures {
		t.Fatalf("failures = %d, err = %v", failures, err)
	}
}

// TestMemoryLoginAttemptStoreClearOnSuccess 验证登录成功后会清除计数。
func TestMemoryLoginAttemptStoreClearOnSuccess(t *testing.T) {
	store := NewMemoryLoginAttemptStore(nil)
	ctx := context.Background()
	key := "login:failures:abc"
	if _, err := store.RegisterFailure(ctx, key); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := store.Clear(ctx, key); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if failures, _ := store.Failures(ctx, key); failures != 0 {
		t.Fatalf("清除后应为 0, got %d", failures)
	}
}

// TestMemoryLoginAttemptStoreWindowExpires 验证锁定窗口过期后计数归零。
func TestMemoryLoginAttemptStoreWindowExpires(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryLoginAttemptStore(func() time.Time { return now })
	ctx := context.Background()
	key := "login:failures:abc"
	if _, err := store.RegisterFailure(ctx, key); err != nil {
		t.Fatalf("register: %v", err)
	}
	now = now.Add(LockoutWindow + time.Minute)
	if failures, _ := store.Failures(ctx, key); failures != 0 {
		t.Fatalf("窗口过期后应为 0, got %d", failures)
	}
	// 过期后重新计数应从 1 开始。
	if count, _ := store.RegisterFailure(ctx, key); count != 1 {
		t.Fatalf("过期后第一次失败应为 1, got %d", count)
	}
}
