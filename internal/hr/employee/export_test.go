package employee

import (
	"bytes"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/org"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestExportEmployeesProducesMaskedCSV covers PRD data export: the directory must
// be exportable as CSV, and phone numbers must be masked unless the caller holds
// employee.phone.read. The stub identity returns no permission codes, so this
// exercises the masked path.
func TestExportEmployeesProducesMaskedCSV(t *testing.T) {
	service, ctx := newTestService(t)
	// The directory joins org tables; the employee test schema does not include them.
	if err := service.store.DB().AutoMigrate(append(org.Models(), audit.Models()...)...); err != nil {
		t.Fatalf("migrate org models: %v", err)
	}
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		t.Fatalf("actor: %v", err)
	}
	entityID, err := service.store.NewID()
	if err != nil {
		t.Fatalf("new entity id: %v", err)
	}
	if err := service.store.DB().Create(&org.LegalEntity{
		TenantID: actor.TenantID, ID: entityID, Code: "EXP", Name: "导出主体", Status: "active",
	}).Error; err != nil {
		t.Fatalf("create legal entity: %v", err)
	}
	created, err := service.CreateEmployee(ctx, CreateEmployeeInput{
		DisplayName: "导出员工", WorkEmail: "export@example.com", Phone: "13800001111",
	})
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	employeeID, decodeErr := ids.Decode(ids.Employee, created.EmployeeID)
	if decodeErr != nil {
		t.Fatalf("decode employee id: %v", decodeErr)
	}
	employment, err := service.CreateEmployment(ctx, CreateEmploymentInput{
		EmployeeID:    employeeID,
		LegalEntityID: entityID,
		HiredOn:       "2026-03-01",
	})
	if err != nil {
		t.Fatalf("create employment: %v", err)
	}
	if employment.EmploymentID == "" {
		t.Fatal("employment id missing")
	}

	var buf bytes.Buffer
	rows, err := service.ExportEmployees(ctx, &buf)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if rows == 0 {
		t.Fatal("export produced no rows")
	}
	content := buf.String()
	if !strings.HasPrefix(content, "姓名,") {
		t.Fatalf("unexpected header: %q", content)
	}
	if !strings.Contains(content, "导出员工") {
		t.Fatalf("export must contain the employee: %q", content)
	}
	if strings.Contains(content, "13800001111") {
		t.Fatal("unmasked phone leaked without employee.phone.read")
	}
	if !strings.Contains(content, "138****1111") {
		t.Fatalf("phone should be masked, got: %q", content)
	}
	// 批量导出个人信息必须留审计痕迹。测试环境默认不接审计,这里接入真实
	// store 并核对审计行确实写入。
	auditStore, auditErr := audit.NewStore(service.store.DB(), (func() func() (uint64, error) {
		next := uint64(0)
		return func() (uint64, error) {
			next++
			return next, nil
		}
	})())
	if auditErr != nil {
		t.Fatalf("audit store: %v", auditErr)
	}
	service.audit = auditStore
	buf.Reset()
	if _, reExportErr := service.ExportEmployees(ctx, &buf); reExportErr != nil {
		t.Fatalf("export with audit: %v", reExportErr)
	}
	events, listErr := auditStore.List(ctx, audit.ListFilter{ActionCode: "employee.export"})
	if listErr != nil {
		t.Fatalf("list audit: %v", listErr)
	}
	if len(events) == 0 {
		t.Fatal("export must write an audit event")
	}
}
