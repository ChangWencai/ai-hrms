package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// TestDecodeJSONRejectsOversizedBody 确保超过上限的请求体返回 413，
// 而不是被静默截断后报成 JSON 语法或字段校验错误。
func TestDecodeJSONRejectsOversizedBody(t *testing.T) {
	body := strings.Repeat("x", int(maxBodyBytes)+1024)
	request := httptest.NewRequest(http.MethodPost, "/v1/test", strings.NewReader(body))

	var target map[string]any
	err := DecodeJSON(request, &target)
	if err == nil {
		t.Fatalf("expected error for oversized body")
	}
	resolved := apperr.From(err)
	if resolved.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d (%s)", resolved.Status, resolved.Code)
	}
	if resolved.Code != "PAYLOAD_TOO_LARGE" {
		t.Fatalf("expected PAYLOAD_TOO_LARGE, got %s", resolved.Code)
	}
}

// TestDecodeJSONAcceptsBodyWithinLimit 确保上限内的正常请求体仍可解析。
func TestDecodeJSONAcceptsBodyWithinLimit(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/v1/test", strings.NewReader(`{"name":"研发部"}`))

	var target map[string]any
	if err := DecodeJSON(request, &target); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if target["name"] != "研发部" {
		t.Fatalf("unexpected value: %v", target["name"])
	}
}
