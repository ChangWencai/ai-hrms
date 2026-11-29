package recruitment

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/workflow"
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

type stubHire struct {
	calls     int
	fail      bool
	lastInput employee.HireOnboardingInput
	created   map[string]employee.HireOnboardingResult
}

func (s *stubHire) CreateOnboardingFromHire(context.Context, employee.HireOnboardingInput) (employee.HireOnboardingResult, error) {
	return employee.HireOnboardingResult{}, errors.New("offer must not provision via the HTTP request")
}

func (s *stubHire) ProvisionOnboardingFromHire(_ context.Context, tenantID, membershipID uint64, input employee.HireOnboardingInput) (employee.HireOnboardingResult, error) {
	s.calls++
	if tenantID != testTenantID || membershipID != testMembershipID || input.SourceRef == "" {
		return employee.HireOnboardingResult{}, errors.New("missing trusted hire references")
	}
	if s.fail {
		return employee.HireOnboardingResult{}, errors.New("employee temporarily unavailable")
	}
	s.lastInput = input
	if s.created == nil {
		s.created = make(map[string]employee.HireOnboardingResult)
	}
	result, ok := s.created[input.SourceRef]
	if !ok {
		result = employee.HireOnboardingResult{CaseID: "ob_test", EmployeeID: 9001, EmploymentID: 9002}
		s.created[input.SourceRef] = result
	}
	return result, nil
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
	models = append(models, outbox.Models()...)
	models = append(models, inbox.Models()...)
	models = append(models, workflow.Models()...)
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
	approveTestOffer(t, ctx, service, offerID)
	issued, err := service.IssueOffer(ctx, offerID)
	if err != nil || issued.Status != OfferIssued {
		t.Fatalf("issue offer = %+v, %v", issued, err)
	}
	db := service.store.DB()
	if err := db.Exec(`CREATE TRIGGER reject_offer_event BEFORE INSERT ON outbox_events
		BEGIN SELECT RAISE(ABORT, 'outbox unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := service.RespondOffer(ctx, offerID, RespondOfferInput{Accepted: true}); err == nil {
		t.Fatal("acceptance with failed outbox did not roll back")
	}
	notAccepted, err := service.store.OfferByID(ctx, testTenantID, offerID)
	if err != nil || notAccepted.Status != OfferIssued || notAccepted.RespondedAt != nil {
		t.Fatalf("offer after failed commit = %+v, error = %v", notAccepted, err)
	}
	notHired, err := service.store.ApplicationByID(ctx, testTenantID, applicationID)
	if err != nil || notHired.Status != ApplicationActive || notHired.StageCode != StageOffer {
		t.Fatalf("application after failed commit = %+v, error = %v", notHired, err)
	}
	if err := db.Exec("DROP TRIGGER reject_offer_event").Error; err != nil {
		t.Fatal(err)
	}
	accepted, err := service.RespondOffer(ctx, offerID, RespondOfferInput{Accepted: true})
	if err != nil || accepted.Status != OfferAccepted {
		t.Fatalf("respond offer = %+v, %v", accepted, err)
	}
	finalApplication, err := service.GetApplication(ctx, applicationID)
	if err != nil || finalApplication.Stage != StageHired || finalApplication.Status != ApplicationHired {
		t.Fatalf("application after accept = %+v, %v", finalApplication, err)
	}
	if _, err := service.RespondOffer(ctx, offerID, RespondOfferInput{Accepted: true}); err != nil {
		t.Fatalf("repeating acceptance returned an error: %v", err)
	}
	if _, err := service.RespondOffer(ctx, offerID, RespondOfferInput{}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("conflicting repeat = %v", err)
	}
	assertOfferOnboardingDelivery(t, service, offer.OfferID, candidateID)

	// A closed application cannot move again.
	if _, err := service.AdvanceApplication(ctx, applicationID, AdvanceApplicationInput{Stage: StageRejected}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("advance after hire error = %v", err)
	}
}

func assertOfferOnboardingDelivery(t *testing.T, service *Service, offerRef string, candidateID uint64) {
	t.Helper()
	ctx := context.Background() // Broker delivery carries no authenticated actor.
	db := service.store.DB()
	hire := service.hire.(*stubHire)
	if hire.calls != 0 {
		t.Fatal("acceptance provisioned onboarding inline")
	}
	var events []outbox.Event
	if err := db.Where("tenant_id = ? AND event_type = ?", testTenantID, EventOfferAccepted).Find(&events).Error; err != nil || len(events) != 1 || events[0].EventType != EventOfferAccepted {
		t.Fatalf("offer events = %+v, error = %v", events, err)
	}
	var payload map[string]string
	if err := json.Unmarshal(events[0].PayloadJSON, &payload); err != nil || len(payload) != 2 ||
		payload["offerId"] != offerRef || payload["recordedByMembershipId"] != ids.Encode(ids.Membership, testMembershipID) {
		t.Fatalf("acceptance payload = %+v, error = %v", payload, err)
	}
	boxes, err := inbox.NewStore(db, service.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	broker := messaging.NewMemoryBroker()
	if err := service.SubscribeOfferEvents(ctx, broker, boxes); err != nil {
		t.Fatal(err)
	}
	relay, err := outbox.NewRelay(db, broker, nil)
	if err != nil {
		t.Fatal(err)
	}
	hire.fail = true
	if _, err := relay.RunOnce(ctx); err != nil || hire.calls != 1 {
		t.Fatalf("temporary employee failure: hire calls = %d, error = %v", hire.calls, err)
	}
	var event outbox.Event
	if err := db.Where("tenant_id = ? AND id = ?", testTenantID, events[0].ID).First(&event).Error; err != nil || event.PublishedAt != nil {
		t.Fatalf("failed acceptance was marked published: %+v, error = %v", event, err)
	}
	hire.fail = false
	if err := db.Exec(`CREATE TRIGGER reject_completion BEFORE UPDATE OF status ON event_inbox
		BEGIN SELECT RAISE(ABORT, 'inbox completion unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if count, err := relay.RunOnce(ctx); err != nil || count != 0 || len(hire.created) != 1 {
		t.Fatalf("employee committed; inbox failed: published = %d, drafts = %d, error = %v", count, len(hire.created), err)
	}
	candidate, _, err := service.store.CandidateByID(ctx, testTenantID, candidateID)
	if err != nil || candidate.ConvertedEmployeeID != nil || candidate.ConvertedEmploymentID != nil {
		t.Fatalf("candidate link did not roll back: %+v, error = %v", candidate, err)
	}
	if err := db.Exec("DROP TRIGGER reject_completion").Error; err != nil {
		t.Fatal(err)
	}
	if count, err := relay.RunOnce(ctx); err != nil || count != 1 || hire.calls != 3 || len(hire.created) != 1 {
		t.Fatalf("retry: published = %d, hire calls = %d, drafts = %d, error = %v", count, hire.calls, len(hire.created), err)
	}
	candidate, _, err = service.store.CandidateByID(ctx, testTenantID, candidateID)
	if err != nil || candidate.Status != CandidateHired || candidate.ConvertedEmployeeID == nil || *candidate.ConvertedEmployeeID != 9001 ||
		candidate.ConvertedEmploymentID == nil || *candidate.ConvertedEmploymentID != 9002 || hire.lastInput.SourceRef != ids.Encode(ids.Candidate, candidateID) {
		t.Fatalf("candidate conversion = %+v, error = %v", candidate, err)
	}
	if err := broker.Publish(ctx, messaging.Envelope{
		TenantID: testTenantID, EventID: events[0].EventID, Type: EventOfferAccepted, EventVersion: 1,
		Source: messaging.SourceForType(EventOfferAccepted), Time: events[0].OccurredAt,
		AggregateVersion: 1, Data: events[0].PayloadJSON,
	}); err != nil || hire.calls != 3 {
		t.Fatalf("redelivery after success: hire calls = %d, error = %v", hire.calls, err)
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
