package httpx_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/httpx"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newAuditStore(t *testing.T) *audit.Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:audit_mw_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if migrateErr := db.AutoMigrate(audit.Models()...); migrateErr != nil {
		t.Fatalf("migrate: %v", migrateErr)
	}
	next := uint64(0)
	store, err := audit.NewStore(db, func() (uint64, error) {
		next++
		return next, nil
	})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return store
}

// TestAuditWritesRecordsSuccessfulWrites guards the compliance requirement that
// every side-effecting request leaves an audit trail.
func TestAuditWritesRecordsSuccessfulWrites(t *testing.T) {
	store := newAuditStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := httpx.AuditWrites(store, logger, nil)(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: 7, UserID: 9, MembershipID: 11})
	request := httptest.NewRequest(http.MethodPost, "/v1/tenants/t_1/leave-applications", nil).WithContext(ctx)
	handler(httptest.NewRecorder(), request)

	events, err := store.List(ctx, audit.ListFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("audit events = %d, want 1", len(events))
	}
	if events[0].ActionCode != "http:POST:/v1/tenants/t_1/leave-applications" {
		t.Fatalf("action code = %q", events[0].ActionCode)
	}
}

// TestAuditWritesSkipsReadsAndFailures verifies the middleware does not inflate
// the audit log with reads or rejected requests.
func TestAuditWritesSkipsReadsAndFailures(t *testing.T) {
	store := newAuditStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: 7, UserID: 9, MembershipID: 11})

	readHandler := httpx.AuditWrites(store, logger, nil)(func(w http.ResponseWriter, r *http.Request) {})
	readHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/tenants/t_1/employees", nil).WithContext(ctx))

	failedHandler := httpx.AuditWrites(store, logger, nil)(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
	})
	failedHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/tenants/t_1/employees", nil).WithContext(ctx))

	events, err := store.List(ctx, audit.ListFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("audit events = %d, want 0 for reads and failures", len(events))
	}
}

// TestAuditWritesHonoursSkipList keeps machine endpoints out of the audit log.
func TestAuditWritesHonoursSkipList(t *testing.T) {
	store := newAuditStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	path := "/v1/tenants/t_1/notifications/actions/mark-all-read"
	handler := httpx.AuditWrites(store, logger, []string{"POST notifications/actions/mark-all-read"})(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: 7, UserID: 9, MembershipID: 11})
	handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, nil).WithContext(ctx))

	events, err := store.List(ctx, audit.ListFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("skipped path produced %d audit rows", len(events))
	}
}
