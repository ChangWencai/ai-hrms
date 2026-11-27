package auth

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// MaxLoginFailures 是同一账号在 LockoutWindow 内允许的连续密码错误次数。
// 超过后账号进入锁定窗口,避免密码被在线暴力猜解。
const MaxLoginFailures = 5

// LockoutWindow 是失败计数与锁定的时间窗口。
const LockoutWindow = 15 * time.Minute

// LoginAttemptStore 记录登录失败次数,用于短暂锁定被猜解的账号。
//
// 计数按「账号定位键」(手机号查找哈希)聚合,不落明文手机号。
type LoginAttemptStore interface {
	// Failures 返回当前窗口内的失败次数。
	Failures(ctx context.Context, key string) (int, error)
	// RegisterFailure 累加一次失败并返回累计次数;首次失败时设置窗口过期时间。
	RegisterFailure(ctx context.Context, key string) (int, error)
	// Clear 在登录成功后清除失败计数。
	Clear(ctx context.Context, key string) error
}

// MemoryLoginAttemptStore 是进程内实现,用于本地与测试。
type MemoryLoginAttemptStore struct {
	mu      sync.Mutex
	entries map[string]memoryAttempt
	now     func() time.Time
}

type memoryAttempt struct {
	count     int
	expiresAt time.Time
}

// NewMemoryLoginAttemptStore builds an in-memory login attempt store.
func NewMemoryLoginAttemptStore(now func() time.Time) *MemoryLoginAttemptStore {
	if now == nil {
		now = time.Now
	}
	return &MemoryLoginAttemptStore{entries: map[string]memoryAttempt{}, now: now}
}

// Failures returns the failure count within the current window.
func (s *MemoryLoginAttemptStore) Failures(_ context.Context, key string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok || !s.now().UTC().Before(entry.expiresAt) {
		return 0, nil
	}
	return entry.count, nil
}

// RegisterFailure increments the failure count.
func (s *MemoryLoginAttemptStore) RegisterFailure(_ context.Context, key string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	entry, ok := s.entries[key]
	if !ok || !now.Before(entry.expiresAt) {
		entry = memoryAttempt{expiresAt: now.Add(LockoutWindow)}
	}
	entry.count++
	s.entries[key] = entry
	return entry.count, nil
}

// Clear removes the failure count for one account.
func (s *MemoryLoginAttemptStore) Clear(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, key)
	return nil
}

// RedisLoginAttemptStore 把失败计数存放在 Redis,多实例部署时行为一致。
type RedisLoginAttemptStore struct {
	client redis.UniversalClient
}

// NewRedisLoginAttemptStore builds a Redis login attempt store.
func NewRedisLoginAttemptStore(client redis.UniversalClient) (*RedisLoginAttemptStore, error) {
	if client == nil {
		return nil, errors.New("redis client is required")
	}
	return &RedisLoginAttemptStore{client: client}, nil
}

// Failures returns the failure count within the current window.
func (s *RedisLoginAttemptStore) Failures(ctx context.Context, key string) (int, error) {
	value, err := s.client.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, errors.New("could not read login failures")
	}
	return int(value), nil
}

// RegisterFailure increments the failure count and refreshes the window on first failure.
func (s *RedisLoginAttemptStore) RegisterFailure(ctx context.Context, key string) (int, error) {
	command := s.client.Incr(ctx, key)
	count, err := command.Result()
	if err != nil {
		return 0, errors.New("could not record login failure")
	}
	if count == 1 {
		if expireErr := s.client.Expire(ctx, key, LockoutWindow).Err(); expireErr != nil {
			return 0, errors.New("could not set login failure window")
		}
	}
	return int(count), nil
}

// Clear removes the failure count for one account.
func (s *RedisLoginAttemptStore) Clear(ctx context.Context, key string) error {
	if err := s.client.Del(ctx, key).Err(); err != nil {
		return errors.New("could not clear login failures")
	}
	return nil
}
