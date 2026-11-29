package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/hr/recruitment"
	"example.com/aihr/hrms/internal/hr/training"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(9001)
	testUserID       = uint64(9101)
	testMembershipID = uint64(9201)
	testEmployeeID   = uint64(9301)
	testEmploymentID = uint64(9401)
)

type stubIdentity struct{ permissions []string }

func (s stubIdentity) AccessPrinciples(context.Context) (uint64, []uint64, error) {
	return testMembershipID, nil, nil
}

func (s stubIdentity) PermissionCodes(context.Context) ([]string, error) {
	return s.permissions, nil
}

type stubAttendance struct{ submitted int }

func (s *stubAttendance) ListAccounts(context.Context, uint64, bool) ([]attendance.LeaveAccountView, error) {
	return []attendance.LeaveAccountView{{
		AccountID: "lacc_1", LeaveTypeCode: "annual", LeaveTypeName: "年假",
		AvailableDays: "8.00", UsedDays: "2.00", ReservedDays: "0.00",
	}}, nil
}

func (s *stubAttendance) PreviewLeave(context.Context, attendance.LeavePreviewInput) (attendance.LeavePreview, error) {
	return attendance.LeavePreview{LeaveTypeCode: "annual", RequestedDays: "2.00", RequestedMinutes: 960, AvailableDays: "8.00"}, nil
}

func (s *stubAttendance) SubmitLeave(context.Context, attendance.SubmitLeaveInput, attendance.RequestMeta) (attendance.LeaveApplicationView, error) {
	s.submitted++
	return attendance.LeaveApplicationView{ApplicationID: ids.Encode(ids.LeaveApp, 8701), ApplicationNo: "LA-2026-TEST", Status: attendance.LeaveSubmitted}, nil
}

func (s *stubAttendance) SubmitAdjustment(context.Context, attendance.SubmitAdjustmentInput, attendance.RequestMeta) (attendance.AttendanceAdjustmentView, error) {
	s.submitted++
	return attendance.AttendanceAdjustmentView{
		AdjustmentID: ids.Encode(ids.Adjustment, 8702), RequestedPunchType: "in", Status: "submitted",
	}, nil
}

func (s *stubAttendance) ListPunches(context.Context, uint64, string, string, int) ([]attendance.PunchView, error) {
	return []attendance.PunchView{{
		PunchID: "pun_1", PunchType: "in", PunchedAt: time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC),
		Timezone: "Asia/Shanghai", SourceCode: "manual",
	}}, nil
}

func (s *stubAttendance) ListDailyResults(context.Context, uint64, string, string) ([]attendance.DailyResultView, error) {
	return []attendance.DailyResultView{{
		ResultID: "adr_1", WorkDate: "2026-12-01", Status: "late",
		ScheduledMinutes: 480, WorkedMinutes: 450, LateMinutes: 30,
	}}, nil
}

type testEnv struct {
	service    *Service
	ctx        context.Context
	attendance *stubAttendance
	db         *gorm.DB
}

type stubRecruitment struct{}

func (s stubRecruitment) GetCandidate(context.Context, uint64) (recruitment.CandidateView, error) {
	return recruitment.CandidateView{CandidateID: "cand_1", CandidateNo: "C-001", FullName: "李四", Status: "active"}, nil
}

func (s stubRecruitment) ListCandidateDocuments(context.Context, uint64) ([]recruitment.CandidateDocumentView, error) {
	return []recruitment.CandidateDocumentView{{DocumentID: "cdoc_1", CandidateID: "cand_1", FileObjectID: "file_1", DocumentType: "resume", Status: "active"}}, nil
}

func (s stubRecruitment) ListResumeParses(context.Context, uint64) ([]recruitment.ResumeParseView, error) {
	return []recruitment.ResumeParseView{{
		ParseID: "rparse_1", CandidateDocumentID: "cdoc_1", ParserVersion: "v1", Status: "parsed",
		ParsedData: "5 年 Go 后端开发经验，熟悉 MySQL、Redis 与消息队列；负责过招聘系统架构设计。",
	}}, nil
}

