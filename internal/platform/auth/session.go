package auth

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrSessionNotFound is returned when a refresh session is missing or expired.
var ErrSessionNotFound = errors.New("refresh session not found")

// Session is the server-side record bound to a refresh token.
type Session struct {
	UserID        uint64    `json:"userId"`
	Platform      bool      `json:"platform,omitempty"`
	MembershipID  uint64    `json:"membershipId"`
	TenantID      uint64    `json:"tenantId"`
	PolicyVersion string    `json:"policyVersion"`
	CreatedAt     time.Time `json:"createdAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// SessionStore persists refresh sessions keyed by token hash.
type SessionStore interface {
	Save(ctx context.Context, tokenHash string, session Session) error
	Get(ctx context.Context, tokenHash string) (Session, error)
	Delete(ctx context.Context, tokenHash string) error
	// Consume 原子地取出并删除会话。令牌轮换必须走这里:先 Get 再 Delete
	// 会让同一令牌的并发请求全部通过,形成刷新令牌双花。
	Consume(ctx context.Context, tokenHash string) (Session, error)
}

// NewMemorySessionStore builds an in-process session store for tests and
// embedded local development.
func NewMemorySessionStore(now func() time.Time) *MemorySessionStore {
	if now == nil {
		now = time.Now
	}
	return &MemorySessionStore{entries: map[string]Session{}, now: now}
}

// MemorySessionStore is an in-memory SessionStore.
type MemorySessionStore struct {
	mu      sync.Mutex
	entries map[string]Session
	now     func() time.Time
}

// Save stores a session until its expiry.
func (s *MemorySessionStore) Save(_ context.Context, tokenHash string, session Session) error {
	if tokenHash == "" || session.UserID == 0 {
		return errors.New("session is incomplete")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[tokenHash] = session
	return nil
}

// Get returns a non-expired session.
func (s *MemorySessionStore) Get(_ context.Context, tokenHash string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.entries[tokenHash]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if !s.now().UTC().Before(session.ExpiresAt) {
		delete(s.entries, tokenHash)
		return Session{}, ErrSessionNotFound
	}
	return session, nil
}

// Delete removes a session.
func (s *MemorySessionStore) Delete(_ context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, tokenHash)
	return nil
}

// Consume atomically removes and returns a non-expired session.
func (s *MemorySessionStore) Consume(_ context.Context, tokenHash string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[tokenHash]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	delete(s.entries, tokenHash)
	if !s.now().UTC().Before(entry.ExpiresAt) {
		return Session{}, ErrSessionNotFound
	}
	return entry, nil
}

// RedisSessionStore stores refresh sessions in Redis with native expiry.
type RedisSessionStore struct {
	client redis.UniversalClient
	prefix string
}

// NewRedisSessionStore builds a Redis-backed session store.
func NewRedisSessionStore(client redis.UniversalClient) (*RedisSessionStore, error) {
	if client == nil {
		return nil, errors.New("redis client is required")
	}
	return &RedisSessionStore{client: client, prefix: "hr:auth:session:"}, nil
}

// Save stores a session with a TTL derived from its expiry.
func (s *RedisSessionStore) Save(ctx context.Context, tokenHash string, session Session) error {
	payload, err := json.Marshal(session)
	if err != nil {
		return errors.New("could not encode session")
	}
	ttl := time.Until(session.ExpiresAt)
	if ttl <= 0 {
		return errors.New("session is already expired")
	}
	if err := s.client.Set(ctx, s.prefix+tokenHash, payload, ttl).Err(); err != nil {
		return errors.New("could not store session")
	}
	return nil
}

// Get returns the session or ErrSessionNotFound.
func (s *RedisSessionStore) Get(ctx context.Context, tokenHash string) (Session, error) {
	payload, err := s.client.Get(ctx, s.prefix+tokenHash).Bytes()
	if errors.Is(err, redis.Nil) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, errors.New("could not read session")
	}
	var session Session
	if err := json.Unmarshal(payload, &session); err != nil {
		return Session{}, errors.New("session record is malformed")
	}
	return session, nil
}

// Delete removes the session.
func (s *RedisSessionStore) Delete(ctx context.Context, tokenHash string) error {
	if err := s.client.Del(ctx, s.prefix+tokenHash).Err(); err != nil {
		return errors.New("could not delete session")
	}
	return nil
}

// ConsumeVerificationCode removes a one-time code when it matches. It returns
// true when the code was valid and consumed exactly once.
// maxVerificationAttempts 限制单个验证码的校验次数。
//
// 没有这个上限时,六位验证码可以被逐个枚举:错误尝试不会消耗验证码,
// 攻击者只要持续请求就能覆盖全部 100 万种组合。超过上限后验证码直接作废,
// 必须重新申请。
const maxVerificationAttempts = 5

// ConsumeVerificationCode atomically validates and removes a matching code.
//
// 校验与计数在同一段 Lua 中完成,避免并发下计数丢失:
// 命中即删除验证码并返回 1;未命中则把尝试次数加一,
// 达到上限时删除验证码(CONSUMED)并返回 -1,让调用方拒绝该验证码。
// Consume atomically removes and returns a non-expired session.
//
// 使用 GETDEL 保证「读取 + 删除」在 Redis 侧是单条命令,并发的同一令牌
// 只有第一个请求能取到会话,其余都拿不到,从而阻止刷新令牌双花。
func (s *RedisSessionStore) Consume(ctx context.Context, tokenHash string) (Session, error) {
	payload, err := s.client.GetDel(ctx, s.prefix+tokenHash).Bytes()
	if errors.Is(err, redis.Nil) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, errors.New("could not read refresh session")
	}
	var session Session
	if decodeErr := json.Unmarshal(payload, &session); decodeErr != nil {
		return Session{}, ErrSessionNotFound
	}
	if !time.Now().UTC().Before(session.ExpiresAt) {
		return Session{}, ErrSessionNotFound
	}
	return session, nil
}

func ConsumeVerificationCode(client redis.UniversalClient, key, codeHash string) (bool, error) {
	const script = "local value = redis.call('GET', KEYS[1]); " +
		"if value == false then return 0 end; " +
		"if value == ARGV[1] then redis.call('DEL', KEYS[1]); return 1 end; " +
		"local attempts = redis.call('INCR', KEYS[1] .. ':attempts'); " +
		"if attempts == 1 then redis.call('PEXPIRE', KEYS[1] .. ':attempts', ARGV[2]) end; " +
		"if attempts >= tonumber(ARGV[3]) then redis.call('DEL', KEYS[1]); return -1 end; " +
		"return 0"
	result, err := client.Eval(context.Background(), script, []string{key}, codeHash, int64(10*time.Minute/time.Millisecond), maxVerificationAttempts).Int()
	if err != nil {
		return false, errors.New("could not consume verification code")
	}
	return result == 1, nil
}
