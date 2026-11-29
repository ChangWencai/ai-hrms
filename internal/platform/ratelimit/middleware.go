package ratelimit

import (
	"net"
	"net/http"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/httpx"
)

// Middleware throttles requests by client IP.
//
// 用于登录、验证码、注册等未认证接口:这类接口没有主体身份,只能按来源 IP 限流。
func Middleware(limiter Limiter, limit int, window time.Duration) httpx.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if limiter == nil {
				next(w, r)
				return
			}
			// 键里必须带路由:这些接口共用同一批 IP,不区分路由时一次登录尝试
			// 会消耗发码/注册的配额,表现为"等够一个窗口仍然 429"。
			key := "ip:" + clientIP(r) + "|" + r.Method + " " + r.URL.Path
			allowed, err := limiter.Allow(r.Context(), key, limit, window)
			if err == nil && !allowed {
				httpx.WriteError(w, r, apperr.RateLimited)
				return
			}
			next(w, r)
		}
	}
}

// clientIP extracts the caller address, preferring the first forwarded hop.
func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		if candidate := strings.TrimSpace(parts[0]); candidate != "" {
			return candidate
		}
	}
	if real := strings.TrimSpace(r.Header.Get("X-Real-Ip")); real != "" {
		return real
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
