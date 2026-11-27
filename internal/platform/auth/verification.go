package auth

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// VerificationStore stores one-time verification codes as hashes.
type VerificationStore interface {
	SaveCode(ctx context.Context, key, codeHash string, ttl time.Duration) error
	ConsumeCode(ctx context.Context, key, codeHash string) (bool, error)
}

// MemoryVerificationStore is an in-process VerificationStore for tests and the
// embedded local profile.
type MemoryVerificationStore struct {
	mu      sync.Mutex
	entries map[string]memoryCode
	now     func() time.Time
}

type memoryCode struct {
	hash      string
	expiresAt time.Time
	attempts  int
}

// NewMemoryVerificationStore builds an in-memory verification store.
func NewMemoryVerificationStore(now func() time.Time) *MemoryVerificationStore {
	if now == nil {
		now = time.Now
	}
	return &MemoryVerificationStore{entries: map[string]memoryCode{}, now: now}
}

// SaveCode stores a code hash until the TTL expires.
func (s *MemoryVerificationStore) SaveCode(_ context.Context, key, codeHash string, ttl time.Duration) error {
	if key == "" || codeHash == "" || ttl <= 0 {
		return errors.New("verification code record is incomplete")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[key] = memoryCode{hash: codeHash, expiresAt: s.now().UTC().Add(ttl)}
	return nil
}

// ConsumeCode atomically validates and removes a matching code.
func (s *MemoryVerificationStore) ConsumeCode(_ context.Context, key, codeHash string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok {
		return false, nil
	}
	if !s.now().UTC().Before(entry.expiresAt) {
		delete(s.entries, key)
		return false, nil
	}
	if entry.hash == codeHash {
		delete(s.entries, key)
		return true, nil
	}
	// 与 Redis 实现保持一致:错误尝试累加计数,达到上限后作废验证码,
	// 避免六位验证码被逐个枚举。
	entry.attempts++
	if entry.attempts >= maxVerificationAttempts {
		delete(s.entries, key)
		return false, nil
	}
	s.entries[key] = entry
	return false, nil
}

// RedisVerificationStore stores one-time codes in Redis.
type RedisVerificationStore struct {
	client redis.UniversalClient
}

// NewRedisVerificationStore builds a Redis verification store.
func NewRedisVerificationStore(client redis.UniversalClient) (*RedisVerificationStore, error) {
	if client == nil {
		return nil, errors.New("redis client is required")
	}
	return &RedisVerificationStore{client: client}, nil
}

// SaveCode stores a code hash with native expiry.
func (s *RedisVerificationStore) SaveCode(ctx context.Context, key, codeHash string, ttl time.Duration) error {
	if err := s.client.Set(ctx, key, codeHash, ttl).Err(); err != nil {
		return errors.New("could not store verification code")
	}
	return nil
}

// ConsumeCode atomically validates and removes a matching code.
func (s *RedisVerificationStore) ConsumeCode(ctx context.Context, key, codeHash string) (bool, error) {
	return ConsumeVerificationCode(s.client, key, codeHash)
}
