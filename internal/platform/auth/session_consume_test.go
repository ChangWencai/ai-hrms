package auth

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestMemorySessionStoreConsumeIsExclusive 验证并发消费同一刷新令牌时只有一个成功，
// 否则同一令牌会换出多个有效会话（刷新令牌双花）。
func TestMemorySessionStoreConsumeIsExclusive(t *testing.T) {
	store := NewMemorySessionStore(nil)
	ctx := context.Background()
	hash := HashToken("refresh-token")
	if err := store.Save(ctx, hash, Session{UserID: 7, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatalf("save: %v", err)
	}
	const workers = 8
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		success int
	)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			if _, err := store.Consume(ctx, hash); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("并发消费应只有 1 次成功, got %d", success)
	}
}

// TestMemorySessionStoreConsumeRejectsExpired 验证过期的刷新会话不能被消费。
func TestMemorySessionStoreConsumeRejectsExpired(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemorySessionStore(func() time.Time { return now })
	ctx := context.Background()
	hash := HashToken("expired-token")
	if err := store.Save(ctx, hash, Session{UserID: 7, ExpiresAt: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := store.Consume(ctx, hash); err == nil {
		t.Fatal("过期会话不应被消费")
	}
}
