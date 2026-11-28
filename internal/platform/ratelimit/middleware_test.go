package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMemoryLimiterBlocksAfterLimit(t *testing.T) {
	limiter := NewMemoryLimiter()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		allowed, err := limiter.Allow(ctx, "k", 3, time.Minute)
		if err != nil || !allowed {
			t.Fatalf("attempt %d allowed=%v err=%v", i+1, allowed, err)
		}
	}
	allowed, _ := limiter.Allow(ctx, "k", 3, time.Minute)
	if allowed {
		t.Fatal("expected 4th attempt to be blocked")
	}
}

func TestMemoryLimiterResetsAfterWindow(t *testing.T) {
	limiter := NewMemoryLimiter()
	now := time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	ctx := context.Background()
	if allowed, _ := limiter.Allow(ctx, "k", 1, time.Minute); !allowed {
		t.Fatal("first attempt must pass")
	}
	if allowed, _ := limiter.Allow(ctx, "k", 1, time.Minute); allowed {
		t.Fatal("second attempt within window must be blocked")
	}
	limiter.now = func() time.Time { return now.Add(2 * time.Minute) }
	if allowed, _ := limiter.Allow(ctx, "k", 1, time.Minute); !allowed {
		t.Fatal("attempt after window must pass")
	}
}

func TestMiddlewareRejectsWhenExceeded(t *testing.T) {
	limiter := NewMemoryLimiter()
	handler := Middleware(limiter, 1, time.Minute)(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	call := func() int {
		request := httptest.NewRequest(http.MethodPost, "/v1/session/login", nil)
		request.RemoteAddr = "203.0.113.9:12345"
		recorder := httptest.NewRecorder()
		handler(recorder, request)
		return recorder.Code
	}
	if code := call(); code != http.StatusOK {
		t.Fatalf("first call = %d", code)
	}
	if code := call(); code != http.StatusTooManyRequests {
		t.Fatalf("second call = %d, want 429", code)
	}
}

func TestMiddlewareAllowsWithoutLimiter(t *testing.T) {
	handler := Middleware(nil, 1, time.Minute)(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodPost, "/x", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("code = %d", recorder.Code)
	}
}