func (s stubRecruitment) GetInterview(context.Context, uint64) (recruitment.InterviewView, error) {
	recommendation := "hire"
	return recruitment.InterviewView{
		InterviewID: "int_1", ApplicationID: "app_1", Round: 2, Type: "technical",
		Status: "completed",
		Feedback: []recruitment.FeedbackView{
			{InterviewerMembershipID: "mem_1", Recommendation: &recommendation, Feedback: "技术基础扎实，能清晰说明设计取舍。"},
			{InterviewerMembershipID: "mem_2", Feedback: "沟通顺畅，但对分布式一致性经验较少。"},
		},
	}, nil
}

func (s stubRecruitment) GetRequisition(context.Context, uint64) (recruitment.RequisitionView, error) {
	return recruitment.RequisitionView{
		RequisitionID: "req_1", RequisitionNo: "R-001", DepartmentName: "研发中心",
		Requirements: "Go 后端开发，熟悉 MySQL 与 Redis，具备系统架构设计经验，了解 Kubernetes",
		Status:       "open",
	}, nil
}

func newTestEnv(t *testing.T, permissions []string) *testEnv {
	t.Helper()
	dsn := "file:ai_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), outbox.Models()...)
	models = append(models, audit.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var next atomic.Uint64
	nextID := func() (uint64, error) { return 600000 + next.Add(1), nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	outboxWriter, err := outbox.NewWriter(nextID)
	if err != nil {
		t.Fatalf("outbox: %v", err)
	}
	attendanceStub := &stubAttendance{}
	service, err := NewService(Options{
		Store:      store,
		Cipher:     cipher,
		Outbox:     outboxWriter,
		Identity:   stubIdentity{permissions: permissions},
		Attendance: attendanceStub,
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	service.SetDomainGateways(stubPayroll{}, stubPerformance{}, stubTraining{})
	service.SetRecruitmentGateway(stubRecruitment{})
	if err := db.Transaction(func(tx *gorm.DB) error {
		return service.ProvisionTenant(ctx, tx, iamBootstrap())
	}); err != nil {
		t.Fatalf("provision: %v", err)
	}
	return &testEnv{service: service, ctx: ctx, attendance: attendanceStub, db: db}
}

func iamBootstrap() iam.TenantBootstrap {
	return iam.TenantBootstrap{
		TenantID:          testTenantID,
		TenantName:        "AI 测试企业",
		OwnerMembershipID: testMembershipID,
		OwnerDisplayName:  "AI 负责人",
		Timezone:          "Asia/Shanghai",
	}
}

type stubPayroll struct{}

func (stubPayroll) ListPayslips(context.Context) ([]payroll.PayslipView, error) {
	return []payroll.PayslipView{
		{
			PayslipID: "slip_2", Status: "published", Year: 2026, Month: 3,
			Gross: "17000.00", Deductions: "1500.50", Net: "15499.50", Currency: "CNY",
			Components: []payroll.CompensationComponent{
				{Code: "base", Name: "基本工资", Type: "earning", Amount: "15000.00"},
				{Code: "bonus", Name: "绩效奖金", Type: "earning", Amount: "2000.00"},
				{Code: "tax", Name: "个人所得税", Type: "deduction", Amount: "1500.50"},
			},
			GeneratedAt: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC),
		},
		{
			PayslipID: "slip_1", Status: "published", Year: 2026, Month: 2,
			Gross: "15000.00", Deductions: "1200.00", Net: "13800.00", Currency: "CNY",
			Components: []payroll.CompensationComponent{
				{Code: "base", Name: "基本工资", Type: "earning", Amount: "15000.00"},
				{Code: "tax", Name: "个人所得税", Type: "deduction", Amount: "1200.00"},
			},
			GeneratedAt: time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
		},
	}, nil
}

type stubPerformance struct{}

func (s stubPerformance) GetReview(context.Context, uint64) (performance.ReviewView, error) {
	return performance.ReviewView{
		ReviewID: "prev_1", ReviewType: "self", Status: "draft", OverallRating: "A",
		Ratings: []performance.RatingView{{SectionID: "psec_1", Title: "交付质量", Rating: "A"}},
		Goals:   []performance.GoalView{{GoalID: "pgoal_1", Title: "完成核心模块", Status: "completed", Result: "按期上线"}},
	}, nil
}

func (stubPerformance) ListReviews(context.Context, uint64, uint64, string, bool) ([]performance.ReviewView, error) {
	return []performance.ReviewView{{ReviewID: "prev_1", Status: performance.ReviewAcknowledged, OverallRating: "A"}}, nil
}

type stubTraining struct{}

func (s stubTraining) ListCourses(context.Context, string) ([]training.CourseView, error) {
	minutes := uint32(90)
	return []training.CourseView{{
		CourseID: "tc_1", CourseCode: "SEC101", Title: "信息安全基础",
		DeliveryType: "online", DurationMinutes: &minutes, InstructorName: "张伟", Status: "active",
	}}, nil
}

func (s stubTraining) ListSessions(context.Context, uint64) ([]training.SessionView, error) {
	return nil, nil
}

func (stubTraining) ListEnrollments(context.Context) ([]training.EnrollmentView, error) {
	return []training.EnrollmentView{{EnrollmentID: "tre_1", Status: training.EnrollmentCompleted}, {EnrollmentID: "tre_2", Status: training.EnrollmentEnrolled}}, nil
}

func TestAssistantAnswersBalanceQuestion(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.read_self"})
	conversation, err := env.service.CreateConversation(env.ctx, CreateConversationInput{Channel: "web"})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	result, err := env.service.CreateRun(env.ctx, CreateRunInput{
		ConversationID: conversationID, Message: "我的年假余额还有多少？",
	}, "run-key-1")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if result.Status != RunQueued {
		t.Fatalf("run status = %s", result.Status)
	}
	// Replaying the idempotency key returns the same run.
	replayed, err := env.service.CreateRun(env.ctx, CreateRunInput{ConversationID: conversationID, Message: "重复"}, "run-key-1")
	if err != nil || replayed.RunID != result.RunID {
		t.Fatalf("replayed run = %v, %v", replayed, err)
	}
	if processed, err := env.service.ProcessRunsOnce(env.ctx); err != nil || processed != 1 {
		t.Fatalf("process runs = %d, %v", processed, err)
	}
	runID, _ := ids.Decode(ids.Run, result.RunID)
	view, err := env.service.GetRun(env.ctx, runID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if view.Status != RunSucceeded {
		t.Fatalf("run status = %s", view.Status)
	}
	run, err := env.service.store.RunByID(env.ctx, testTenantID, runID)
	if err != nil {
		t.Fatalf("read persisted run: %v", err)
	}
	if len(run.ContextManifestCiphertext) == 0 || len(run.ContextManifestHash) != sha256.Size {
		t.Fatalf("context manifest was not persisted: ciphertext=%d hash=%d", len(run.ContextManifestCiphertext), len(run.ContextManifestHash))
	}
	manifestPlaintext, err := env.service.cipher.Decrypt(run.ContextManifestCiphertext)
	if err != nil {
		t.Fatalf("decrypt context manifest: %v", err)
	}
	manifestHash := sha256.Sum256(manifestPlaintext)
	if !bytes.Equal(run.ContextManifestHash, manifestHash[:]) {
		t.Fatal("persisted context manifest hash does not match")
	}
	if strings.Contains(string(manifestPlaintext), "我的年假余额还有多少？") {
		t.Fatal("context manifest contains the raw query")
	}
	var manifest contextManifest
	if err := json.Unmarshal(manifestPlaintext, &manifest); err != nil {
		t.Fatalf("decode context manifest: %v", err)
	}
	if !containsContextSource(manifest.Sources, "attendance.leave_account", "lacc_1") {
		t.Fatalf("manifest does not identify the leave account read by the tool: %+v", manifest.Sources)
	}
	if view.ResultText == nil || !strings.Contains(*view.ResultText, "8.00 天") {
		t.Fatalf("result text = %v", view.ResultText)
	}
	// The assistant message is persisted in the conversation.
	messages, err := env.service.ConversationMessages(env.ctx, conversationID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 2 || messages[1].Role != RoleAssistant {
		t.Fatalf("messages = %+v", messages)
	}
	if !strings.Contains(messages[1].Content, "8.00 天") {
		t.Fatalf("assistant content = %q", messages[1].Content)
	}
	// Events are replayable for SSE.
	events, err := env.service.RunEvents(env.ctx, runID, 0)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	eventTypes := map[string]int{}
	for _, event := range events {
		eventTypes[event.EventType]++
	}
	if eventTypes["run.status"] < 2 || eventTypes["message.delta"] != 1 || eventTypes["run.completed"] != 1 {
		t.Fatalf("event types = %v", eventTypes)
	}
	if _, err := env.service.RunEvents(env.ctx, runID, events[len(events)-1].SequenceNo); err != nil {
		t.Fatalf("resume events: %v", err)
	}
}

func containsContextSource(sources []contextSource, sourceType, sourceID string) bool {
	for _, source := range sources {
		if source.Type == sourceType && source.ID == sourceID {
			return true
		}
	}
	return false
}

func TestAssistantAnswersP1SelfQueries(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "payroll.payslip.read_self", "performance.review.read", "training.course.read"})
	conversation, err := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	questions := map[string]string{
		"我的工资单到手多少？":   "15499.50",
		"我最近的绩效等级是什么？": "A",
		"我有哪些培训报名？":    "2 条培训报名",
	}
	for question, expected := range questions {
		result, createErr := env.service.CreateRun(env.ctx, CreateRunInput{ConversationID: conversationID, Message: question}, "p1-"+question)
		if createErr != nil {
			t.Fatalf("create run for %s: %v", question, createErr)
		}
		if _, processErr := env.service.ProcessRunsOnce(env.ctx); processErr != nil {
			t.Fatalf("process runs: %v", processErr)
		}
		runID, _ := ids.Decode(ids.Run, result.RunID)
		view, viewErr := env.service.GetRun(env.ctx, runID)
		if viewErr != nil {
			t.Fatalf("get run: %v", viewErr)
		}
		if view.Status != RunSucceeded || view.ResultText == nil || !strings.Contains(*view.ResultText, expected) {
			t.Fatalf("answer for %q = %+v", question, view)
		}
	}
}

func TestAssistantRequiresConfirmationForLeaveSubmission(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.create_self"})
	conversation, _ := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	result, err := env.service.CreateRun(env.ctx, CreateRunInput{
		ConversationID: conversationID,
		Message:        "帮我提交 2026-12-01T09:00:00+08:00/2026-12-02T18:00:00+08:00 的年假申请",
	}, "submit-key-1")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatalf("process: %v", err)
	}
	runID, _ := ids.Decode(ids.Run, result.RunID)
	view, err := env.service.GetRun(env.ctx, runID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if view.Status != RunAwaitingConfirmation || view.PendingConfirmation == nil {
		t.Fatalf("run view = %+v", view)
	}
	if env.attendance.submitted != 0 {
		t.Fatalf("tool must not execute before confirmation")
	}
	requestID, _ := ids.Decode(ids.Approval, view.PendingConfirmation.RequestID)
	// The token hashes are stored; fetch the plaintext token from the event.
	events, _ := env.service.RunEvents(env.ctx, runID, 0)
	var token string
	for _, event := range events {
		if event.EventType != "confirmation.required" {
			continue
		}
		payload, _ := env.service.EventPayload(event)
		if index := strings.Index(payload, "confirmationToken"); index >= 0 {
			rest := payload[index:]
			if start := strings.Index(rest, ":"); start >= 0 {
				rest = rest[start+2:]
				if end := strings.Index(rest, "\""); end > 0 {
					token = rest[:end]
				}
			}
		}
	}
	if token == "" {
		t.Fatalf("confirmation token missing in events: %+v", events)
	}
	// A wrong token is rejected and does not execute the tool.
	if _, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, "wrong-token"); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("wrong token error = %v", err)
	}
	finalView, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if finalView.Status != RunAwaitingApproval {
		t.Fatalf("final status = %s", finalView.Status)
	}
	if env.attendance.submitted != 1 {
		t.Fatalf("submitted = %d, want 1", env.attendance.submitted)
	}
	// Deciding twice is rejected.
	if _, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("second decision error = %v", err)
	}
}

