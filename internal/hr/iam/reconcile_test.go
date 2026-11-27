package iam

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/platform/permission"
	"gorm.io/gorm"
)

// TestReconcileRolePermissionsBackfillsNewCode guards the upgrade path: role
// templates only apply at tenant creation, so a newly introduced permission must
// be backfilled onto existing roles. Without it a stricter requirement would
// break approvals for every existing customer.
func TestReconcileRolePermissionsBackfillsNewCode(t *testing.T) {
	environment := newTestEnv(t)
	ctx := context.Background()
	db := environment.store.db

	var source, target Permission
	if err := db.Where("code = ?", string(permission.WorkflowTaskRead)).First(&source).Error; err != nil {
		t.Fatalf("load source permission: %v", err)
	}
	if err := db.Where("code = ?", string(permission.WorkflowTaskAct)).First(&target).Error; err != nil {
		t.Fatalf("load target permission: %v", err)
	}

	// Simulate an existing tenant role that only holds the old read permission.
	const tenantID = uint64(8801)
	const roleID = uint64(8802)
	if err := db.Create(&Role{TenantID: tenantID, ID: roleID, Code: "legacy_reviewer", Name: "历史审批角色", Status: StatusActive}).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}
	if err := db.Create(&RolePermission{TenantID: tenantID, RoleID: roleID, PermissionID: source.ID}).Error; err != nil {
		t.Fatalf("grant source: %v", err)
	}

	granted, err := environment.store.ReconcileRolePermissions(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if granted < 1 {
		t.Fatalf("granted = %d, want at least 1", granted)
	}
	var count int64
	if err := db.Model(&RolePermission{}).
		Where("tenant_id = ? AND role_id = ? AND permission_id = ?", tenantID, roleID, target.ID).
		Count(&count).Error; err != nil {
		t.Fatalf("count grant: %v", err)
	}
	if count != 1 {
		t.Fatalf("backfilled grants = %d, want 1", count)
	}

	// Idempotent: a second run must not duplicate grants.
	again, err := environment.store.ReconcileRolePermissions(ctx)
	if err != nil {
		t.Fatalf("reconcile again: %v", err)
	}
	if again != 0 {
		t.Fatalf("second reconcile granted %d, want 0", again)
	}
	var total int64
	if err := db.Model(&RolePermission{}).
		Where("tenant_id = ? AND role_id = ? AND permission_id = ?", tenantID, roleID, target.ID).
		Count(&total).Error; err != nil {
		t.Fatalf("count after second run: %v", err)
	}
	if total != 1 {
		t.Fatalf("duplicate grants: %d", total)
	}
	_ = gorm.ErrRecordNotFound
}
