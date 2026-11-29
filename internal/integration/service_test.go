package integration

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idgen"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/tenant"
)

type env struct {
	service *Service
	store   *Store
	ctx     context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	connections, err := store.OpenSQLite(t.TempDir() + "/integration.db")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = connections.Close() })
	models := append(Models(), outbox.Models()...)
	if err := store.AutoMigrate(connections.DB, models...); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	identifier, err := idgen.New(1)
	if err != nil {
		t.Fatalf("idgen: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), make([]byte, 32))
	if err != nil {
		t.Fatalf("secrets: %v", err)
	}
	inStore, err := NewStore(connections.DB, identifier.Next)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	service, err := NewService(Options{
		Store: inStore, Cipher: cipher, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Client: &http.Client{Timeout: time.Second},
		Now:    func() time.Time { return time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: 42, UserID: 1, MembershipID: 1})
	return &env{service: service, store: inStore, ctx: ctx}
}

// TestCreateAndListSubscription 验证订阅创建与查看,密钥不入视图。
func TestCreateAndListSubscription(t *testing.T) {
	e := newEnv(t)
	view, err := e.service.Create(e.ctx, CreateInput{
		Name:       "考勤事件推送",
		TargetURL:  "https://example.test/hooks/hrms",
		Secret:     "s3cret",
		EventTypes: []string{"attendance.*", "leave.application.approved"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if view.SubscriptionID == "" || view.Status != StatusActive {
		t.Fatalf("view = %+v", view)
	}
	if len(view.EventTypes) != 2 {
		t.Fatalf("event types = %v", view.EventTypes)
	}
	items, err := e.service.List(e.ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 1 || items[0].TargetURL != "https://example.test/hooks/hrms" {
		t.Fatalf("items = %+v", items)
	}
}

// TestCreateRejectsInvalidInput 验证地址与事件类型校验。
func TestCreateRejectsInvalidInput(t *testing.T) {
	e := newEnv(t)
	cases := []CreateInput{
		{Name: "", TargetURL: "https://example.test/h", EventTypes: []string{"*"}},
		{Name: "x", TargetURL: "ftp://example.test/h", EventTypes: []string{"*"}},
		{Name: "x", TargetURL: "https://example.test/h", EventTypes: nil},
	}
	for index, input := range cases {
		if _, err := e.service.Create(e.ctx, input); !apperr.Is(err, "VALIDATION_FAILED") {
			t.Fatalf("case %d error = %v, want VALIDATION_FAILED", index, err)
		}
	}
}

// TestDispatchDeliversMatchingEvents 验证只推送匹配的事件类型,
// 投递成功后记录 succeeded 并推进游标。
func TestDispatchDeliversMatchingEvents(t *testing.T) {
	e := newEnv(t)
	received := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var event Event
		_ = json.Unmarshal(body, &event)
		received <- event.EventType
		if r.Header.Get("X-Webhook-Signature") == "" {
			t.Errorf("missing signature header")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if _, err := e.service.Create(e.ctx, CreateInput{
		Name: "all", TargetURL: server.URL, Secret: "k", EventTypes: []string{"employee.*"},
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	// 两条匹配、一条不匹配的事件。
	seedEvent(t, e, "employee.created", time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC))
	seedEvent(t, e, "payroll.published", time.Date(2027, 1, 15, 8, 1, 0, 0, time.UTC))
	seedEvent(t, e, "employee.updated", time.Date(2027, 1, 15, 8, 2, 0, 0, time.UTC))

	delivered, err := e.service.Dispatch(e.ctx, 42)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if delivered != 2 {
		t.Fatalf("delivered = %d, want 2", delivered)
	}
	close(received)
	got := []string{}
	for eventType := range received {
		got = append(got, eventType)
	}
	if len(got) != 2 {
		t.Fatalf("received = %v", got)
	}
	subscriptions, _ := e.store.ListByTenant(e.ctx, 42)
	if len(subscriptions) != 1 || subscriptions[0].LastStatus == nil || *subscriptions[0].LastStatus != DeliverySucceeded {
		t.Fatalf("last status = %+v", subscriptions)
	}
}

// TestDispatchRecordsFailure 验证目标返回 5xx 时记录失败且不推进游标。
func TestDispatchRecordsFailure(t *testing.T) {
	e := newEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	if _, err := e.service.Create(e.ctx, CreateInput{
		Name: "bad", TargetURL: server.URL, EventTypes: []string{"*"},
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	seedEvent(t, e, "employee.created", time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC))
	delivered, err := e.service.Dispatch(e.ctx, 42)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if delivered != 0 {
		t.Fatalf("delivered = %d, want 0", delivered)
	}
	subscriptions, _ := e.store.ListByTenant(e.ctx, 42)
	if len(subscriptions) != 1 || subscriptions[0].LastStatus == nil || *subscriptions[0].LastStatus != DeliveryFailed {
		t.Fatalf("last status = %+v", subscriptions)
	}
	if subscriptions[0].LastError == nil || *subscriptions[0].LastError == "" {
		t.Fatalf("last error not recorded")
	}
	if subscriptions[0].LastEventAt != nil {
		t.Fatalf("cursor advanced on failure")
	}
}

// TestDeleteSubscription 验证删除后不再出现在列表。
func TestDeleteSubscription(t *testing.T) {
	e := newEnv(t)
	view, err := e.service.Create(e.ctx, CreateInput{
		Name: "d", TargetURL: "https://example.test/h", EventTypes: []string{"*"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := e.service.Delete(e.ctx, view.SubscriptionID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	items, _ := e.service.List(e.ctx)
	if len(items) != 0 {
		t.Fatalf("items = %+v", items)
	}
	if err := e.service.Delete(e.ctx, view.SubscriptionID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("second delete error = %v", err)
	}
}

var eventIDCounter uint64

func nextEventID() uint64 {
	eventIDCounter++
	return 900000 + eventIDCounter
}

func seedEvent(t *testing.T, e *env, eventType string, occurredAt time.Time) {
	t.Helper()
	id := nextEventID()
	eventID := make([]byte, 16)
	binary.BigEndian.PutUint64(eventID[8:], id)
	row := map[string]any{
		"tenant_id": 42, "id": id, "event_id": eventID,
		"aggregate_type": "employee", "aggregate_id": 7, "aggregate_version": 1,
		"event_type": eventType, "event_version": 1,
		"payload_json": "{}", "occurred_at": occurredAt, "published_at": occurredAt,
		"publish_attempts": 1,
	}
	if err := e.store.db.Table("outbox_events").Create(row).Error; err != nil {
		t.Fatalf("seed event: %v", err)
	}
}

func TestDispatchCheckpointsEqualPublicationTimesAndUnmatchedEvents(t *testing.T) {
	e := newEnv(t)
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	if _, err := e.service.Create(e.ctx, CreateInput{
		Name: "employee", TargetURL: server.URL, EventTypes: []string{"employee.*"},
	}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)
	seedEvent(t, e, "employee.created", stamp)
	for range 49 {
		seedEvent(t, e, "other.event", stamp)
	}
	seedEvent(t, e, "employee.updated", stamp)
	for _, want := range []int{1, 1, 0} {
		if got, err := e.service.Dispatch(e.ctx, 42); got != want || err != nil {
			t.Fatalf("dispatch = %d, %v; want %d", got, err, want)
		}
	}
	if calls != 2 {
		t.Fatalf("received %d deliveries; want 2", calls)
	}
}

func TestWebhookServiceRequiresApprovedOriginWithoutCustomClient(t *testing.T) {
	e := newEnv(t)
	service, err := NewService(Options{Store: e.store, Cipher: e.service.cipher, AllowedOrigins: []string{"https://hooks.example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	input := CreateInput{Name: "employee", TargetURL: "https://other.example.test/employee", EventTypes: []string{"employee.*"}}
	if _, err := service.Create(e.ctx, input); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("unapproved origin: %v", err)
	}
	input.TargetURL = "https://hooks.example.test/employee"
	if _, err := service.Create(e.ctx, input); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("missing signing key: %v", err)
	}
	input.Secret = "test-signing-key"
	if _, err := service.Create(e.ctx, input); err != nil {
		t.Fatalf("approved origin: %v", err)
	}
}
