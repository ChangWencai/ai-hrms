package blob

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestS3StoreRoundTrip(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	var lastAuth, lastHash string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		lastAuth = r.Header.Get("Authorization")
		lastHash = r.Header.Get("X-Amz-Content-Sha256")
		key := strings.TrimPrefix(r.URL.Path, "/bucket/")
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[key] = body
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			body, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(body)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer server.Close()

	store, err := NewS3Store(S3Config{
		Endpoint: server.URL, Bucket: "bucket", AccessKey: "AK", SecretKey: "SK",
		UsePathStyle: true, Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ctx := context.Background()
	if err := store.Put(ctx, "kb/doc.txt", []byte("年假制度")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if !strings.HasPrefix(lastAuth, "AWS4-HMAC-SHA256 Credential=AK/") {
		t.Fatalf("authorization = %s", lastAuth)
	}
	if lastHash == "" {
		t.Fatal("payload hash header missing")
	}
	content, err := store.Get(ctx, "kb/doc.txt")
	if err != nil || string(content) != "年假制度" {
		t.Fatalf("get = %q, %v", content, err)
	}
	if _, err := store.Get(ctx, "kb/missing.txt"); err != ErrNotFound {
		t.Fatalf("missing get = %v", err)
	}
	if err := store.Delete(ctx, "kb/doc.txt"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := store.Delete(ctx, "kb/doc.txt"); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	presigned, err := store.PresignGet("kb/doc.txt", 15*time.Minute)
	if err != nil || !strings.Contains(presigned, "X-Amz-Credential=") {
		t.Fatalf("presign = %s, %v", presigned, err)
	}
}

func TestS3StoreValidatesConfig(t *testing.T) {
	if _, err := NewS3Store(S3Config{}); err == nil {
		t.Fatal("empty config must be rejected")
	}
	if _, err := NewS3Store(S3Config{Endpoint: "http://x", Bucket: "b", AccessKey: "AK"}); err != nil {
		t.Fatalf("minimal config: %v", err)
	}
}
