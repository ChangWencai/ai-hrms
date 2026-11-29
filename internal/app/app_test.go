package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/app"
	"example.com/aihr/hrms/internal/platform/config"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/probes"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
)

const testVerificationCode = "135790"

type failingSubscriptions struct {
	messaging.Broker
	count int
}

func (b *failingSubscriptions) Subscribe(ctx context.Context, subject, durable, consumer string, handler messaging.Handler) error {
	b.count++
	if b.count == 2 {
		return errors.New("test subscription failure")
	}
	return b.Broker.Subscribe(ctx, subject, durable, consumer, handler)
}

func TestReadinessRequiresAllConfiguredConsumers(t *testing.T) {
	application, err := app.New(t.Context(), testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.Close() })
	if !application.Ready(false) || application.Ready(true) {
		t.Fatal("API without local consumers should be ready; worker should not")
	}
	application.SetConsumersEnabled(true)
	broker := &failingSubscriptions{Broker: application.Broker}
	application.Broker = broker
	if err := application.RunBackground(t.Context(), false); err == nil || broker.count != 2 {
		t.Fatalf("partially registered consumers: calls=%d, error=%v", broker.count, err)
	}
	if application.ConsumersReady() || application.Ready(true) || application.Ready(false) {
		t.Fatal("partially registered consumers must not make the configured process ready")
	}
}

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

func startTestServer(t *testing.T) (string, *app.App) {
	t.Helper()
	cfg := testConfig(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := app.New(context.Background(), cfg, logger)
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })
	backgroundCtx, cancelBackground := context.WithCancel(context.Background())
	t.Cleanup(cancelBackground)
	application.SetConsumersEnabled(true)
	if err := application.RunBackground(backgroundCtx, false); err != nil {
		t.Fatalf("RunBackground() error = %v", err)
	}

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
				return baseURL, application
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("test server did not become healthy")
	return "", nil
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
	return c.requestWithHeaders(method, path, body, token, nil)
}

