package recruitment

import (
	"context"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(6101)
	testUserID       = uint64(6102)
	testMembershipID = uint64(6103)
	testDepartmentID = uint64(6104)
	testPositionID   = uint64(6105)
)

type stubIdentity struct{}

func (stubIdentity) MembershipExists(context.Context, uint64, uint64) (bool, error) { return true, nil }

type stubOrg struct{}

func (stubOrg) DepartmentExists(context.Context, uint64, uint64) (bool, error) { return true, nil }
func (stubOrg) DepartmentName(context.Context, uint64, uint64) (string, bool) {
	return "研发部", true
}
func (stubOrg) PositionExists(context.Context, uint64, uint64) (bool, error) { return true, nil }

type stubHire struct{ calls int }

func (s *stubHire) CreateOnboardingFromHire(context.Context, employee.HireOnboardingInput) (employee.HireOnboardingResult, error) {
	s.calls++
	return employee.HireOnboardingResult{CaseID: "ob_test", EmployeeID: 9001, EmploymentID: 9002}, nil
}

func newTestService(t *testing.T) (*Service, context.Context) {
	t.Helper()
	dsn := "file:recruitment_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), audit.Models()...)
	models = append(models, idempotency.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 400000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}

	idempotencyStore, idemErr := idempotency.NewStore(nextID)
	if idemErr != nil {
		t.Fatalf("idempotency store: %v", idemErr)
	}
	service, err := NewService(Options{Store: store, Cipher: cipher, Identity: stubIdentity{}, Org: stubOrg{}, Hire: &stubHire{}, Idempotency: idempotencyStore})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, ctx
}

func TestRecruitmentFlow(t *testing.T) {
	service, ctx := newTestService(t)
	requisition, err := service.CreateRequisition(ctx, CreateRequisitionInput{
		DepartmentID: testDepartmentID, PositionID: testPositionID, Headcount: 2,
		TargetStartOn: "2026-12-01", SalaryMin: "20000", SalaryMax: "30000", Requirements: "五年以上后端经验",
	})
	if err != nil {
		t.Fatalf("create requisition: %v", err)
	}
	if requisition.Status != RequisitionDraft || requisition.DepartmentName != "研发部" || requisition.SalaryRange == nil {
		t.Fatalf("requisition view = %+v", requisition)
	}
	requisitionID, _ := ids.Decode(ids.Requisition, requisition.RequisitionID)
	submitted, err := service.SubmitRequisition(ctx, requisitionID)
	if err != nil {
		t.Fatalf("submit requisition: %v", err)
	}
	if submitted.Status != RequisitionOpen || submitted.OpeningID == nil {
		t.Fatalf("submitted requisition = %+v", submitted)
	}

	candidate, err := service.CreateCandidate(ctx, CreateCandidateInput{
		FullName: "张三", Phone: "13800001234", Email: "zhangsan@example.com",
		CurrentCompany: "某科技", CurrentTitle: "后端工程师", SourceCode: "referral",
	})
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	if candidate.FullName != "张三" || candidate.Phone == nil || *candidate.Phone != "13800001234" {
		t.Fatalf("candidate view = %+v", candidate)
	}
	candidateID, _ := ids.Decode(ids.Candidate, candidate.CandidateID)

	application, err := service.CreateApplication(ctx, CreateApplicationInput{CandidateID: candidateID, RequisitionID: requisitionID})
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	if application.Stage != StageApplied || application.CandidateName != "张三" {
		t.Fatalf("application view = %+v", application)
	}
	applicationID, _ := ids.Decode(ids.Application, application.ApplicationID)
	// A second active application for the same opening is rejected.
	if _, err := service.CreateApplication(ctx, CreateApplicationInput{CandidateID: candidateID, RequisitionID: requisitionID}); !apperr.Is(err, "APPLICATION_EXISTS") {
		t.Fatalf("duplicate application error = %v", err)
	}

	// Stage transitions are validated.
	if _, err := service.AdvanceApplication(ctx, applicationID, AdvanceApplicationInput{Stage: StageOffer}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("invalid transition error = %v", err)
	}
	for _, stage := range []string{StageScreening, StageInterview} {
		if _, err := service.AdvanceApplication(ctx, applicationID, AdvanceApplicationInput{Stage: stage}); err != nil {
			t.Fatalf("advance to %s: %v", stage, err)
		}
	}

	interview, err := service.ScheduleInterview(ctx, applicationID, ScheduleInterviewInput{
		Round: 1, Type: "technical",
		StartAt: "2026-12-03T09:00:00+08:00", EndAt: "2026-12-03T10:00:00+08:00",
	})
	if err != nil {
		t.Fatalf("schedule interview: %v", err)
	}
	interviewID, _ := ids.Decode(ids.Interview, interview.InterviewID)
	feedback, err := service.SubmitInterviewFeedback(ctx, interviewID, SubmitFeedbackInput{
		Recommendation: "hire", Feedback: "基础扎实，沟通顺畅", Evidence: "现场代码题完成度高",
	})
	if err != nil {
		t.Fatalf("submit feedback: %v", err)
	}
	if feedback.Status != InterviewCompleted || len(feedback.Feedback) != 1 || feedback.Feedback[0].Feedback == "" {
		t.Fatalf("interview view = %+v", feedback)
	}
	interviews, err := service.ListInterviews(ctx, applicationID)
	if err != nil || len(interviews) != 1 {
		t.Fatalf("list interviews = %+v, %v", interviews, err)
	}

	if _, err := service.AdvanceApplication(ctx, applicationID, AdvanceApplicationInput{Stage: StageOffer}); err != nil {
		t.Fatalf("advance to offer: %v", err)
	}
	offer, err := service.CreateOffer(ctx, applicationID, CreateOfferInput{Compensation: "25000", Currency: "CNY", ExpiresAt: "2026-12-31"})
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if offer.Status != OfferDraft {
		t.Fatalf("offer view = %+v", offer)
	}
	offerID, _ := ids.Decode(ids.Offer, offer.OfferID)
	issued, err := service.IssueOffer(ctx, offerID)
	if err != nil || issued.Status != OfferIssued {
		t.Fatalf("issue offer = %+v, %v", issued, err)
	}
	accepted, err := service.RespondOffer(ctx, offerID, RespondOfferInput{Accepted: true})
	if err != nil || accepted.Status != OfferAccepted {
		t.Fatalf("respond offer = %+v, %v", accepted, err)
	}
	finalApplication, err := service.GetApplication(ctx, applicationID)
	if err != nil || finalApplication.Stage != StageHired || finalApplication.Status != ApplicationHired {
		t.Fatalf("application after accept = %+v, %v", finalApplication, err)
	}
	// Accepting the offer creates the onboarding case and records conversion.
	candidateAfter, profileAfter, lookupErr := service.store.CandidateByID(ctx, testTenantID, candidateID)
	if lookupErr != nil {
		t.Fatalf("candidate after hire: %v", lookupErr)
	}
	if candidateAfter.Status != CandidateHired || candidateAfter.ConvertedEmployeeID == nil {
		t.Fatalf("candidate conversion = %+v", candidateAfter)
	}
	_ = profileAfter

	// A closed application cannot move again.
	if _, err := service.AdvanceApplication(ctx, applicationID, AdvanceApplicationInput{Stage: StageRejected}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("advance after hire error = %v", err)
	}
}