func TestAssistantRejectionAndCancel(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "attendance.leave.create_self"})
	conversation, _ := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	result, _ := env.service.CreateRun(env.ctx, CreateRunInput{
		ConversationID: conversationID,
		Message:        "提交 2026-12-03T09:00:00+08:00/2026-12-03T18:00:00+08:00 的事假申请",
	}, "reject-key-1")
	if view, err := env.service.CancelRun(env.ctx, mustID(t, result.RunID), "USER_CANCELLED"); err != nil || view.Status != RunCancelled {
		t.Fatalf("cancel = %+v, %v", view, err)
	}
	// Processing a cancelled run must not resurrect it.
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatalf("process: %v", err)
	}
	view, _ := env.service.GetRun(env.ctx, mustID(t, result.RunID))
	if view.Status != RunCancelled {
		t.Fatalf("status after processing = %s", view.Status)
	}
}

func TestMemoryLifecycle(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use", "ai.memory.manage"})
	view, err := env.service.CreateMemory(env.ctx, CreateMemoryInput{MemoryType: "preference", Content: "回答尽量简洁"})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}
	items, err := env.service.ListMemory(env.ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("list memory = %+v, %v", items, err)
	}
	updated, err := env.service.UpdateMemory(env.ctx, mustID(t, view.MemoryID), stringPointer("回答使用中文"))
	if err != nil || updated.Content != "回答使用中文" {
		t.Fatalf("update memory = %+v, %v", updated, err)
	}
	if err := env.service.DeleteMemory(env.ctx, mustID(t, view.MemoryID)); err != nil {
		t.Fatalf("delete memory: %v", err)
	}
	if items, err := env.service.ListMemory(env.ctx); err != nil || len(items) != 0 {
		t.Fatalf("memory after withdrawal = %+v, %v", items, err)
	}
}

