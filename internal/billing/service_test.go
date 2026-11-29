package billing

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/notification"
	"example.com/aihr/hrms/internal/platform/apperr"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTestService(t *testing.T) (*Service, context.Context) {
	t.Helper()
	dsn := "file:billing_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(Models()...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// tenant_usage_monthly 归平台用量域,账单生成只读它;测试里建最小结构。
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS tenant_usage_monthly (
		tenant_id integer, id integer, period_start datetime,
		active_employees integer default 0, ai_input_tokens integer default 0,
		ai_output_tokens integer default 0, ai_runs integer default 0,
		parsed_documents integer default 0, file_bytes integer default 0,
		created_at datetime, updated_at datetime,
		PRIMARY KEY (tenant_id, id)
	)`).Error; err != nil {
		t.Fatalf("create usage table: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 700000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	service, err := NewService(Options{
		Store: store,
		Now:   func() time.Time { return time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	return service, context.Background()
}

// TestPlanLifecycle 验证套餐创建、重复编码拒绝与下架。
func TestPlanLifecycle(t *testing.T) {
	service, ctx := newTestService(t)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{
		Code: "starter", Name: "入门版", Description: "适合小团队",
		MonthlyPriceCents: 9900, SeatQuota: 20, AIRunsPerMonth: 200, AITokenQuota: 1000000,
	})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	if plan.PlanCode != "starter" || plan.MonthlyPriceCents != 9900 || plan.Status != PlanActive {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Description != "适合小团队" || plan.Currency != "CNY" {
		t.Fatalf("plan extras = %+v", plan)
	}
	storedPlan, err := service.store.PlanByID(ctx, mustParseID(t, plan.PlanID))
	if err != nil {
		t.Fatalf("load created plan: %v", err)
	}
	limits := decodeLimits(storedPlan.LimitsJSON)
	if limits.AITokenQuota == nil || *limits.AITokenQuota != 1000000 {
		t.Fatalf("token quota = %v, want 1000000", limits.AITokenQuota)
	}
	if limits.AIRunsPerMonth == nil || *limits.AIRunsPerMonth != 200 {
		t.Fatalf("AI run quota = %v, want 200", limits.AIRunsPerMonth)
	}
	if plan.AIRunsPerMonth == nil || *plan.AIRunsPerMonth != 200 {
		t.Fatalf("plan AI run quota = %v, want 200", plan.AIRunsPerMonth)
	}
	// 重复编码必须拒绝,否则会污染订阅引用。
	if _, err := service.CreatePlan(ctx, CreatePlanInput{Code: "starter", Name: "重复"}); err == nil {
		t.Fatal("重复套餐编码应被拒绝")
	}
	planID := mustParseID(t, plan.PlanID)
	updated, err := service.UpdatePlan(ctx, planID, UpdatePlanInput{Status: PlanRetired})
	if err != nil {
		t.Fatalf("update plan: %v", err)
	}
	if updated.Status != PlanRetired {
		t.Fatalf("status = %s", updated.Status)
	}
	// 价格调整应写回 limits_json。
	price := uint64(12900)
	repriced, err := service.UpdatePlan(ctx, planID, UpdatePlanInput{MonthlyPriceCents: &price})
	if err != nil {
		t.Fatalf("reprice: %v", err)
	}
	if repriced.MonthlyPriceCents != 12900 {
		t.Fatalf("price = %d", repriced.MonthlyPriceCents)
	}
	unlimited := uint64(0)
	unlimitedSeats := uint32(0)
	cleared, err := service.UpdatePlan(ctx, planID, UpdatePlanInput{
		SeatQuota: &unlimitedSeats, AIRunsPerMonth: &unlimited, AITokenQuota: &unlimited,
	})
	if err != nil {
		t.Fatalf("clear plan quotas: %v", err)
	}
	if cleared.SeatQuota != nil || cleared.AIRunsPerMonth != nil || cleared.AITokenQuota != nil {
		t.Fatalf("zero quotas should mean unlimited, got %+v", cleared)
	}
}

func TestLegacyAIRunLimitIsNotATokenQuota(t *testing.T) {
	runLimit := uint64(200)
	limits := PlanLimits{AIRunsPerMonth: &runLimit}

	if limits.TokenQuota() != nil {
		t.Fatalf("legacy AI run limit %d was exposed as a token quota", runLimit)
	}
}

// TestAssignSubscriptionClosesPreviousPeriod 验证换套餐时旧订阅期被关闭,
// 历史保留,且下一期从生效日前一天结束。
func TestAssignSubscriptionClosesPreviousPeriod(t *testing.T) {
	service, ctx := newTestService(t)
	starter, err := service.CreatePlan(ctx, CreatePlanInput{
		Code: "starter", Name: "入门版", SeatQuota: 20, AIRunsPerMonth: 200, AITokenQuota: 1000000,
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	pro, err := service.CreatePlan(ctx, CreatePlanInput{Code: "pro", Name: "专业版"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	starterID := mustParseID(t, starter.PlanID)
	proID := mustParseID(t, pro.PlanID)

	tenantID := uint64(9001)
	first, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: starterID, StartsOn: "2027-01-01", EndsOn: "2027-06-30", BillingPeriod: PeriodMonthly,
	})
	if err != nil {
		t.Fatalf("assign: %v", err)
	}
	if first.Status != SubscriptionActive || first.EndsOn == nil || *first.EndsOn != "2027-06-30" {
		t.Fatalf("first = %+v", first)
	}
	if first.SeatQuota == nil || *first.SeatQuota != 20 ||
		first.AIRunsPerMonth == nil || *first.AIRunsPerMonth != 200 ||
		first.AITokenQuota == nil || *first.AITokenQuota != 1000000 {
		t.Fatalf("subscription plan quotas = %+v", first)
	}
	// 升级到专业版,从 2027-03-01 开始:旧期应关闭在 2027-02-28。
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: proID, StartsOn: "2027-03-01",
	}); err != nil {
		t.Fatalf("reassign: %v", err)
	}
	history, err := service.History(ctx, tenantID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history = %d, want 2(保留历史)", len(history))
	}
	var superseded *SubscriptionView
	for i := range history {
		if history[i].Status == SubscriptionSuperseded {
			superseded = &history[i]
		}
	}
	if superseded == nil {
		t.Fatalf("history = %+v", history)
	}
	if superseded.EndsOn == nil || *superseded.EndsOn != "2027-02-28" {
		t.Fatalf("closed on = %v, want 2027-02-28", superseded.EndsOn)
	}
	current, err := service.CurrentSubscription(ctx, tenantID)
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if current.PlanCode != "pro" {
		t.Fatalf("current plan = %s", current.PlanCode)
	}
}

// TestRenewExtendsFromLaterOfNowOrEnd 验证续费从「今天」与「原结束日」的较晚者
// 起算,避免重复购买已过去的月份。
func TestRenewExtendsFromLaterOfNowOrEnd(t *testing.T) {
	service, ctx := newTestService(t)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{Code: "pro", Name: "专业版"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	tenantID := uint64(9002)
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: planID, StartsOn: "2026-01-01", EndsOn: "2026-12-31",
	}); err != nil {
		t.Fatalf("assign: %v", err)
	}
	// 当前时间 2027-01-15 已过期 > 2026-12-31,应从今天起算 12 个月到 2028-01-15。
	renewed, err := service.Renew(ctx, tenantID, RenewInput{Months: 12})
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if renewed.EndsOn == nil || *renewed.EndsOn != "2028-01-15" {
		t.Fatalf("endsOn = %v, want 2028-01-15", renewed.EndsOn)
	}
	// 再续 6 个月应叠加在原结束日之上。
	again, err := service.Renew(ctx, tenantID, RenewInput{Months: 6})
	if err != nil {
		t.Fatalf("renew again: %v", err)
	}
	if again.EndsOn == nil || *again.EndsOn != "2028-07-15" {
		t.Fatalf("endsOn = %v, want 2028-07-15", again.EndsOn)
	}
}

// TestAssignRejectsRetiredPlan 验证已下架套餐不能用于新订阅。
func TestAssignRejectsRetiredPlan(t *testing.T) {
	service, ctx := newTestService(t)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{Code: "legacy", Name: "旧版"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	if _, err := service.UpdatePlan(ctx, planID, UpdatePlanInput{Status: PlanRetired}); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := service.AssignSubscription(ctx, uint64(9003), AssignSubscriptionInput{PlanID: planID}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("retired plan error = %v", err)
	}
}

// TestCurrentSubscriptionMissingReturnsNotFound 验证未开通订阅时服务层返回
// NOT_FOUND(而不是 500),前端据此显示"尚未开通订阅"。
func TestCurrentSubscriptionMissingReturnsNotFound(t *testing.T) {
	service, ctx := newTestService(t)
	if _, err := service.CurrentSubscription(ctx, uint64(9100)); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("error = %v, want RESOURCE_NOT_FOUND", err)
	}
}

// mustParseID parses the numeric identifier produced by the view helpers.
func mustParseID(t *testing.T, raw string) uint64 {
	t.Helper()
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		t.Fatalf("parse id %q: %v", raw, err)
	}
	return value
}

// TestExpiringSubscriptionFlag 验证订阅到期前会被标记为临期并给出剩余天数,
// 且平台能查到临期订阅列表(SAAS-003 到期提醒)。
func TestExpiringSubscriptionFlag(t *testing.T) {
	service, ctx := newTestService(t)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{Code: "pro", Name: "专业版"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	tenantID := uint64(9004)
	// 当前时间 2027-01-15,到期日 2027-01-25 → 剩 10 天,落在 15 天提醒窗口内。
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: planID, StartsOn: "2026-01-01", EndsOn: "2027-01-25",
	}); err != nil {
		t.Fatalf("assign: %v", err)
	}
	current, err := service.CurrentSubscription(ctx, tenantID)
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if !current.ExpiringSoon {
		t.Fatalf("subscription should be flagged expiring soon: %+v", current)
	}
	if current.DaysUntilExpiry == nil || *current.DaysUntilExpiry != 10 {
		t.Fatalf("days until expiry = %v, want 10", current.DaysUntilExpiry)
	}
	expiring, err := service.ExpiringSubscriptions(ctx, 15)
	if err != nil {
		t.Fatalf("expiring list: %v", err)
	}
	if len(expiring) != 1 || expiring[0].TenantID == "" {
		t.Fatalf("expiring = %+v", expiring)
	}
}

// TestDistantSubscriptionIsNotExpiringSoon 验证远离到期日的订阅不被标记。
func TestDistantSubscriptionIsNotExpiringSoon(t *testing.T) {
	service, ctx := newTestService(t)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{Code: "pro", Name: "专业版"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	tenantID := uint64(9005)
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: planID, StartsOn: "2026-01-01", EndsOn: "2027-12-31",
	}); err != nil {
		t.Fatalf("assign: %v", err)
	}
	current, err := service.CurrentSubscription(ctx, tenantID)
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if current.ExpiringSoon {
		t.Fatalf("distant subscription must not be expiring soon: %+v", current)
	}
}

type stubOwners struct{ ids map[uint64][]uint64 }

func (s stubOwners) OwnerMembershipIDs(_ context.Context, tenantID uint64) ([]uint64, error) {
	return s.ids[tenantID], nil
}

type stubNotifier struct {
	db   *gorm.DB
	now  func() time.Time
	sent []string
}

// Notify mimics the production notifier: it persists a notification row so the
// per-day dedupe query has something to find.
// nowValue mirrors the service clock so dedupe windows line up in tests.
func (s *stubNotifier) nowValue() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

func (s *stubNotifier) Notify(_ context.Context, tx *gorm.DB, tenantID uint64, input notification.NotifyInput) error {
	s.sent = append(s.sent, fmt.Sprintf("%d:%d:%s", tenantID, input.RecipientMembershipID, input.TemplateCode))
	template := input.TemplateCode
	if s.db != nil {
		record := map[string]any{
			"tenant_id":               tenantID,
			"id":                      tenantID*1000 + uint64(len(s.sent)),
			"recipient_membership_id": input.RecipientMembershipID,
			"channel_code":            "in_app",
			"template_code":           template,
			"status":                  "sent",
			"created_at":              s.nowValue(),
		}
		if err := s.db.Table("notifications").Create(record).Error; err != nil {
			return err
		}
	}
	return nil
}

// TestRemindExpiringSubscriptionsSendsOncePerDay 验证临期订阅会给租户 owner
// 推送站内信,且同一天重复扫描不会重复发送(去重)。
func TestRemindExpiringSubscriptionsSendsOncePerDay(t *testing.T) {
	service, ctx := newTestService(t)
	if err := service.store.DB().AutoMigrate(notification.Models()...); err != nil {
		t.Fatalf("migrate notifications: %v", err)
	}
	plan, err := service.CreatePlan(ctx, CreatePlanInput{Code: "pro", Name: "专业版"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	tenantID := uint64(9200)
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: planID, StartsOn: "2026-01-01", EndsOn: "2027-01-20",
	}); err != nil {
		t.Fatalf("assign: %v", err)
	}
	notifier := &stubNotifier{db: service.store.DB(), now: func() time.Time { return time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC) }}
	service.SetReminderSources(stubOwners{ids: map[uint64][]uint64{tenantID: {9301, 9302}}}, notifier)

	sent, err := service.RemindExpiringSubscriptions(ctx, 15)
	if err != nil {
		t.Fatalf("remind: %v", err)
	}
	if sent != 2 || len(notifier.sent) != 2 {
		t.Fatalf("sent = %d, notifier = %v", sent, notifier.sent)
	}
	// 同日再次扫描应被去重跳过。
	again, err := service.RemindExpiringSubscriptions(ctx, 15)
	if err != nil {
		t.Fatalf("remind again: %v", err)
	}
	if again != 0 {
		t.Fatalf("second scan sent = %d, want 0(同日去重)", again)
	}
}

// TestRemindSkipsWhenSourcesMissing 验证未注入依赖时扫描不发通知也不报错。
func TestRemindSkipsWhenSourcesMissing(t *testing.T) {
	service, ctx := newTestService(t)
	sent, err := service.RemindExpiringSubscriptions(ctx, 15)
	if err != nil {
		t.Fatalf("remind: %v", err)
	}
	if sent != 0 {
		t.Fatalf("sent = %d, want 0", sent)
	}
}

// TestGenerateInvoiceComputesPlanAndUsage 验证账单金额 = 套餐月费 +
// 超出套餐额度的 AI Token 费用,且同账期重复生成返回同一张账单。
func TestGenerateInvoiceComputesPlanAndUsage(t *testing.T) {
	service, ctx := newTestService(t)
	quota := uint64(1000)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{
		Code: "pro", Name: "专业版", MonthlyPriceCents: 29900, AITokenQuota: quota,
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	tenantID := uint64(9500)
	if _, assignErr := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: planID, StartsOn: "2027-01-01",
	}); assignErr != nil {
		t.Fatalf("assign: %v", assignErr)
	}
	// 造一条当月用量:AI 用量 3000 token(超出额度 2000)。
	usage := map[string]any{
		"tenant_id": tenantID, "id": uint64(1),
		"period_start": time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "ai_runs": 12,
		"ai_input_tokens": 2000, "ai_output_tokens": 1000,
		"active_employees": 30,
	}
	if createErr := service.store.DB().Table("tenant_usage_monthly").Create(usage).Error; createErr != nil {
		t.Fatalf("seed usage: %v", createErr)
	}
	invoice, err := service.GenerateInvoice(ctx, tenantID, "2027-01")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if invoice.PlanAmountCents != 29900 {
		t.Fatalf("plan amount = %d", invoice.PlanAmountCents)
	}
	if invoice.AITokens != 3000 || invoice.AIRuns != 12 {
		t.Fatalf("usage = %d tokens / %d runs", invoice.AITokens, invoice.AIRuns)
	}
	// 超出 2000 token,按 2 分/千 token → 4 分。
	if invoice.AIAmountCents != 4 {
		t.Fatalf("ai amount = %d, want 4", invoice.AIAmountCents)
	}
	if invoice.TotalAmountCents != 29904 {
		t.Fatalf("total = %d", invoice.TotalAmountCents)
	}
	// 同账期重复生成必须返回同一张账单。
	again, err := service.GenerateInvoice(ctx, tenantID, "2027-01")
	if err != nil {
		t.Fatalf("regenerate: %v", err)
	}
	if again.InvoiceNo != invoice.InvoiceNo {
		t.Fatalf("regenerated invoice = %s, want %s", again.InvoiceNo, invoice.InvoiceNo)
	}
	bills, err := service.ListInvoices(ctx, tenantID, 12)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(bills) != 1 {
		t.Fatalf("bills = %d, want 1", len(bills))
	}
}

// TestGenerateInvoiceWithinQuotaHasNoAISurcharge 验证未超额度时不收 AI 费用。
func TestGenerateInvoiceWithinQuotaHasNoAISurcharge(t *testing.T) {
	service, ctx := newTestService(t)
	plan, err := service.CreatePlan(ctx, CreatePlanInput{
		Code: "starter", Name: "入门版", MonthlyPriceCents: 9900, AITokenQuota: 5000,
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	planID := mustParseID(t, plan.PlanID)
	tenantID := uint64(9501)
	if _, assignErr := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{PlanID: planID}); assignErr != nil {
		t.Fatalf("assign: %v", assignErr)
	}
	invoice, err := service.GenerateInvoice(ctx, tenantID, "2027-02")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if invoice.AIAmountCents != 0 {
		t.Fatalf("ai amount = %d, want 0", invoice.AIAmountCents)
	}
	if invoice.TotalAmountCents != 9900 {
		t.Fatalf("total = %d, want 9900", invoice.TotalAmountCents)
	}
}

func TestGenerateInvoiceUsesHistoricalPlanAndRejectsPartialPeriod(t *testing.T) {
	service, ctx := newTestService(t)
	starter, err := service.CreatePlan(ctx, CreatePlanInput{
		Code: "starter", Name: "入门版", MonthlyPriceCents: 9900,
	})
	if err != nil {
		t.Fatalf("create starter plan: %v", err)
	}
	pro, err := service.CreatePlan(ctx, CreatePlanInput{
		Code: "pro", Name: "专业版", MonthlyPriceCents: 29900,
	})
	if err != nil {
		t.Fatalf("create pro plan: %v", err)
	}

	tenantID := uint64(9502)
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: mustParseID(t, starter.PlanID), StartsOn: "2027-01-01",
	}); err != nil {
		t.Fatalf("assign starter plan: %v", err)
	}
	if _, err := service.AssignSubscription(ctx, tenantID, AssignSubscriptionInput{
		PlanID: mustParseID(t, pro.PlanID), StartsOn: "2027-02-15",
	}); err != nil {
		t.Fatalf("assign pro plan: %v", err)
	}

	january, err := service.GenerateInvoice(ctx, tenantID, "2027-01")
	if err != nil {
		t.Fatalf("generate historical invoice: %v", err)
	}
	if january.PlanCode != "starter" || january.PlanAmountCents != 9900 {
		t.Fatalf("historical plan = %q at %d cents, want starter at 9900 cents", january.PlanCode, january.PlanAmountCents)
	}

	if _, err := service.GenerateInvoice(ctx, tenantID, "2027-02"); err == nil {
		t.Fatal("expected partial-month plan change to be rejected")
	}
}
