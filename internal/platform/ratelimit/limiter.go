// Package ratelimit provides request throttling for abuse-prone endpoints.
//
// 定位说明:全局限流应放在边缘(Ingress/Nginx 的 limit_req),那是容量防护的
// 正确位置。本包解决的是**应用层针对性防护**——登录、验证码、注册这类接口
// 被暴力尝试时,必须在业务进程内就能拦住,不能依赖外层配置是否到位。
package ratelimit

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limiter decides whether one attempt against key is allowed.
type Limiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
}

// RedisLimiter uses a fixed-window counter in Redis, shared across instances.
type RedisLimiter struct {
	client *redis.Client
}

// NewRedisLimiter builds a Redis-backed limiter.
func NewRedisLimiter(client *redis.Client) (*RedisLimiter, error) {
	if client == nil {
		return nil, ErrNilClient
	}
	return &RedisLimiter{client: client}, nil
}

// Allow increments the window counter and reports whether it is within limit.
func (l *RedisLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if limit <= 0 || window <= 0 {
		return true, nil
	}
	redisKey := "hr:ratelimit:" + key
	count, err := l.client.Incr(ctx, redisKey).Result()
	if err != nil {
		// 限流组件故障时放行,避免把整个服务拖垮;由监控告警兜底。
		return true, err
	}
	// 只在窗口第一次计数时设置过期:每次请求都续期会让窗口永不结束,
	// 持续访问时计数器一直高于上限。
	if count == 1 {
		if expErr := l.client.Expire(ctx, redisKey, window).Err(); expErr != nil {
			return true, expErr
		}
	}
	return count <= int64(limit), nil
}

// MemoryLimiter is an in-process fallback used when Redis is not configured.
//
// 多实例部署时每个实例独立计数,只适合单实例或开发环境;生产应使用 Redis 版本。
type MemoryLimiter struct {
	mu      sync.Mutex
	windows map[string]*memoryWindow
	now     func() time.Time
}

type memoryWindow struct {
	count   int
	resetAt time.Time
}

// NewMemoryLimiter builds the in-process limiter.
func NewMemoryLimiter() *MemoryLimiter {
	return &MemoryLimiter{windows: map[string]*memoryWindow{}, now: func() time.Time { return time.Now().UTC() }}
}

// Allow increments the window counter and reports whether it is within limit.
func (l *MemoryLimiter) Allow(_ context.Context, key string, limit int, window time.Duration) (bool, error) {
	if limit <= 0 || window <= 0 {
		return true, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	current, ok := l.windows[key]
	if !ok || now.After(current.resetAt) {
		l.windows[key] = &memoryWindow{count: 1, resetAt: now.Add(window)}
		return true, nil
	}
	current.count++
	return current.count <= limit, nil
}
