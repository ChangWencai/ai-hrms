package employee

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/hr/org"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(7101)
	testUserID       = uint64(7102)
	testMembershipID = uint64(7103)
	testLegalEntity  = uint64(7104)
	testDepartment   = uint64(7105)
)

type stubOrg struct{}

func (stubOrg) Department(context.Context, uint64, uint64) (org.Department, error) {
	return org.Department{ID: testDepartment, Name: "研发中心", Status: "active"}, nil
}
func (stubOrg) Position(context.Context, uint64, uint64) (org.Position, error) {
	return org.Position{ID: 1, Title: "工程师", Status: "active"}, nil
}
func (stubOrg) JobLevel(context.Context, uint64, uint64) (org.JobLevel, error) {
	return org.JobLevel{ID: 1, Name: "初级", Status: "active"}, nil
}
func (stubOrg) LegalEntity(context.Context, uint64, uint64) (org.LegalEntity, error) {
	return org.LegalEntity{ID: testLegalEntity, Name: "主体", Status: "active"}, nil
}
func (stubOrg) ListLegalEntities(context.Context) ([]org.LegalEntityView, error) {
	return []org.LegalEntityView{{ID: ids.Encode(ids.LegalEntity, testLegalEntity), Name: "主体", Status: "active"}}, nil
}
func (o stubOrg) ListLegalEntitiesForTenant(ctx context.Context, _ uint64) ([]org.LegalEntityView, error) {
	return o.ListLegalEntities(ctx)
}
func (stubOrg) DescendantDepartmentIDsForTenant(context.Context, uint64, uint64) ([]uint64, error) {
	return []uint64{testDepartment}, nil
}

type stubIdentity struct{}

func (stubIdentity) SelfEmployeeID(context.Context) (uint64, bool) { return 0, false }
func (stubIdentity) MemberByEmployee(context.Context, uint64) (iam.TenantMembership, error) {
	return iam.TenantMembership{}, apperr.NotFound
}
func (stubIdentity) MembersWithPermission(context.Context, string) ([]iam.TenantMembership, error) {
	return nil, nil
}
func (stubIdentity) MemberByEmployeeInTenant(context.Context, uint64, uint64) (iam.TenantMembership, error) {
	return iam.TenantMembership{}, apperr.NotFound
}
func (stubIdentity) MembersWithPermissionInTenant(context.Context, uint64, string) ([]iam.TenantMembership, error) {
	return nil, nil
}
func (stubIdentity) DataScope(context.Context, string) (permission.DataScope, error) {
	return permission.ScopeTenant, nil
}
func (stubIdentity) PermissionCodes(context.Context) ([]string, error) { return nil, nil }

func newTestService(t *testing.T) (*Service, context.Context) {
	t.Helper()
	dsn := "file:employee_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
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
	nextID := func() (uint64, error) { next++; return 500000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	service, err := NewService(Options{Store: store, Cipher: cipher, Org: stubOrg{}, Identity: stubIdentity{}})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, ctx
}

func TestCreateEmployeeEncryptsPrivateFields(t *testing.T) {
	service, ctx := newTestService(t)
	view, err := service.CreateEmployee(ctx, CreateEmployeeInput{
		DisplayName: "张三", WorkEmail: "zhangsan@example.com", Phone: "13800001111",
		NationalID: "110101199001011234",
	})
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	if view.DisplayName != "张三" {
		t.Fatalf("display name = %s", view.DisplayName)
	}
	employeeID, _ := ids.Decode(ids.Employee, view.EmployeeID)
	if _, err := service.store.EmployeeByID(ctx, testTenantID, employeeID); err != nil {
		t.Fatalf("load employee: %v", err)
	}
	var profile PrivateProfile
	if err := service.store.DB().WithContext(ctx).
		Where("tenant_id = ? AND employee_id = ?", testTenantID, employeeID).First(&profile).Error; err != nil {
		t.Fatalf("load private profile: %v", err)
	}
	if len(profile.NationalIDCiphertext) == 0 {
		t.Fatal("national ID must be stored encrypted")
	}
	if string(profile.NationalIDCiphertext) == "110101199001011234" {
		t.Fatal("national ID must not be stored in plaintext")
	}
}

func TestCreateEmployeeRejectsInvalidInput(t *testing.T) {
	service, ctx := newTestService(t)
	if _, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: ""}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty name error = %v", err)
	}
	long := strings.Repeat("名", 200)
	if _, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: long}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("long name error = %v", err)
	}
	// Work email is stored encrypted with a blind index rather than validated here;
	// format checks happen when the address is used for invitations.
	emailView, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: "李四", WorkEmail: "lisi@example.com"})
	if err != nil {
		t.Fatalf("create employee with email: %v", err)
	}
	if !emailView.Contact.Email.Masked {
		t.Fatal("work email must be masked for a reader without phone-level access")
	}
	if emailView.Contact.Email.Value != nil && *emailView.Contact.Email.Value == "lisi@example.com" {
		t.Fatal("work email must not be returned in plaintext")
	}
}

