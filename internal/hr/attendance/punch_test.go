package attendance

import (
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
)

func TestListPunchesFiltersByEmploymentAndDate(t *testing.T) {
	env := newTestEnvironment(t)
	service, ctx, db := env.service, env.ctx, env.db
	punchID, _ := service.store.NewID()
	record := Punch{
		TenantID: testTenantID, ID: punchID, EmploymentID: testEmploymentID,
		SourceCode: "manual", PunchType: "in", PunchedAtUTC: time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC), Timezone: "Asia/Shanghai",
	}
	if err := db.Create(&record).Error; err != nil {
		t.Fatalf("seed punch: %v", err)
	}
	views, err := service.ListPunches(ctx, testEmploymentID, "2026-03-01", "2026-03-03", 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(views) != 1 || views[0].PunchType != "in" {
		t.Fatalf("views = %+v", views)
	}
	if views[0].PunchID != ids.Encode(ids.AttendancePunch, punchID) {
		t.Fatalf("punch id = %s", views[0].PunchID)
	}
	if _, err := service.ListPunches(ctx, 0, "", "", 10); err == nil {
		t.Fatal("missing employment must be rejected")
	}
	// 非法日期必须报错,不能被静默忽略而返回未过滤数据。
	if _, err := service.ListPunches(ctx, testEmploymentID, "2026-13-99", "", 10); err == nil {
		t.Fatal("invalid from must be rejected")
	}
	// 开始晚于结束时必须是校验错误,而不是静默返回空集。
	if _, err := service.ListPunches(ctx, testEmploymentID, "2026-03-05", "2026-03-01", 10); err == nil {
		t.Fatal("inverted range must be rejected")
	}
	empty, emptyErr := service.ListPunches(ctx, testEmploymentID, "2026-04-01", "2026-04-02", 10)
	if emptyErr != nil || len(empty) != 0 {
		t.Fatalf("out-of-range = %+v, %v", empty, emptyErr)
	}
}
