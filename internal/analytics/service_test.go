package analytics

import (
	"context"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/tenant"
)

const (
	testTenantID     = uint64(7701)
	testUserID       = uint64(7702)
	testMembershipID = uint64(7703)
	testDepartmentID = uint64(7704)
)

type stubWorkforce struct {
	stats employee.WorkforceStats
	err   error
	calls int
}

func (s *stubWorkforce) WorkforceStats(context.Context, time.Time, time.Time) (employee.WorkforceStats, error) {
	s.calls++
	return s.stats, s.err
}

type stubLeave struct {
	stats attendance.LeaveStats
	err   error
}

func (s *stubLeave) LeaveStats(context.Context, time.Time, time.Time) (attendance.LeaveStats, error) {
	return s.stats, s.err
}

type stubOrg struct{}

func (stubOrg) DepartmentName(_ context.Context, _ uint64, departmentID uint64) (string, bool) {
	if departmentID == testDepartmentID {
		return "研发部", true
	}
	return "", false
}

func newTestService(t *testing.T) (*Service, *stubWorkforce, *stubLeave, context.Context) {
	t.Helper()
	workforce := &stubWorkforce{stats: employee.WorkforceStats{
		TotalHeadcount:        2,
		HeadcountByDepartment: map[uint64]int{testDepartmentID: 2},
		HiresByMonth:          map[string]int{"2026-10": 1, "2026-11": 1},
		ExitsByMonth:          map[string]int{"2026-11": 1},
	}}
	leave := &stubLeave{stats: attendance.LeaveStats{
		MinutesByLeaveType:  map[string]int64{"annual": 960, "sick": 240},
		LeaveTypeNames:      map[string]string{"annual": "年假", "sick": "病假"},
		PendingCount:        2,
		CountedApplications: 3,
		TotalDays:           "2.50",
	}}
	service, err := NewService(Options{Workforce: workforce, Leave: leave, Org: stubOrg{}})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, workforce, leave, ctx
}

func TestAnalyticsCatalog(t *testing.T) {
	service, _, _, ctx := newTestService(t)
	definitions, err := service.Catalog(ctx)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(definitions) != len(Catalog) {
		t.Fatalf("catalog size = %d", len(definitions))
	}
	for _, definition := range definitions {
		if definition.Code == "" || definition.Name == "" || definition.Unit == "" || definition.Permission != "analytics.metric.read" {
			t.Fatalf("incomplete definition = %+v", definition)
		}
	}
}

func TestAnalyticsQueryComposesMetrics(t *testing.T) {
	service, workforce, leave, ctx := newTestService(t)
	result, err := service.Query(ctx, QueryInput{
		Metrics:  []string{MetricHeadcount, MetricNewHires, MetricExits, MetricLeaveDays, MetricPendingLeave},
		FromDate: "2026-10-01",
		ToDate:   "2026-12-31",
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if workforce.calls != 1 || leave.stats.TotalDays == "" {
		t.Fatalf("sources not used: %+v", workforce.calls)
	}
	if result.From != "2026-10-01" || result.To != "2026-12-31" {
		t.Fatalf("range = %s..%s", result.From, result.To)
	}
	byCode := map[string]MetricResult{}
	for _, item := range result.Results {
		byCode[item.Code] = item
	}
	headcount := byCode[MetricHeadcount]
	if headcount.Total != "2" || len(headcount.Points) != 1 || headcount.Points[0].DimensionLabel != "研发部" {
		t.Fatalf("headcount = %+v", headcount)
	}
	hires := byCode[MetricNewHires]
	if hires.Total != "2" || len(hires.Points) != 2 || hires.Points[0].DimensionLabel != "2026-10" {
		t.Fatalf("hires = %+v", hires)
	}
	exits := byCode[MetricExits]
	if exits.Total != "1" || len(exits.Points) != 1 {
		t.Fatalf("exits = %+v", exits)
	}
	leaveDays := byCode[MetricLeaveDays]
	if leaveDays.Total != "2.50" || len(leaveDays.Points) != 2 || leaveDays.Points[0].DimensionLabel != "年假" {
		t.Fatalf("leave days = %+v", leaveDays)
	}
	if leaveDays.Points[0].Value != "2.00" {
		t.Fatalf("annual leave days = %s", leaveDays.Points[0].Value)
	}
	pending := byCode[MetricPendingLeave]
	if pending.Total != "2" {
		t.Fatalf("pending = %+v", pending)
	}
}

func TestAnalyticsQueryValidation(t *testing.T) {
	service, _, _, ctx := newTestService(t)
	if _, err := service.Query(ctx, QueryInput{}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty metrics error = %v", err)
	}
	if _, err := service.Query(ctx, QueryInput{Metrics: []string{"unknown.metric"}}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("unknown metric error = %v", err)
	}
	if _, err := service.Query(ctx, QueryInput{Metrics: []string{MetricHeadcount}, FromDate: "bad"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("bad date error = %v", err)
	}
	if _, err := service.Query(ctx, QueryInput{Metrics: []string{MetricHeadcount}, FromDate: "2026-12-31", ToDate: "2026-10-01"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("reversed range error = %v", err)
	}
	// Default range is the last three months.
	result, err := service.Query(ctx, QueryInput{Metrics: []string{MetricHeadcount}})
	if err != nil {
		t.Fatalf("default range query: %v", err)
	}
	if !strings.HasPrefix(result.From, "20") || result.To == "" {
		t.Fatalf("default range = %s..%s", result.From, result.To)
	}
}

func TestAnalyticsSourceErrorPropagates(t *testing.T) {
	service, workforce, _, ctx := newTestService(t)
	workforce.err = apperr.DependencyUnavailable
	if _, err := service.Query(ctx, QueryInput{Metrics: []string{MetricHeadcount}}); err == nil {
		t.Fatal("source error should propagate")
	}
}
