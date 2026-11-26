package audit

import (
	"context"
	"errors"
	"testing"

	"example.com/aihr/hrms/internal/platform/tenant"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestExecuteCommitsBusinessWriteAndAuditTogether(t *testing.T) {
	db, mock := newMockDatabase(t)
	store := newTestStore(t, db)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO .*business_records.*").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO .*audit_events.*").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := store.Execute(testActor(), Event{ActionCode: "employee.update", ResourceType: "employee", ResourceID: 44}, func(tx *gorm.DB) error {
		return tx.Exec("INSERT INTO business_records (id) VALUES (?)", 44).Error
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}

func TestExecuteRecordsFailureAfterBusinessRollback(t *testing.T) {
	db, mock := newMockDatabase(t)
	store := newTestStore(t, db)
	writeErr := errors.New("business write failed")

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO .*business_records.*").WillReturnError(writeErr)
	mock.ExpectRollback()
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO .*audit_events.*").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := store.Execute(testActor(), Event{ActionCode: "employee.update", ResourceType: "employee", ResourceID: 44}, func(tx *gorm.DB) error {
		return tx.Exec("INSERT INTO business_records (id) VALUES (?)", 44).Error
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("Execute() error = %v, want business write error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}

func TestExecuteRollsBackBusinessWriteWhenAuditInsertFails(t *testing.T) {
	db, mock := newMockDatabase(t)
	store := newTestStore(t, db)
	auditErr := errors.New("audit insert failed")

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO .*business_records.*").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO .*audit_events.*").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnError(auditErr)
	mock.ExpectRollback()
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO .*audit_events.*").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := store.Execute(testActor(), Event{ActionCode: "employee.update", ResourceType: "employee", ResourceID: 44}, func(tx *gorm.DB) error {
		return tx.Exec("INSERT INTO business_records (id) VALUES (?)", 44).Error
	})
	if !errors.Is(err, auditErr) {
		t.Fatalf("Execute() error = %v, want audit insert error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}

func TestExecuteRequiresVerifiedTenantContext(t *testing.T) {
	db, mock := newMockDatabase(t)
	store := newTestStore(t, db)

	err := store.Execute(context.Background(), Event{ActionCode: "employee.read", ResourceType: "employee"}, func(*gorm.DB) error {
		t.Fatal("operation ran without a tenant context")
		return nil
	})
	if !errors.Is(err, tenant.ErrMissingContext) {
		t.Fatalf("Execute() error = %v, want missing-context error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database access: %v", err)
	}
}

func newMockDatabase(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock SQL database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open GORM database: %v", err)
	}
	return db, mock
}

func newTestStore(t *testing.T, db *gorm.DB) *Store {
	t.Helper()
	store, err := NewStore(db, func() (uint64, error) { return 1001, nil })
	if err != nil {
		t.Fatalf("create audit store: %v", err)
	}
	return store
}

func testActor() context.Context {
	return tenant.WithContext(context.Background(), tenant.Context{
		TenantID:      7,
		UserID:        11,
		MembershipID:  15,
		PolicyVersion: "2026-11",
		RequestID:     "request-1",
		TraceID:       "trace-1",
	})
}
