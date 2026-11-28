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

func TestCreatePunchRecordsSelfPunchIdempotently(t *testing.T) {
	env := newTestEnvironment(t)
	service, ctx := env.service, env.ctx
	punchedAt := time.Date(2026, 3, 2, 1, 0, 0, 0, time.UTC)
	meta := RequestMeta{IdempotencyKey: "punch-key-1"}

	view, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: PunchTypeIn, PunchedAt: punchedAt.Format(time.RFC3339)}, meta)
	if err != nil {
		t.Fatalf("create punch: %v", err)
	}
	if view.PunchType != PunchTypeIn || view.SourceCode != PunchSourceWeb {
		t.Fatalf("view = %+v", view)
	}

	// 同一幂等键重放必须返回同一条记录,而不是新建第二行。
	replay, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: PunchTypeIn, PunchedAt: punchedAt.Format(time.RFC3339)}, meta)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replay.PunchID != view.PunchID {
		t.Fatalf("replay punch id = %s, want %s", replay.PunchID, view.PunchID)
	}

	// 不同幂等键、同一时刻同一类型:由 source event 唯一键收敛,仍只有一条。
	duplicate, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: PunchTypeIn, PunchedAt: punchedAt.Format(time.RFC3339)},
		RequestMeta{IdempotencyKey: "punch-key-2"})
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	if duplicate.PunchID != view.PunchID {
		t.Fatalf("duplicate punch id = %s, want %s", duplicate.PunchID, view.PunchID)
	}

	var count int64
	if err := env.db.Model(&Punch{}).Where("tenant_id = ?", testTenantID).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("punches = %d, want 1", count)
	}
}

func TestCreatePunchValidatesInput(t *testing.T) {
	env := newTestEnvironment(t)
	service, ctx := env.service, env.ctx

	if _, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: PunchTypeIn}, RequestMeta{}); err == nil {
		t.Fatal("missing idempotency key must be rejected")
	}
	if _, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: "sideways"}, RequestMeta{IdempotencyKey: "k"}); err == nil {
		t.Fatal("invalid punch type must be rejected")
	}
	future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if _, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: PunchTypeOut, PunchedAt: future}, RequestMeta{IdempotencyKey: "k2"}); err == nil {
		t.Fatal("future punch must be rejected")
	}
	if _, err := service.CreatePunch(ctx, CreatePunchInput{PunchType: PunchTypeOut, PunchedAt: "not-a-time"}, RequestMeta{IdempotencyKey: "k3"}); err == nil {
		t.Fatal("malformed timestamp must be rejected")
	}
}

func TestResolveSelfEmploymentRejectsOtherEmployment(t *testing.T) {
	env := newTestEnvironment(t)
	if _, err := env.service.ResolveSelfEmployment(env.ctx, testEmploymentID); err != nil {
		t.Fatalf("own employment should resolve: %v", err)
	}
	// 传入不属于本人的用工关系必须失败,防止越权读取他人考勤。
	if _, err := env.service.ResolveSelfEmployment(env.ctx, testEmploymentID+99); err == nil {
		t.Fatal("foreign employment must be rejected")
	}
}