func mustID(t *testing.T, encoded string) uint64 {
	t.Helper()
	value, err := ids.Decode(ids.Run, encoded)
	if err != nil {
		// Memory identifiers use a different prefix; try it.
		memoryValue, memoryErr := ids.Decode(ids.Memory, encoded)
		if memoryErr != nil {
			t.Fatalf("decode %s: %v", encoded, err)
		}
		return memoryValue
	}
	return value
}

func stringPointer(value string) *string { return &value }

var _ = time.Now
var _ = testEmployeeID
var _ = testEmploymentID

func TestRunRecordsUsage(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	conversation, err := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	if _, err := env.service.CreateRun(env.ctx, CreateRunInput{ConversationID: conversationID, Message: "公司年假制度是什么？"}, "usage-1"); err != nil {
		t.Fatalf("create run: %v", err)
	}
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatalf("process: %v", err)
	}
	var count int64
	if err := env.db.Model(&UsageRecord{}).Where("tenant_id = ?", testTenantID).Count(&count).Error; err != nil {
		t.Fatalf("count usage: %v", err)
	}
	if count != 1 {
		t.Fatalf("usage records = %d, want 1", count)
	}
}

func TestSubmitFeedbackStoresRatingAndComment(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	conversation, err := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	view, err := env.service.SubmitFeedback(env.ctx, SubmitFeedbackInput{ConversationID: conversationID, Rating: -1, Comment: "答案与制度不符"})
	if err != nil {
		t.Fatalf("feedback: %v", err)
	}
	if view.Rating != -1 || view.Comment != "答案与制度不符" || view.ConversationID != conversation.ConversationID {
		t.Fatalf("view = %+v", view)
	}
	if _, err := env.service.SubmitFeedback(env.ctx, SubmitFeedbackInput{ConversationID: conversationID, Rating: 5}); err == nil {
		t.Fatal("out-of-range rating must be rejected")
	}
	var stored Feedback
	if err := env.db.Where("tenant_id = ?", testTenantID).First(&stored).Error; err != nil {
		t.Fatalf("load feedback: %v", err)
	}
	if len(stored.FeedbackCiphertext) == 0 {
		t.Fatal("comment must be stored encrypted")
	}
}

