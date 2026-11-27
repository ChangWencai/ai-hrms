package risk

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/tenant"
)

type stubWorkforce struct{ stats employee.WorkforceStats }

func (s stubWorkforce) WorkforceStats(context.Context, time.Time, time.Time) (employee.WorkforceStats, error) {
	return s.stats, nil
}

type stubAttendance struct{ results []attendance.DailyResultView }

func (s stubAttendance) ListExceptionResults(context.Context, string, string) ([]attendance.DailyResultView, error) {
	return s.results, nil
}

type stubDirectory struct{ names map[uint64]string }

func (s stubDirectory) DepartmentName(_ context.Context, _ uint64, departmentID uint64) (string, bool) {
	name, ok := s.names[departmentID]
	return name, ok
}

func newTestService(t *testing.T, stats employee.WorkforceStats, results []attendance.DailyResultView) *Service {
	t.Helper()
	service, err := NewService(Options{
		Workforce:  stubWorkforce{stats: stats},
		Attendance: stubAttendance{results: results},
		Directory:  stubDirectory{names: map[uint64]string{7: "研发中心", 8: "客服部"}},
		Now:        func() time.Time { return time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service
}

func riskContext() context.Context {
	return tenant.WithContext(context.Background(), tenant.Context{TenantID: 1, UserID: 2, MembershipID: 3})
}

// TestScanFlagsDepartmentExitRate 验证部门离职占比达到阈值时给出高等级风险,
// 并且证据里包含该部门自己的离职人数(不是全租户合计)。
func TestScanFlagsDepartmentExitRate(t *testing.T) {
	service := newTestService(t, employee.WorkforceStats{
		TotalHeadcount:        20,
		HeadcountByDepartment: map[uint64]int{7: 10, 8: 10},
		ExitsByMonth:          map[string]int{"2027-03": 3},
		ExitsByDepartment:     map[uint64]int{7: 3},
	}, nil)
	result, err := service.Scan(riskContext(), ScanInput{From: "2027-03-01", To: "2027-03-31"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items = %d, want 1(只有研发中心超过阈值)", len(result.Items))
	}
	item := result.Items[0]
	// 10 人中离开 3 人即 30%,达到 high 阈值。
	if item.Code != RiskDepartmentExitRate || item.Severity != SeverityHigh {
		t.Fatalf("item = %+v", item)
	}
	if item.SubjectName != "研发中心" {
		t.Fatalf("subject = %q", item.SubjectName)
	}
	// 证据必须包含该部门自己的离职人数,而不是全租户 3 人由两个部门各显示一次。
	found := false
	for _, evidence := range item.Evidence {
		if evidence.Label == "观察期离职" && evidence.Value == "3 人" {
			found = true
		}
	}
	if !found {
		t.Fatalf("evidence = %+v", item.Evidence)
	}
	if item.Uncertainty == "" {
		t.Fatal("风险项必须带不确定性说明")
	}
}

// TestScanFlagsAttendanceAnomalies 验证连续考勤异常会被汇总成风险项。
func TestScanFlagsAttendanceAnomalies(t *testing.T) {
	results := make([]attendance.DailyResultView, 0, 4)
	for day := 1; day <= 4; day++ {
		results = append(results, attendance.DailyResultView{
			EmploymentID: "empl_1", WorkDate: "2027-03-0" + string(rune('0'+day)),
			Status: "late", LateMinutes: 15,
		})
	}
	// 只有两天异常的员工不应触发。
	results = append(results, attendance.DailyResultView{
		EmploymentID: "empl_2", WorkDate: "2027-03-01", Status: "late", LateMinutes: 5,
	})
	results = append(results, attendance.DailyResultView{
		EmploymentID: "empl_2", WorkDate: "2027-03-02", Status: "late", LateMinutes: 5,
	})
	service := newTestService(t, employee.WorkforceStats{TotalHeadcount: 2, HeadcountByDepartment: map[uint64]int{}}, results)
	result, err := service.Scan(riskContext(), ScanInput{From: "2027-03-01", To: "2027-03-31"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(result.Items))
	}
	item := result.Items[0]
	if item.Code != RiskAttendanceAnomaly || item.SubjectID != "empl_1" {
		t.Fatalf("item = %+v", item)
	}
	if item.Severity != SeverityMedium {
		t.Fatalf("severity = %s(4 天应命中中等级)", item.Severity)
	}
	if item.Uncertainty == "" {
		t.Fatal("风险项必须带不确定性说明")
	}
}

// TestScanRespectsWindowAndThresholds 验证小样本部门不提示,避免把个别离职放大。
func TestScanRespectsWindowAndThresholds(t *testing.T) {
	service := newTestService(t, employee.WorkforceStats{
		TotalHeadcount:        4,
		HeadcountByDepartment: map[uint64]int{8: 4},
		ExitsByMonth:          map[string]int{"2027-03": 1},
		ExitsByDepartment:     map[uint64]int{8: 1},
	}, nil)
	result, err := service.Scan(riskContext(), ScanInput{From: "2027-03-01", To: "2027-03-31"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(result.Items) != 0 {
		t.Fatalf("items = %+v(部门只有 4 人,不应提示)", result.Items)
	}
	if result.Notes == "" {
		t.Fatal("无风险项时应说明观察窗口内未发现信号")
	}
}