// requestWithHeaders adds extra request headers for idempotency and token flows.
func (c *httpClient) requestWithHeaders(method, path string, body any, token string, headers map[string]string) (int, map[string]any) {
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
	for key, value := range headers {
		request.Header.Set(key, value)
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
	baseURL, _ := startTestServer(t)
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

// registerTenant registers a tenant and returns its tokens, tenant id and a client.
func registerTenant(t *testing.T, client *httpClient, tenantName, phone string) (accessToken, tenantID string) {
	t.Helper()
	status, registered := client.request(http.MethodPost, "/v1/tenant-registrations", map[string]any{
		"tenantName":       tenantName,
		"ownerName":        "测试负责人",
		"phone":            phone,
		"password":         "Passw0rd2026",
		"verificationCode": testVerificationCode,
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("registration status = %d, body = %v", status, registered)
	}
	accessToken = stringField(t, registered, "accessToken")
	activeMembership := registered["activeMembership"].(map[string]any)
	return accessToken, stringField(t, activeMembership, "tenantId")
}

func TestHTTPOrganizationAndEmployeeLifecycle(t *testing.T) {
	baseURL, application := startTestServer(t)
	client := newHTTPClient(t, baseURL)
	accessToken, tenantID := registerTenant(t, client, "组织测试企业", "13800002222")
	base := "/v1/tenants/" + tenantID

	// Organization structure.
	status, department := client.request(http.MethodPost, base+"/departments", map[string]any{
		"code": "ENG", "name": "工程部", "sortOrder": 1,
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create department status = %d, body = %v", status, department)
	}
	departmentID := stringField(t, department, "id")
	departmentVersion := department["version"].(float64)

	status, child := client.request(http.MethodPost, base+"/departments", map[string]any{
		"parentId": departmentID, "code": "ENG-BE", "name": "后端组",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create child department status = %d, body = %v", status, child)
	}
	// Cyclic parent is rejected.
	status, _ = client.request(http.MethodPatch, base+"/departments/"+departmentID, map[string]any{
		"parentId": child["id"],
	}, accessToken)
	if status != http.StatusUnprocessableEntity && status != http.StatusConflict {
		t.Fatalf("cycle status = %d, want validation failure", status)
	}
	// Versioned update with If-Match.
	response, err := doJSON(t, http.MethodPatch, baseURL+base+"/departments/"+departmentID, map[string]any{"name": "工程中心"}, accessToken, map[string]string{"If-Match": "\"" + itoa(int(departmentVersion)) + "\""})
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("update department = %v, %v", response, err)
	}
	_ = response.Body.Close()
	response, err = doJSON(t, http.MethodPatch, baseURL+base+"/departments/"+departmentID, map[string]any{"name": "旧版本"}, accessToken, map[string]string{"If-Match": "\"1\""})
	if err != nil {
		t.Fatalf("stale update: %v", err)
	}
	if response.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match status = %d, want 412", response.StatusCode)
	}
	_ = response.Body.Close()

	status, jobLevel := client.request(http.MethodPost, base+"/job-levels", map[string]any{"code": "P5", "name": "高级", "rankOrder": 5}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create job level status = %d, body = %v", status, jobLevel)
	}
	status, position := client.request(http.MethodPost, base+"/positions", map[string]any{
		"code": "POS-01", "title": "后端工程师", "departmentId": departmentID, "defaultJobLevelId": jobLevel["id"],
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create position status = %d, body = %v", status, position)
	}
	positionID := stringField(t, position, "id")
	status, positionDetail := client.request(http.MethodGet, base+"/positions/"+positionID, nil, accessToken)
	if status != http.StatusOK || stringField(t, positionDetail, "id") != positionID {
		t.Fatalf("position detail = %d %v", status, positionDetail)
	}

	status, entities := client.request(http.MethodGet, base+"/legal-entities", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("list entities status = %d", status)
	}
	entityItems := entities["items"].([]any)
	if len(entityItems) != 1 {
		t.Fatalf("legal entities = %d, want 1 provisioned on registration", len(entityItems))
	}
	entityID := stringField(t, entityItems[0].(map[string]any), "id")

	// Employee and direct employment.
	status, profile := client.request(http.MethodPost, base+"/employees", map[string]any{
		"displayName": "王小明", "workEmail": "xiaoming@example.com", "phone": "13800003333",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create employee status = %d, body = %v", status, profile)
	}
	employeeID := stringField(t, profile, "employeeId")
	status, employment := client.request(http.MethodPost, base+"/employments", map[string]any{
		"employeeId": employeeID, "legalEntityId": entityID,
		"departmentId": departmentID, "positionId": positionID,
		"hiredOn": "2026-11-01", "probationEndsOn": "2027-02-01",
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create employment status = %d, body = %v", status, employment)
	}
	employmentID := stringField(t, employment, "employmentId")
	if employment["status"] != "probation" {
		t.Fatalf("employment status = %v, want probation", employment["status"])
	}

	// Directory shows one employment-scoped row.
	status, directory := client.request(http.MethodGet, base+"/employees", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("directory status = %d", status)
	}
	items := directory["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("directory rows = %d, want 1: %v", len(items), directory)
	}
	row := items[0].(map[string]any)
	if row["employeeNumber"] == "" || row["departmentName"] != "工程中心" {
		t.Fatalf("directory row = %v", row)
	}
	// Profile exposes masked contact for a non-self reader? The owner has phone
	// permission, so the field is visible and never plaintext in logs.
	status, profileDetail := client.request(http.MethodGet, base+"/employees/"+employeeID+"?employmentId="+employmentID, nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("profile status = %d, body = %v", status, profileDetail)
	}
	if profileDetail["selectedEmploymentId"] == nil {
		t.Fatalf("profile selected employment missing: %v", profileDetail)
	}

	// Built-in workflow templates are provisioned.
	status, templates := client.request(http.MethodGet, base+"/workflows/templates", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("templates status = %d", status)
	}
	templateItems := templates["items"].([]any)
	var offerTemplate bool
	for _, item := range templateItems {
		offerTemplate = offerTemplate || item.(map[string]any)["code"] == "offer"
	}
	if len(templateItems) != 8 || !offerTemplate {
		t.Fatalf("workflow templates = %d, want 8 including offer: %v", len(templateItems), templates)
	}

	// Onboarding: the manager is the requester itself, so the independent
	// approval rule blocks the workflow start after the consumer runs.
	status, onboarding := client.request(http.MethodPost, base+"/onboarding-cases", map[string]any{
		"newEmployee":         map[string]any{"displayName": "李小红"},
		"legalEntityId":       entityID,
		"departmentId":        departmentID,
		"positionId":          positionID,
		"hiredOn":             "2026-12-01",
		"managerEmploymentId": employmentID,
	}, accessToken)
	if status != http.StatusCreated {
		t.Fatalf("create onboarding status = %d, body = %v", status, onboarding)
	}
	caseID := stringField(t, onboarding, "caseId")
	status, submitted := client.request(http.MethodPost, base+"/onboarding-cases/"+caseID+"/actions/submit", nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("submit onboarding status = %d, body = %v", status, submitted)
	}
	if submitted["status"] != "submitted" {
		t.Fatalf("submitted case = %v", submitted)
	}
	for pass := 0; pass < 5; pass++ {
		if _, err := application.ProcessOutboxOnce(context.Background()); err != nil {
			t.Fatalf("ProcessOutboxOnce() error = %v", err)
		}
	}
	status, blockedCase := client.request(http.MethodGet, base+"/onboarding-cases/"+caseID, nil, accessToken)
	if status != http.StatusOK {
		t.Fatalf("get onboarding status = %d, body = %v", status, blockedCase)
	}
	if blockedCase["status"] != "blocked" {
		t.Fatalf("case status = %v, want blocked (independent approver rule): %v", blockedCase["status"], blockedCase)
	}
	if blockedCase["workflowStartStatus"] != "blocked" {
		t.Fatalf("workflowStartStatus = %v", blockedCase["workflowStartStatus"])
	}
	// Completing before approval is rejected.
	status, _ = client.request(http.MethodPost, base+"/onboarding-cases/"+caseID+"/actions/complete", nil, accessToken)
	if status != http.StatusConflict {
		t.Fatalf("complete before approval status = %d, want 409", status)
	}
}

func doJSON(t *testing.T, method, url string, body any, token string, headers map[string]string) (*http.Response, error) {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	request, err := http.NewRequest(method, url, bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	return http.DefaultClient.Do(request)
}
