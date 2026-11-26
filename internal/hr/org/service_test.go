package org

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID = uint64(9001)
	testUserID   = uint64(9002)
	testMemberID = uint64(9003)
)

func newTestService(t *testing.T) (*Service, context.Context) {
	t.Helper()
	dsn := "file:org_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	nextID := func() (uint64, error) { next++; return 600000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	service, err := NewService(Options{Store: store})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMemberID,
	})
	return service, ctx
}

func TestDepartmentHierarchyRejectsCycles(t *testing.T) {
	service, ctx := newTestService(t)
	root, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "ROOT", Name: "总公司"})
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	rootID, _ := ids.Decode(ids.Department, root.ID)
	child, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "CH", Name: "子部门", ParentID: rootID})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	childID, _ := ids.Decode(ids.Department, child.ID)

	// Making the root a child of its own descendant must be rejected.
	childIDCopy := childID
	if _, err := service.UpdateDepartment(ctx, rootID, UpdateDepartmentInput{
		ParentID: &childIDCopy, ParentIDSet: true, ExpectedVersion: 1,
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("cycle update error = %v", err)
	}

	// A department cannot be its own parent.
	selfID := rootID
	if _, err := service.UpdateDepartment(ctx, rootID, UpdateDepartmentInput{
		ParentID: &selfID, ParentIDSet: true, ExpectedVersion: 1,
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("self parent error = %v", err)
	}
}

func TestDepartmentValidationAndDuplicateCodes(t *testing.T) {
	service, ctx := newTestService(t)
	if _, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "bad code!", Name: "非法"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid code error = %v", err)
	}
	if _, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "OK", Name: ""}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty name error = %v", err)
	}
	if _, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "OK", Name: "研发中心"}); err != nil {
		t.Fatalf("valid create: %v", err)
	}
	// Duplicate codes are rejected as a conflict rather than a server error.
	if _, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "OK", Name: "重复"}); err == nil {
		t.Fatal("duplicate code must be rejected")
	}
}

func TestPositionAndJobLevelValidation(t *testing.T) {
	service, ctx := newTestService(t)
	department, err := service.CreateDepartment(ctx, CreateDepartmentInput{Code: "ENG", Name: "工程部"})
	if err != nil {
		t.Fatalf("department: %v", err)
	}
	departmentID, _ := ids.Decode(ids.Department, department.ID)
	if _, err := service.CreatePosition(ctx, CreatePositionInput{DepartmentID: departmentID, Code: "P1", Title: "工程师"}); err != nil {
		t.Fatalf("create position: %v", err)
	}
	// Position creation requires an existing department.
	missing := uint64(999999)
	if _, err := service.CreatePosition(ctx, CreatePositionInput{DepartmentID: missing, Code: "P2", Title: "工程师"}); err == nil {
		t.Fatal("position with unknown department must be rejected")
	}
	if _, err := service.CreateJobLevel(ctx, CreateJobLevelInput{Code: "L1", Name: "初级"}); err != nil {
		t.Fatalf("create job level: %v", err)
	}
}
