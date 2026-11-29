package idempotency

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const testTenantID = uint64(4242)

func newTestStore(t *testing.T) (*Store, *gorm.DB) {
	t.Helper()
	dsn := "file:idem_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	nextID := func() (uint64, error) { next++; return 1000 + next, nil }
	store, err := NewStore(nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return store, db
}

func reserve(t *testing.T, store *Store, db *gorm.DB, key string, body string) (Reservation, error) {
	t.Helper()
	var reservation Reservation
	err := db.Transaction(func(tx *gorm.DB) error {
		result, reserveErr := store.Reserve(context.Background(), tx, Request{
			TenantID: testTenantID, ActorMembershipID: 77,
			OperationCode: "recruitment.requisition.create",
			Key:           key, RequestHash: HashRequest([]byte(body)),
		})
		reservation = result
		return reserveErr
	})
	return reservation, err
}

func TestReserveThenCompleteReplaysOutcome(t *testing.T) {
	store, db := newTestStore(t)
	first, err := reserve(t, store, db, "key-1", "body-1")
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if first.Replay {
		t.Fatal("a fresh key must not replay")
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return store.Complete(context.Background(), tx, testTenantID, first.RecordID, 201, "requisition", 555)
	}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	replayed, err := reserve(t, store, db, "key-1", "body-1")
	if err != nil {
		t.Fatalf("replay reserve: %v", err)
	}
	if !replayed.Replay || replayed.RefID != 555 || replayed.RefType != "requisition" || replayed.Status != 201 {
		t.Fatalf("replayed reservation = %+v", replayed)
	}
}

func TestReserveRejectsKeyReuseWithDifferentBody(t *testing.T) {
	store, db := newTestStore(t)
	first, err := reserve(t, store, db, "key-2", "original")
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return store.Complete(context.Background(), tx, testTenantID, first.RecordID, 201, "", 0)
	}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := reserve(t, store, db, "key-2", "changed"); err == nil {
		t.Fatal("reusing a key with a different body must be rejected")
	}
}

func TestReserveReportsInProgressForUnfinishedKey(t *testing.T) {
	store, db := newTestStore(t)
	if _, err := reserve(t, store, db, "key-3", "body"); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// The first request never completed, so a retry must not execute again.
	if _, err := reserve(t, store, db, "key-3", "body"); err == nil {
		t.Fatal("an unfinished reservation must block a second request")
	}
}

func TestReserveValidatesInput(t *testing.T) {
	store, db := newTestStore(t)
	if _, err := reserve(t, store, db, "", "body"); err == nil {
		t.Fatal("empty key must be rejected")
	}
	var err error
	if txErr := db.Transaction(func(tx *gorm.DB) error {
		_, err = store.Reserve(context.Background(), tx, Request{TenantID: testTenantID, OperationCode: "op", Key: "k"})
		return nil
	}); txErr != nil {
		t.Fatalf("transaction: %v", txErr)
	}
	if err == nil {
		t.Fatal("missing request hash must be rejected")
	}
	if _, err := store.Reserve(context.Background(), nil, Request{}); err == nil {
		t.Fatal("reservation without a transaction must be rejected")
	}
}

func TestRetryableReservationRace(t *testing.T) {
	for _, testCase := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "deadlock", err: &mysqlDriver.MySQLError{Number: 1213}, want: true},
		{name: "lock wait timeout", err: &mysqlDriver.MySQLError{Number: 1205}, want: true},
		{name: "duplicate key", err: &mysqlDriver.MySQLError{Number: 1062}, want: false},
		{name: "wrapped deadlock", err: fmt.Errorf("wrapped: %w", &mysqlDriver.MySQLError{Number: 1213}), want: true},
		{name: "unrelated error", err: errors.New("connection reset"), want: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := isRetryableReservationRace(testCase.err); got != testCase.want {
				t.Fatalf("isRetryableReservationRace() = %t, want %t", got, testCase.want)
			}
		})
	}
}
