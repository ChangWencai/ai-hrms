package ai

import (
	"context"
	"errors"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/platform/apperr"
)

type costReaderFunc func(context.Context, string, string) (payroll.HumanCapitalCostReport, error)

func (fn costReaderFunc) HumanCapitalCost(ctx context.Context, from, to string) (payroll.HumanCapitalCostReport, error) {
	return fn(ctx, from, to)
}

func TestPayrollCostUsesDepartmentMetricNotSelfPayslips(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "payroll.record.read", "analytics.metric.read"})
	call := ToolCall{Code: ToolPayrollCost, Arguments: map[string]any{"fromMonth": "2026-10", "toMonth": "2026-12"}}
	if text, _, err := env.service.dispatchTool(env.ctx, call, ""); text != "" || !errors.Is(err, apperr.DependencyUnavailable) {
		t.Fatalf("unwired tool output = %q, %v", text, err)
	}
	env.service.SetHumanCapitalCostReader(costReaderFunc(func(_ context.Context, from, to string) (payroll.HumanCapitalCostReport, error) {
		if from != "2026-10" || to != "2026-12" {
			t.Fatalf("period = %s to %s", from, to)
		}
		return payroll.HumanCapitalCostReport{From: from, To: to, Caliber: "已发布工资单", Departments: []payroll.DepartmentCost{
			{DepartmentID: "dept_1", Currency: "CNY", Gross: "12345.67"},
			{DepartmentID: "dept_2", Currency: "USD", Gross: "987.65"},
		}, Monthly: []payroll.MonthlyDepartmentCost{
			{Month: "2026-10", DepartmentID: "dept_1", Currency: "CNY", Gross: "4000.00"},
			{Month: "2026-11", DepartmentID: "dept_1", Currency: "CNY", Gross: "5000.00"},
			{Month: "2026-12", DepartmentID: "dept_1", Currency: "CNY", Gross: "6000.00"},
		}}, nil
	}))
	text, _, err := env.service.dispatchTool(env.ctx, call, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-10", "2026-12", "dept_1", "12345.67 CNY", "dept_2", "987.65 USD", "整体上升", "已发布工资单"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q from %q", want, text)
		}
	}
	if _, _, err := env.service.dispatchTool(env.ctx, ToolCall{Code: ToolPayrollCost}, ""); err == nil {
		t.Fatal("accepted missing period")
	}
}

func TestMockPlansDepartmentCostForCurrentQuarter(t *testing.T) {
	spec, _ := specByCode(ToolPayrollCost)
	plan, err := NewMockGateway().Plan(context.Background(), PlanRequest{
		Query: "分析本季度各部门的人力成本", Tools: []ToolSpec{spec}, ReferenceDate: "2026-11-29",
	})
	if err != nil || len(plan.ToolCalls) != 1 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	call := plan.ToolCalls[0]
	if call.Code != ToolPayrollCost || call.Arguments["fromMonth"] != "2026-10" || call.Arguments["toMonth"] != "2026-12" {
		t.Fatalf("unexpected tool call %+v", call)
	}
}