func TestRecruitmentValidation(t *testing.T) {
	service, ctx := newTestService(t)
	if _, err := service.CreateCandidate(ctx, CreateCandidateInput{FullName: "无联系方式"}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("missing contact error = %v", err)
	}
	if _, err := service.CreateRequisition(ctx, CreateRequisitionInput{DepartmentID: testDepartmentID, Headcount: 500}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("headcount error = %v", err)
	}
	// Applying to a draft requisition fails closed.
	requisition, err := service.CreateRequisition(ctx, CreateRequisitionInput{DepartmentID: testDepartmentID})
	if err != nil {
		t.Fatalf("create requisition: %v", err)
	}
	candidate, err := service.CreateCandidate(ctx, CreateCandidateInput{FullName: "李四", Email: "lisi@example.com"})
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	requisitionID, _ := ids.Decode(ids.Requisition, requisition.RequisitionID)
	candidateID, _ := ids.Decode(ids.Candidate, candidate.CandidateID)
	if _, err := service.CreateApplication(ctx, CreateApplicationInput{CandidateID: candidateID, RequisitionID: requisitionID}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("draft application error = %v", err)
	}
}

func TestCreateRequisitionReplaysSameIdempotencyKey(t *testing.T) {
	service, ctx := newTestService(t)
	input := CreateRequisitionInput{
		DepartmentID:   testDepartmentID,
		Headcount:      2,
		TargetStartOn:  "2026-12-01",
		IdempotencyKey: "requisition-idem-1",
	}
	first, err := service.CreateRequisition(ctx, input)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	second, err := service.CreateRequisition(ctx, input)
	if err != nil {
		t.Fatalf("replay create: %v", err)
	}
	if first.RequisitionID != second.RequisitionID {
		t.Fatalf("idempotent replay returned a new requisition: %s vs %s", first.RequisitionID, second.RequisitionID)
	}
	// A different body with the same key must be rejected as key reuse.
	changed := input
	changed.Headcount = 5
	if _, err := service.CreateRequisition(ctx, changed); !apperr.Is(err, "IDEMPOTENCY_KEY_REUSED") {
		t.Fatalf("changed body error = %v", err)
	}
}