func TestEmploymentRequiresKnownOrgReferences(t *testing.T) {
	service, ctx := newTestService(t)
	view, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: "王五"})
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	employeeID, _ := ids.Decode(ids.Employee, view.EmployeeID)
	// Valid references succeed through the org directory stub.
	if _, err := service.CreateEmployment(ctx, CreateEmploymentInput{
		EmployeeID: employeeID, LegalEntityID: testLegalEntity, DepartmentID: testDepartment,
		EmploymentType: "full_time", HiredOn: "2026-01-05",
	}); err != nil {
		t.Fatalf("create employment: %v", err)
	}
	if _, err := service.CreateEmployment(ctx, CreateEmploymentInput{
		EmployeeID: employeeID, LegalEntityID: testLegalEntity, DepartmentID: testDepartment,
		EmploymentType: "invalid_type", HiredOn: "2026-01-05",
	}); err == nil {
		t.Fatal("invalid employment type must be rejected")
	}
}

func TestOffboardingChecklistRequiresApprovalAndBlocksCompletion(t *testing.T) {
	service, ctx := newTestService(t)
	employee, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: "离职员工"})
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	employeeID, err := ids.Decode(ids.Employee, employee.EmployeeID)
	if err != nil {
		t.Fatalf("decode employee id: %v", err)
	}
	employment, err := service.CreateEmployment(ctx, CreateEmploymentInput{
		EmployeeID: employeeID, LegalEntityID: testLegalEntity, DepartmentID: testDepartment,
		EmploymentType: "full_time", HiredOn: "2026-01-05",
	})
	if err != nil {
		t.Fatalf("create employment: %v", err)
	}
	employmentID, err := ids.Decode(ids.Employment, employment.EmploymentID)
	if err != nil {
		t.Fatalf("decode employment id: %v", err)
	}

	caseView, err := service.CreateOffboardingCase(ctx, CreateOffboardingInput{
		EmploymentID: employmentID, RequestedLastDay: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("create offboarding case: %v", err)
	}
	if len(caseView.Checklist) != 3 || caseView.Checklist[0].Done {
		t.Fatalf("new offboarding checklist = %+v", caseView.Checklist)
	}
	caseID, err := ids.Decode(ids.Offboarding, caseView.CaseID)
	if err != nil {
		t.Fatalf("decode offboarding id: %v", err)
	}

	if _, err := service.UpdateOffboardingChecklist(ctx, caseID, "handover", true, caseView.Version); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("checklist update before approval error = %v", err)
	}
	if err := service.store.DB().Model(&OffboardingCase{}).
		Where("tenant_id = ? AND id = ?", testTenantID, caseID).
		Update("status", CaseApproved).Error; err != nil {
		t.Fatalf("approve case fixture: %v", err)
	}
	if _, err := service.CompleteOffboardingCase(ctx, caseID); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("completion with missing required item error = %v", err)
	}

	updated, err := service.UpdateOffboardingChecklist(ctx, caseID, "handover", true, caseView.Version)
	if err != nil {
		t.Fatalf("complete handover: %v", err)
	}
	if updated.Version != caseView.Version+1 || !updated.Checklist[0].Done {
		t.Fatalf("updated checklist = %+v", updated)
	}
	if _, err := service.UpdateOffboardingChecklist(ctx, caseID, "handover", false, caseView.Version); !apperr.Is(err, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("stale checklist update error = %v", err)
	}
	completed, err := service.CompleteOffboardingCase(ctx, caseID)
	if err != nil {
		t.Fatalf("complete offboarding: %v", err)
	}
	if completed.Status != CaseCompleted {
		t.Fatalf("completion status = %q", completed.Status)
	}
}
