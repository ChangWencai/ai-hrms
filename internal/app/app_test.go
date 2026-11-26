package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/app"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/probes"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
)

const testVerificationCode = "135790"

func testConfig(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("HR_DB_DRIVER", "sqlite")
	t.Setenv("HR_SQLITE_PATH", t.TempDir()+"/hrms.db")
	t.Setenv("HR_CACHE_DRIVER", "memory")
	t.Setenv("HR_BROKER_DRIVER", "memory")
	t.Setenv("HR_JWT_SIGNING_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_LOOKUP_HMAC_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("HR_DEV_VERIFICATION_CODE", testVerificationCode)
	t.Setenv("HR_DEV_MAILBOX", "1")
	t.Setenv("HR_NODE_ID", "7")
	cfg, err := config.FromEnvironment(false)
	if err != nil {
		t.Fatalf("config.FromEnvironment() error = %v", err)
	}
	return cfg
}

func startTestServer(t *testing.T) string {
	t.Helper()
	cfg := testConfig(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := app.New(context.Background(), cfg, logger)
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })

	port := freePort(t)
	server, err := rest.NewServer(rest.RestConf{
		ServiceConf: service.ServiceConf{Name: "gateway-api-test", Mode: service.DevMode},
		Host:        "127.0.0.1",
		Port:        port,
		Timeout:     30000,
	})
	if err != nil {
		t.Fatalf("rest.NewServer() error = %v", err)
	}
	for _, middleware := range application.Middlewares() {
		server.Use(rest.ToMiddleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(middleware(next.ServeHTTP))
		}))
	}
	deps := probes.Dependencies{DB: application.Connections.SQL, NeedsDB: true}
	server.AddRoutes(probes.Routes(deps, true))
	server.AddRoutes(application.Routes())
	go func() { server.Start() }()
	t.Cleanup(server.Stop)

	baseURL := "http://127.0.0.1:" + itoa(port)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get(baseURL + "/healthz")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return baseURL
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("test server did not become healthy")
	return ""
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return port
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

type httpClient struct {
	t       *testing.T
	baseURL string
	client  *http.Client
}

func newHTTPClient(t *testing.T, baseURL string) *httpClient {
	return &httpClient{t: t, baseURL: baseURL, client: &http.Client{Timeout: 20 * time.Second}}
}

func (c *httpClient) request(method, path string, body any, token string) (int, map[string]any) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.client.Do(request)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	decoded := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return response.StatusCode, decoded
}

func stringField(t *testing.T, body map[string]any, key string) string {
	t.Helper()
	value, ok := body[key].(string)
	if !ok {
		t.Fatalf("field %q missing or not a string in %v", key, body)
	}
	return value
}

func TestHTTPGoldenPath(t *testing.T) {
	baseURL := startTestServer(t)
	client := newHTTPClient(t, baseURL)

	status, registered := client.request(http.MethodPost, "/v1/tenant-registrations", map[string]any{
		"tenantName":       "示例科技有限公司",
		"ownerName":        "张老板",
		"phone":            "13800001111",
		"password":         "Passw0rd2026",
		"verificationCode": testVerificationCode,
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("registration status = %d, body = %v", status, registered)
	}
	accessToken := stringField(t, registered, "accessToken")
	refreshToken := stringField(t, registered, "refreshToken")
	activeMembership := registered["activeMembership"].(map[string]any)
	tenantID := stringField(t, activeMembership, "tenantId")

	status, session := client.request(http.MethodGet, "/v1/session", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("session status = %d, body = %v", status, session)
	}
	permissions := session["permissions"].(map[string]any)
	codes := permissions["codes"].([]any)
	if len(codes) == 0 {
		t.Fatalf("session has no permission codes: %v", session)
	}

	status, roles := client.request(http.MethodGet, "/v1/tenants/"+tenantID+"/roles", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("roles status = %d, body = %v", status, roles)
	}
	if items, _ := roles["items"].([]any); len(items) != 6 {
		t.Fatalf("system roles = %d, want 6", len(items))
	}

	status, createdRole := client.request(http.MethodPost, "/v1/tenants/"+tenantID+"/roles", map[string]any{
		"code":            "recruiter",
		"name":            "招聘专员",
		"permissionCodes": []string{"employee.profile.read"},
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create role status = %d, body = %v", status, createdRole)
	}

	status, audit := client.request(http.MethodGet, "/v1/tenants/"+tenantID+"/audit/events", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("audit status = %d, body = %v", status, audit)
	}
	auditItems, _ := audit["items"].([]any)
	if len(auditItems) == 0 {
		t.Fatal("audit events are empty after registration")
	}

	// Tenant path cannot be swapped to another tenant.
	status, _ = client.request(http.MethodGet, "/v1/tenants/t_zzzz/roles", nil, accessToken)
	if status != http.StatusForbidden {
		t.Fatalf("cross-tenant status = %d, want 403", status)
	}

	// Missing credentials are rejected before any business work.
	status, _ = client.request(http.MethodGet, "/v1/tenants/"+tenantID+"/roles", nil, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", status)
	}

	// Strict decoding rejects unknown fields.
	status, problem := client.request(http.MethodPost, "/v1/session/login", map[string]any{
		"phone": "13800001111", "password": "Passw0rd2026", "tenantId": "t_1",
	}, "")
	if status != http.StatusUnprocessableEntity && status != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, body = %v", status, problem)
	}

	// Refresh rotation and reuse rejection.
	status, refreshed := client.request(http.MethodPost, "/v1/session/refresh", map[string]any{"refreshToken": refreshToken}, "")
	if status != http.StatusOK {
		t.Fatalf("refresh status = %d, body = %v", status, refreshed)
	}
	status, _ = client.request(http.MethodPost, "/v1/session/refresh", map[string]any{"refreshToken": refreshToken}, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("reused refresh status = %d, want 401", status)
	}

	// Login and problem details contract.
	status, login := client.request(http.MethodPost, "/v1/session/login", map[string]any{
		"phone": "13800001111", "password": "Passw0rd2026",
	}, "")
	if status != http.StatusOK {
		t.Fatalf("login status = %d, body = %v", status, login)
	}
	status, problem = client.request(http.MethodPost, "/v1/session/login", map[string]any{
		"phone": "13800001111", "password": "wrong-password-1",
	}, "")
	if status != http.StatusUnauthorized || stringField(t, problem, "code") != "AUTHENTICATION_REQUIRED" {
		t.Fatalf("problem details = %d %v", status, problem)
	}
	if !strings.HasPrefix(stringField(t, problem, "type"), "https://api.aihr.example/problems/") {
		t.Fatalf("problem type = %v", problem["type"])
	}

	// OPTIONS preflight is answered for CORS clients.
	response, err := http.DefaultClient.Do(mustRequest(t, http.MethodOptions, baseURL+"/v1/session/login"))
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", response.StatusCode)
	}
}

func mustRequest(t *testing.T, method, url string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	return request
}
