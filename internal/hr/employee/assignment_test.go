package employee

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/hr/org"
	"example.com/aihr/hrms/internal/platform/ids"
)

// echoOrg 让部门/岗位查询返回请求的标识,便于构造「确实发生变化」的场景。
type echoOrg struct{ stubOrg }

func (echoOrg) Department(_ context.Context, _ uint64, id uint64) (org.Department, error) {
	return org.Department{ID: id, Name: "目标部门", Status: "active"}, nil
}

func (echoOrg) Position(_ context.Context, _ uint64, id uint64) (org.Position, error) {
	return org.Position{ID: id, Title: "目标岗位", Status: "active"}, nil
}

// seedAssignmentEmployment 建一个员工与主任职,返回用工关系标识。
func seedAssignmentEmployment(t *testing.T, service *Service, ctx context.Context) uint64 {
	t.Helper()
	employee, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: "异动员工", WorkEmail: "assign@example.com"})
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	employeeID, err := ids.Decode(ids.Employee, employee.EmployeeID)
	if err != nil {
		t.Fatalf("decode employee: %v", err)
	}
	employment, err := service.CreateEmployment(ctx, CreateEmploymentInput{
		EmployeeID:    employeeID,
		LegalEntityID: testLegalEntity,
		HiredOn:       "2026-01-05",
	})
	if err != nil {
		t.Fatalf("create employment: %v", err)
	}
	employmentID, err := ids.Decode(ids.Employment, employment.EmploymentID)
	if err != nil {
		t.Fatalf("decode employment: %v", err)
	}
	return employmentID
}

// TestChangeAssignmentClosesPrevious 验证异动会关闭旧任职并保留历史。
func TestChangeAssignmentClosesPrevious(t *testing.T) {
	service, ctx := newTestService(t)
	employmentID := seedAssignmentEmployment(t, service, ctx)
	// 用 echo stub 让目标岗位返回请求的标识,从而构成一次真实变动。
	service.org = echoOrg{}

	// 目标岗位 7 与入职时的岗位 1 不同,构成晋升变更。
	view, err := service.ChangeAssignment(ctx, employmentID, AssignmentChangeInput{
		PositionID:       7,
		EffectiveFrom:    "2026-06-01",
		ChangeReasonCode: "promotion",
		Reason:           "晋升",
	})
	if err != nil {
		t.Fatalf("change assignment: %v", err)
	}
	if view.EffectiveFrom != "2026-06-01" {
		t.Fatalf("effectiveFrom = %q", view.EffectiveFrom)
	}
	// 旧任职应在前一天关闭,保证两段任职不重叠。
	if view.PreviousClosed != "2026-05-31" {
		t.Fatalf("previousClosedOn = %q, want 2026-05-31", view.PreviousClosed)
	}
	assignments, err := service.store.AssignmentsForEmployment(ctx, testTenantID, employmentID)
	if err != nil {
		t.Fatalf("list assignments: %v", err)
	}
	if len(assignments) != 2 {
		t.Fatalf("任职条数 = %d, want 2(保留历史)", len(assignments))
	}
}

// TestChangeAssignmentRejectsUnchanged 验证未发生变化时拒绝办理。
func TestChangeAssignmentRejectsUnchanged(t *testing.T) {
	service, ctx := newTestService(t)
	employmentID := seedAssignmentEmployment(t, service, ctx)

	if _, err := service.ChangeAssignment(ctx, employmentID, AssignmentChangeInput{
		EffectiveFrom: "2026-06-01",
	}); err == nil {
		t.Fatal("未变化的异动应被拒绝")
	}
}

// TestChangeAssignmentRejectsInvalidReason 验证变动原因取值受限。
func TestChangeAssignmentRejectsInvalidReason(t *testing.T) {
	service, ctx := newTestService(t)
	employmentID := seedAssignmentEmployment(t, service, ctx)

	if _, err := service.ChangeAssignment(ctx, employmentID, AssignmentChangeInput{
		EffectiveFrom:    "2026-06-01",
		ChangeReasonCode: "made_up",
	}); err == nil {
		t.Fatal("非法变动原因应被拒绝")
	}
}