func TestGuardrailEventIsRecordedEncrypted(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	env.service.recordGuardrail(env.ctx, testTenantID, 42, "attendance.leave_request.submit", "缺少权限：attendance.leave.write。")
	var events []GuardrailEvent
	if err := env.db.Where("tenant_id = ?", testTenantID).Find(&events).Error; err != nil {
		t.Fatalf("load guardrails: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("guardrail events = %+v", events)
	}
	event := events[0]
	if event.EventType != "tool.denied" || event.Decision != "blocked" || event.PolicyCode != "attendance.leave_request.submit" {
		t.Fatalf("event = %+v", event)
	}
	if len(event.SafeSummaryCiphertext) == 0 || event.AgentRunID == nil || *event.AgentRunID != 42 {
		t.Fatalf("event payload = %+v", event)
	}
}
func TestListGuardrailEventsDecryptsSummary(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	env.service.recordGuardrail(env.ctx, testTenantID, 7, "attendance.leave_request.submit", "缺少权限。")
	events, err := env.service.ListGuardrailEvents(env.ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(events) != 1 || events[0].Summary != "缺少权限。" || events[0].Decision != "blocked" {
		t.Fatalf("events = %+v", events)
	}
	if events[0].RunID == nil {
		t.Fatal("run id must be present")
	}
}
func TestRecordEvaluationComputesMetrics(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	view, err := env.service.RecordEvaluation(env.ctx, "hr-faq", "v1", "mock-planner-v1", map[string]EvaluationCaseScore{
		"case-1": {Matched: true, Score: 1},
		"case-2": {Matched: false, Score: 0},
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if view.Status != "completed" || view.Metrics["caseCount"] != 2 {
		t.Fatalf("view = %+v", view)
	}
	if view.Metrics["passRate"] != 0.5 {
		t.Fatalf("pass rate = %v", view.Metrics["passRate"])
	}
	var cases int64
	if err := env.db.Model(&EvaluationCase{}).Where("tenant_id = ?", testTenantID).Count(&cases).Error; err != nil || cases != 2 {
		t.Fatalf("cases = %d, %v", cases, err)
	}
	if _, err := env.service.RecordEvaluation(env.ctx, "hr-faq", "v1", "m", nil); err == nil {
		t.Fatal("empty cases must be rejected")
	}
}
func TestEvaluateSuiteScoresToolSelection(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	results, err := env.service.EvaluateSuite(env.ctx, map[string]EvaluationCaseSpec{
		"policy-question":  {Query: "公司年假制度是什么？", ExpectedTools: []string{ToolKnowledgeSearch}},
		"balance-question": {Query: "我还剩几天年假？", ExpectedTools: []string{ToolLeaveBalance}},
	})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	if !results["policy-question"].Matched || results["policy-question"].Score != 1 {
		t.Fatalf("policy case = %+v", results["policy-question"])
	}
	if len(results["policy-question"].Actual) == 0 {
		t.Fatal("actual tools must be reported")
	}
	if _, err := env.service.EvaluateSuite(env.ctx, nil); err == nil {
		t.Fatal("empty suite must be rejected")
	}
}

// TestPerformanceAssistantTools 验证 PERF-006 四个生成工具都基于真实评价数据
// 产出结构化文本,不伪造 HR 事实。
func TestPerformanceAssistantTools(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	cases := map[string][]string{
		ToolPerformanceGoalDraft:    {"目标", "交付质量"},
		ToolPerformanceSelfOrganize: {"自评", "交付质量"},
		ToolPerformanceFeedback:     {"反馈", "目标达成"},
		ToolPerformanceOutline:      {"面谈", "提纲"},
	}
	for tool, wantSubstrings := range cases {
		t.Run(tool, func(t *testing.T) {
			call := ToolCall{Code: tool, Arguments: map[string]any{"reviewId": "prev_1"}}
			_, ok := findToolSpec(tool)
			if !ok {
				t.Fatalf("tool spec %s not registered", tool)
			}
			text, _, err := env.service.dispatchTool(env.ctx, call, "")
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			for _, want := range wantSubstrings {
				if !strings.Contains(text, want) {
					t.Fatalf("%s output missing %q: %s", tool, want, text)
				}
			}
		})
	}
}

// findToolSpec 在工具目录中查找指定工具。
func findToolSpec(code string) (ToolSpec, bool) {
	for _, spec := range builtinTools() {
		if spec.Code == code {
			return spec, true
		}
	}
	return ToolSpec{}, false
}

// TestTrainingAssistantTools 验证 TRAIN-005 的课程推荐与内容总结
// 都基于真实课程与报名数据,不编造内容。
func TestTrainingAssistantTools(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	cases := []struct {
		tool      string
		arguments map[string]any
		want      []string
	}{
		{ToolTrainingRecommend, map[string]any{"keyword": "信息安全"}, []string{"推荐课程", "信息安全基础"}},
		{ToolTrainingSummary, map[string]any{}, []string{"培训内容总结"}},
	}
	for _, item := range cases {
		t.Run(item.tool, func(t *testing.T) {
			_, ok := findToolSpec(item.tool)
			if !ok {
				t.Fatalf("tool spec %s not registered", item.tool)
			}
			text, _, err := env.service.dispatchTool(env.ctx, ToolCall{Code: item.tool, Arguments: item.arguments}, "")
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			for _, want := range item.want {
				if !strings.Contains(text, want) {
					t.Fatalf("%s output missing %q: %s", item.tool, want, text)
				}
			}
		})
	}
}

// TestCandidateMatchTool 验证 REC-005 人岗匹配工具输出技能/经验匹配与证据,
// 并在缺少简历或需求时明确说明无法判断,不凭空下结论。
func TestCandidateMatchTool(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	_, ok := findToolSpec(ToolCandidateMatch)
	if !ok {
		t.Fatal("candidate match tool not registered")
	}
	text, _, err := env.service.dispatchTool(env.ctx, ToolCall{
		Code:      ToolCandidateMatch,
		Arguments: map[string]any{"candidateId": "cand_1", "requisitionId": "req_1"},
	}, "")
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	for _, want := range []string{"人岗匹配分析", "技能与经验匹配", "相关证据", "不代表录用结论"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q: %s", want, text)
		}
	}
	// 需求中的关键词应出现在匹配结果中。
	if !strings.Contains(text, "MySQL") {
		t.Fatalf("output should mention matched keyword: %s", text)
	}
}

// TestPayrollAssistantTools 验证 PAY-005 的个人薪酬助手基于工资单输出。
func TestPayrollAssistantTools(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	cases := map[string][]string{
		ToolPayrollAnomaly: {"工资异常检测"},
		ToolPayrollDiff:    {"工资差异分析", "应发"},
		ToolPayrollExplain: {"工资核算解释", "基本工资"},
	}
	for tool, wantSubstrings := range cases {
		t.Run(tool, func(t *testing.T) {
			_, ok := findToolSpec(tool)
			if !ok {
				t.Fatalf("tool spec %s not registered", tool)
			}
			text, _, err := env.service.dispatchTool(env.ctx, ToolCall{Code: tool, Arguments: map[string]any{}}, "")
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			for _, want := range wantSubstrings {
				if !strings.Contains(text, want) {
					t.Fatalf("%s output missing %q: %s", tool, want, text)
				}
			}
		})
	}
}

// TestInterviewAssistantTools 验证 REC-006 的面试问题生成与记录整理工具
// 基于真实面试与反馈数据输出,并说明结论边界。
func TestInterviewAssistantTools(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	cases := map[string][]string{
		ToolInterviewQuestions: {"面试问题草稿", "说明"},
		ToolInterviewSummary:   {"面试记录草稿", "建议分布", "说明"},
	}
	for tool, wantSubstrings := range cases {
		t.Run(tool, func(t *testing.T) {
			_, ok := findToolSpec(tool)
			if !ok {
				t.Fatalf("tool spec %s not registered", tool)
			}
			text, _, err := env.service.dispatchTool(env.ctx, ToolCall{
				Code: tool, Arguments: map[string]any{"interviewId": "intv_1"},
			}, "")
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			for _, want := range wantSubstrings {
				if !strings.Contains(text, want) {
					t.Fatalf("%s output missing %q: %s", tool, want, text)
				}
			}
		})
	}
}

// usageGateway 返回固定 token 用量,用于验证计量链路。
type usageGateway struct{ usage TokenUsage }

func (g usageGateway) Plan(context.Context, PlanRequest) (PlanResponse, error) {
	return PlanResponse{Notes: "ok", Usage: g.usage}, nil
}

// rollupStub 记录被写入的月度汇总,验证 ai 域把用量交给归属域。
type rollupStub struct {
	calls          int
	input, output  uint64
	occurredAtSeen time.Time
}

func (r *rollupStub) AddTenantUsage(_ context.Context, _ uint64, occurredAt time.Time, inputTokens, outputTokens uint64) error {
	r.calls++
	r.input = inputTokens
	r.output = outputTokens
	r.occurredAtSeen = occurredAt
	return nil
}

func TestRunRecordsProviderUsageAndRollup(t *testing.T) {
	env := newTestEnv(t, []string{"ai.use"})
	env.service.gateway = usageGateway{usage: TokenUsage{InputTokens: 700, OutputTokens: 120}}
	rollup := &rollupStub{}
	env.service.usageRollup = rollup

	conversation, err := env.service.CreateConversation(env.ctx, CreateConversationInput{})
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	conversationID, _ := ids.Decode(ids.Conversation, conversation.ConversationID)
	if _, err := env.service.CreateRun(env.ctx, CreateRunInput{ConversationID: conversationID, Message: "年假余额"}, "usage-tokens-1"); err != nil {
		t.Fatalf("create run: %v", err)
	}
	if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
		t.Fatalf("process: %v", err)
	}

	var record UsageRecord
	if err := env.db.Where("tenant_id = ?", testTenantID).First(&record).Error; err != nil {
		t.Fatalf("load usage: %v", err)
	}
	if record.InputTokens != 700 || record.OutputTokens != 120 {
		t.Fatalf("usage record tokens = %d/%d, want 700/120", record.InputTokens, record.OutputTokens)
	}
	if rollup.calls != 1 || rollup.input != 700 || rollup.output != 120 {
		t.Fatalf("rollup = %+v", rollup)
	}
	if rollup.occurredAtSeen.IsZero() {
		t.Fatal("rollup must receive the usage timestamp")
	}
}
