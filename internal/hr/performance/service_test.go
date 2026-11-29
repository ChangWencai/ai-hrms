package performance

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(4101)
	testUserID       = uint64(4102)
	testMembershipID = uint64(4103)
	testEmploymentID = uint64(4104)
)

type stubEmployment struct{}

func (stubEmployment) PayrollEmployments(context.Context) ([]employee.PayrollEmployment, error) {
	return []employee.PayrollEmployment{{EmploymentID: testEmploymentID, EmployeeID: 1, EmployeeName: "张三", Status: "active", HiredOn: "2026-01-05"}}, nil
}

func (stubEmployment) SelfEmploymentIDs(context.Context) ([]uint64, error) {
	return []uint64{testEmploymentID}, nil
}

func (stubEmployment) ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error) {
	return nil, nil
}

func newTestService(t *testing.T) (*Service, context.Context) {
	t.Helper()
	dsn := "file:performance_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), audit.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 200000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	service, err := NewService(Options{Store: store, Cipher: cipher, Employment: stubEmployment{}})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, ctx
}

func TestPerformanceReviewFlow(t *testing.T) {
	service, ctx := newTestService(t)
	cycle, err := service.CreateCycle(ctx, CreateCycleInput{
		Code: "2026Q4", Name: "2026 年第四季度", CycleType: "quarterly",
		StartsOn: "2026-10-01", EndsOn: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	if cycle.Status != CycleDraft || len(cycle.AllowedActions) == 0 {
		t.Fatalf("cycle view = %+v", cycle)
	}
	cycleID, _ := ids.Decode(ids.PerfCycle, cycle.CycleID)
	opened, err := service.OpenCycle(ctx, cycleID)
	if err != nil || opened.Status != CycleOpen {
		t.Fatalf("open cycle = %+v, %v", opened, err)
	}

	template, err := service.CreateTemplate(ctx, CreateTemplateInput{
		Code: "eng", Name: "工程岗评价表",
		Sections: []SectionView{
			{Code: "delivery", Title: "交付质量", SectionType: "rating"},
			{Code: "collaboration", Title: "协作", SectionType: "rating"},
		},
	})
	if err != nil {
		t.Fatalf("create template: %v", err)
	}
	if len(template.Sections) != 2 || template.Status != "active" {
		t.Fatalf("template view = %+v", template)
	}
	templateID, _ := ids.Decode(ids.PerfTemplate, template.TemplateID)

	review, err := service.CreateReview(ctx, CreateReviewInput{
		CycleID: cycleID, TemplateID: templateID, SubjectEmploymentID: testEmploymentID, ReviewType: ReviewSelf,
	})
	if err != nil {
		t.Fatalf("create review: %v", err)
	}
	if review.ReviewType != ReviewSelf || review.SubjectName != "张三" || len(review.Ratings) != 2 {
		t.Fatalf("review view = %+v", review)
	}
	reviewID, _ := ids.Decode(ids.PerfReview, review.ReviewID)
	// Duplicate participant review is rejected.
	if _, err := service.CreateReview(ctx, CreateReviewInput{
		CycleID: cycleID, TemplateID: templateID, SubjectEmploymentID: testEmploymentID, ReviewType: ReviewSelf,
	}); !apperr.Is(err, "PERFORMANCE_REVIEW_EXISTS") {
		t.Fatalf("duplicate review error = %v", err)
	}

	added, err := service.AddGoal(ctx, reviewID, AddGoalInput{Title: "完成核心模块交付", Target: "按期上线"})
	if err != nil || len(added.Goals) != 1 {
		t.Fatalf("add goal = %+v, %v", added, err)
	}
	sectionIDs := make([]string, 0, len(review.Ratings))
	for _, rating := range review.Ratings {
		sectionIDs = append(sectionIDs, rating.SectionID)
	}
	// Invalid rating level is rejected.
	if _, err := service.SubmitReview(ctx, reviewID, SubmitReviewInput{
		OverallRating: "X", Ratings: []RatingInput{{SectionID: sectionIDs[0], Rating: "A"}},
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid rating error = %v", err)
	}
	submitted, err := service.SubmitReview(ctx, reviewID, SubmitReviewInput{
		OverallRating: "A", Narrative: "全年表现稳定",
		Ratings: []RatingInput{
			{SectionID: sectionIDs[0], Rating: "A", Comments: "交付质量高"},
			{SectionID: sectionIDs[1], Rating: "B", Comments: "跨团队协作顺畅"},
		},
	})
	if err != nil {
		t.Fatalf("submit review: %v", err)
	}
	if submitted.Status != ReviewSubmitted || submitted.OverallRating != "A" || submitted.Narrative != "全年表现稳定" {
		t.Fatalf("submitted review = %+v", submitted)
	}
	if submitted.Ratings[0].Rating != "A" || submitted.Ratings[0].Comments != "交付质量高" {
		t.Fatalf("rating projection = %+v", submitted.Ratings[0])
	}
	// Re-submitting a submitted review fails closed.
	if _, err := service.SubmitReview(ctx, reviewID, SubmitReviewInput{OverallRating: "B"}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("resubmit error = %v", err)
	}
	acknowledged, err := service.AcknowledgeReview(ctx, reviewID)
	if err != nil || acknowledged.Status != ReviewAcknowledged || acknowledged.AcknowledgedAt == nil {
		t.Fatalf("acknowledge = %+v, %v", acknowledged, err)
	}
	distribution, err := service.CycleDistribution(ctx, cycleID)
	if err != nil || distribution.Total != 1 || distribution.Submitted != 1 || distribution.Counts["A"] != 1 {
		t.Fatalf("distribution = %+v, %v", distribution, err)
	}
}

func TestPerformanceValidation(t *testing.T) {
	service, ctx := newTestService(t)
	if _, err := service.CreateCycle(ctx, CreateCycleInput{Code: "", Name: ""}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty cycle error = %v", err)
	}
	if _, err := service.CreateCycle(ctx, CreateCycleInput{
		Code: "bad", Name: "错误区间", StartsOn: "2026-12-31", EndsOn: "2026-10-01",
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("reversed period error = %v", err)
	}
	if _, err := service.CreateTemplate(ctx, CreateTemplateInput{Code: "empty", Name: "空模板"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty template error = %v", err)
	}
	// Creating a review requires an open cycle.
	cycle, err := service.CreateCycle(ctx, CreateCycleInput{
		Code: "2027Q1", Name: "2027 Q1", StartsOn: "2027-01-01", EndsOn: "2027-03-31",
	})
	if err != nil {
		t.Fatalf("cycle: %v", err)
	}
	template, err := service.CreateTemplate(ctx, CreateTemplateInput{
		Code: "std", Name: "标准模板", Sections: []SectionView{{Code: "s1", Title: "维度"}},
	})
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	cycleID, _ := ids.Decode(ids.PerfCycle, cycle.CycleID)
	templateID, _ := ids.Decode(ids.PerfTemplate, template.TemplateID)
	if _, err := service.CreateReview(ctx, CreateReviewInput{
		CycleID: cycleID, TemplateID: templateID, SubjectEmploymentID: testEmploymentID, ReviewType: ReviewSelf,
	}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("draft cycle review error = %v", err)
	}
}

// TestInterviewNotesAppendAndList 验证面谈记录只追加不覆盖,且内容解密可读。
func TestInterviewNotesAppendAndList(t *testing.T) {
	service, ctx := newTestService(t)
	cycle, err := service.CreateCycle(ctx, CreateCycleInput{
		Code: "2027Q1", Name: "2027 一季度", CycleType: "quarterly",
		StartsOn: "2027-01-01", EndsOn: "2027-03-31",
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	cycleID, _ := ids.Decode(ids.PerfCycle, cycle.CycleID)
	if _, err := service.OpenCycle(ctx, cycleID); err != nil {
		t.Fatalf("open cycle: %v", err)
	}
	template, err := service.CreateTemplate(ctx, CreateTemplateInput{
		Code: "eng2", Name: "工程岗评价表",
		Sections: []SectionView{{Code: "delivery", Title: "交付质量", SectionType: "rating"}},
	})
	if err != nil {
		t.Fatalf("create template: %v", err)
	}
	templateID, _ := ids.Decode(ids.PerfTemplate, template.TemplateID)
	review, err := service.CreateReview(ctx, CreateReviewInput{
		CycleID: cycleID, TemplateID: templateID, SubjectEmploymentID: testEmploymentID, ReviewType: ReviewSelf,
	})
	if err != nil {
		t.Fatalf("create review: %v", err)
	}
	reviewID, _ := ids.Decode(ids.PerfReview, review.ReviewID)

	notes, err := service.AddInterviewNote(ctx, reviewID, InterviewNoteInput{
		InterviewedAt: "2027-03-20", Summary: "本季度交付稳定", Agreements: "下季度承担模块负责人", NextSteps: "补充技术分享",
	})
	if err != nil {
		t.Fatalf("add note: %v", err)
	}
	if len(notes) != 1 || notes[0].Summary != "本季度交付稳定" {
		t.Fatalf("notes = %+v", notes)
	}
	if notes[0].Agreements != "下季度承担模块负责人" || notes[0].NextSteps != "补充技术分享" {
		t.Fatalf("note details = %+v", notes[0])
	}
	// 再追加一条,历史应保留两条。
	notes, err = service.AddInterviewNote(ctx, reviewID, InterviewNoteInput{Summary: "复谈:确认调整目标"})
	if err != nil {
		t.Fatalf("add second note: %v", err)
	}
	if len(notes) != 2 {
		t.Fatalf("notes = %d, want 2(保留历史)", len(notes))
	}
	// 内容全空应被拒绝。
	if _, err := service.AddInterviewNote(ctx, reviewID, InterviewNoteInput{InterviewedAt: "2027-03-21"}); err == nil {
		t.Fatal("空面谈记录应被拒绝")
	}
}
