package inbox

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const testTenantID = uint64(8181)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := "file:inbox_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if migrateErr := db.AutoMigrate(Models()...); migrateErr != nil {
		t.Fatalf("migrate: %v", migrateErr)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 2000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return store
}

func envelope(t *testing.T, eventID types.UUID) messaging.Envelope {
	t.Helper()
	return messaging.Envelope{
		TenantID: testTenantID, EventID: eventID,
		Source: "hrms.workflow", Type: "hr.v1.workflow.task.assigned",
	}
}

func TestBeginDeduplicatesPerConsumer(t *testing.T) {
	store := newTestStore(t)
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatalf("uuid: %v", err)
	}
	ctx := context.Background()
	recordID, duplicate, err := store.Begin(ctx, "notification.workflow", envelope(t, eventID))
	if err != nil || duplicate || recordID == 0 {
		t.Fatalf("first begin = %d %v %v", recordID, duplicate, err)
	}
	// The same consumer must skip the replayed event.
	if _, duplicate, err := store.Begin(ctx, "notification.workflow", envelope(t, eventID)); err != nil || !duplicate {
		t.Fatalf("replay = %v %v", duplicate, err)
	}
	// A different consumer has its own dedupe namespace.
	if _, duplicate, err := store.Begin(ctx, "analytics.metrics", envelope(t, eventID)); err != nil || duplicate {
		t.Fatalf("second consumer = %v %v", duplicate, err)
	}
}

func TestCompleteAndDiscard(t *testing.T) {
	store := newTestStore(t)
	eventID, _ := types.NewUUID()
	ctx := context.Background()
	recordID, _, err := store.Begin(ctx, "employee.lifecycle", envelope(t, eventID))
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := store.Complete(ctx, testTenantID, recordID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	// Discarding makes a failed handler retryable.
	otherID, _ := types.NewUUID()
	retryID, _, err := store.Begin(ctx, "employee.lifecycle", envelope(t, otherID))
	if err != nil {
		t.Fatalf("begin retry: %v", err)
	}
	if err := store.Discard(ctx, testTenantID, retryID); err != nil {
		t.Fatalf("discard: %v", err)
	}
	if _, duplicate, err := store.Begin(ctx, "employee.lifecycle", envelope(t, otherID)); err != nil || duplicate {
		t.Fatalf("after discard = %v %v", duplicate, err)
	}
}

func TestBeginValidatesRecord(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if _, _, err := store.Begin(ctx, "", messaging.Envelope{TenantID: testTenantID}); err == nil {
		t.Fatal("missing consumer code must be rejected")
	}
	if _, _, err := store.Begin(ctx, "consumer", messaging.Envelope{}); err == nil {
		t.Fatal("missing tenant must be rejected")
	}
}
