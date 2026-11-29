package attendance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(1001)
	testUserID       = uint64(2001)
	testMembershipID = uint64(3001)
	testEmployeeID   = uint64(4001)
	testEmploymentID = uint64(5001)
)

type stubIdentity struct{ employeeID uint64 }

func (s stubIdentity) SelfEmployeeID(context.Context) (uint64, bool) {
	return s.employeeID, s.employeeID != 0
}

type stubEmployment struct {
	snapshots []employee.EmploymentSnapshot
}

func (s stubEmployment) EmploymentSnapshot(_ context.Context, employmentID uint64) (employee.EmploymentSnapshot, error) {
	for _, snapshot := range s.snapshots {
		if snapshot.EmploymentID == employmentID {
			return snapshot, nil
		}
	}
	return employee.EmploymentSnapshot{}, apperr.NotFound
}

func (s stubEmployment) EmploymentSnapshotsByEmployees(_ context.Context, employeeIDs []uint64) ([]employee.EmploymentSnapshot, error) {
	targets := map[uint64]struct{}{}
	for _, employeeID := range employeeIDs {
		targets[employeeID] = struct{}{}
	}
	result := make([]employee.EmploymentSnapshot, 0, len(s.snapshots))
	for _, snapshot := range s.snapshots {
		if _, ok := targets[snapshot.EmployeeID]; ok {
			result = append(result, snapshot)
		}
	}
	return result, nil
}

func (s stubEmployment) ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error) {
	result := map[uint64]struct{}{}
	for _, snapshot := range s.snapshots {
		result[snapshot.EmployeeID] = struct{}{}
	}
	return result, nil
}

type stubWorkflow struct{ cancelled bool }

func (s *stubWorkflow) InstanceRef(context.Context, uint64, string, uint64) (workflow.Instance, bool) {
	return workflow.Instance{}, false
}

func (s *stubWorkflow) RetryStart(context.Context, uint64, string, uint64) (workflow.Instance, error) {
	return workflow.Instance{ID: 9001}, nil
}

func (s *stubWorkflow) Cancel(context.Context, uint64, string, uint64, uint64) error {
	s.cancelled = true
	return nil
}

type testEnvironment struct {
	service  *Service
	store    *Store
	db       *gorm.DB
	boxes    *inbox.Store
	workflow *stubWorkflow
	ctx      context.Context
}

func newTestEnvironment(t *testing.T) *testEnvironment {
	t.Helper()
	dsn := "file:attendance_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sqlite handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(append(Models(), append(outbox.Models(), append(inbox.Models(), idempotency.Models()...)...)...)...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) {
		next++
		return 900000 + next, nil
	}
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
	idempotencyStore, err := idempotency.NewStore(nextID)
	if err != nil {
		t.Fatalf("idempotency: %v", err)
	}
	boxes, err := inbox.NewStore(db, nextID)
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	stubFlow := &stubWorkflow{}
	employment := stubEmployment{snapshots: []employee.EmploymentSnapshot{{
		EmploymentID: testEmploymentID,
		EmployeeID:   testEmployeeID,
		EmployeeName: "测试员工",
		Status:       employee.EmploymentActive,
	}}}
	service, err := NewService(Options{
		Store:       store,
		Cipher:      cipher,
		Outbox:      outboxWriter,
		Idempotency: idempotencyStore,
		Employment:  employment,
		Identity:    stubIdentity{employeeID: testEmployeeID},
		Workflow:    stubFlow,
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID:     testTenantID,
		UserID:       testUserID,
		MembershipID: testMembershipID,
	})
	return &testEnvironment{service: service, store: store, db: db, boxes: boxes, workflow: stubFlow, ctx: ctx}
}

func (e *testEnvironment) provision(t *testing.T) {
	t.Helper()
	err := e.db.Transaction(func(tx *gorm.DB) error {
		return e.service.ProvisionTenant(e.ctx, tx, iam.TenantBootstrap{
			TenantID:          testTenantID,
			TenantName:        "测试企业",
			OwnerMembershipID: testMembershipID,
			Timezone:          "Asia/Shanghai",
		})
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
}

func TestProvisionTenantCreatesLeaveTypesAndPolicy(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)

	types, err := env.service.ListLeaveTypes(env.ctx, false)
	if err != nil {
		t.Fatalf("list leave types: %v", err)
	}
	// 内置 6 种常规假期 + 调休(加班选择调休补偿时入账)。
	if len(types) != 7 {
		t.Fatalf("leave types = %d, want 7", len(types))
	}
	hasCompTime := false
	for _, item := range types {
		if item.Code == "comp_time" {
			hasCompTime = true
		}
	}
	if !hasCompTime {
		t.Fatal("missing comp_time leave type")
	}
	policies, err := env.service.ListPolicies(env.ctx)
	if err != nil {
		t.Fatalf("list policies: %v", err)
	}
	if len(policies) != 1 || policies[0].CurrentVersion == nil {
		t.Fatalf("policies = %+v", policies)
	}
	if policies[0].CurrentVersion.Rules.StandardDayMinutes() != 480 {
		t.Fatalf("standard day = %d, want 480", policies[0].CurrentVersion.Rules.StandardDayMinutes())
	}
}

func TestLeavePreviewAndSegments(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)

	preview, err := env.service.PreviewLeave(env.ctx, LeavePreviewInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-12-01T09:00:00+08:00",
		EndsAt:        "2026-12-02T18:00:00+08:00",
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.RequestedMinutes != 960 || preview.RequestedDays != "2.00" {
		t.Fatalf("preview minutes = %d days = %s", preview.RequestedMinutes, preview.RequestedDays)
	}
	if len(preview.Segments) != 2 {
		t.Fatalf("segments = %d, want 2", len(preview.Segments))
	}
	if preview.AvailableMinutes != 0 || len(preview.Warnings) == 0 {
		t.Fatalf("preview without balance = %+v", preview)
	}
	// A weekend-only request has no working time.
	if _, err := env.service.PreviewLeave(env.ctx, LeavePreviewInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-11-28T09:00:00+08:00",
		EndsAt:        "2026-11-29T18:00:00+08:00",
	}); err == nil {
		t.Fatal("weekend preview should fail")
	}
}

func (e *testEnvironment) grant(t *testing.T, leaveTypeCode string, minutes int64) {
	t.Helper()
	if _, err := e.service.GrantLeave(e.ctx, GrantLeaveInput{
		EmploymentID:   testEmploymentID,
		LeaveTypeCode:  leaveTypeCode,
		GrantedMinutes: minutes,
		PeriodStart:    "2026-01-01",
		PeriodEnd:      "2026-12-31",
	}); err != nil {
		t.Fatalf("grant %s: %v", leaveTypeCode, err)
	}
}

func TestSubmitReservesBalanceAndIsIdempotent(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)
	env.grant(t, "annual", 4800)

	preview, err := env.service.PreviewLeave(env.ctx, LeavePreviewInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-12-01T09:00:00+08:00",
		EndsAt:        "2026-12-02T18:00:00+08:00",
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	input := SubmitLeaveInput{
		LeaveTypeCode:          "annual",
		StartsAt:               "2026-12-01T09:00:00+08:00",
		EndsAt:                 "2026-12-02T18:00:00+08:00",
		Reason:                 "个人事务",
		ExpectedBalanceVersion: preview.BalanceVersion,
		ExpectedPolicyVersion:  preview.PolicyVersion,
	}
	meta := RequestMeta{IdempotencyKey: "key-1"}
	view, err := env.service.SubmitLeave(env.ctx, input, meta)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if view.Status != LeaveSubmitted || view.WorkflowStartStatus != "pending" {
		t.Fatalf("view = %+v", view)
	}
	if view.RequestedMinutes != 960 || view.RequestedDays != "2.00" {
		t.Fatalf("view minutes = %+v", view)
	}

	// The reservation is visible in the balance.
	accounts, err := env.service.ListAccounts(env.ctx, 0, true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if len(accounts) != 1 || accounts[0].ReservedMinutes != 960 || accounts[0].AvailableMinutes != 3840 {
		t.Fatalf("accounts = %+v", accounts)
	}
	// The submit event is queued for the workflow.
	var queued int64
	if err := env.db.WithContext(env.ctx).Model(&outbox.Event{}).
		Where("tenant_id = ? AND event_type = ?", testTenantID, EventLeaveSubmitted).Count(&queued).Error; err != nil {
		t.Fatalf("count outbox: %v", err)
	}
	if queued != 1 {
		t.Fatalf("outbox submitted events = %d, want 1", queued)
	}
	// Replaying the same idempotency key returns the same application.
	replayed, err := env.service.SubmitLeave(env.ctx, input, meta)
	if err != nil {
		t.Fatalf("replay submit: %v", err)
	}
	if replayed.ApplicationID != view.ApplicationID {
		t.Fatalf("replay application = %s, want %s", replayed.ApplicationID, view.ApplicationID)
	}
	// A different payload with the same key is rejected.
	conflictInput := input
	conflictInput.StartsAt = "2026-12-07T09:00:00+08:00"
	conflictInput.EndsAt = "2026-12-07T18:00:00+08:00"
	if _, err := env.service.SubmitLeave(env.ctx, conflictInput, meta); !apperr.Is(err, "IDEMPOTENCY_KEY_REUSED") {
		t.Fatalf("conflicting idempotency error = %v", err)
	}
	// Overlapping applications are rejected before the workflow starts.
	overlapInput := input
	overlapInput.StartsAt = "2026-12-02T09:00:00+08:00"
	overlapInput.EndsAt = "2026-12-02T18:00:00+08:00"
	overlapInput.ExpectedBalanceVersion = ""
	overlapInput.ExpectedPolicyVersion = ""
	if _, err := env.service.SubmitLeave(env.ctx, overlapInput, RequestMeta{IdempotencyKey: "key-2"}); !apperr.Is(err, "LEAVE_APPLICATION_OVERLAP") {
		t.Fatalf("overlap error = %v", err)
	}
}

func TestSubmitRejectsStalePreviewAndInsufficientBalance(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)
	env.grant(t, "annual", 480)

	input := SubmitLeaveInput{
		LeaveTypeCode:          "annual",
		StartsAt:               "2026-12-01T09:00:00+08:00",
		EndsAt:                 "2026-12-02T18:00:00+08:00",
		ExpectedPolicyVersion:  "attv_stale",
		ExpectedBalanceVersion: "balv_stale",
	}
	if _, err := env.service.SubmitLeave(env.ctx, input, RequestMeta{IdempotencyKey: "stale-1"}); !apperr.Is(err, "PREVIEW_STALE") {
		t.Fatalf("stale preview error = %v", err)
	}
	input.ExpectedPolicyVersion = ""
	input.ExpectedBalanceVersion = ""
	if _, err := env.service.SubmitLeave(env.ctx, input, RequestMeta{IdempotencyKey: "insufficient-1"}); !apperr.Is(err, "LEAVE_BALANCE_INSUFFICIENT") {
		t.Fatalf("insufficient error = %v", err)
	}
}

func (e *testEnvironment) workflowEvent(t *testing.T, eventType string, applicationID uint64, reason string) {
	t.Helper()
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatalf("uuid: %v", err)
	}
	payload, err := json.Marshal(map[string]any{
		"subjectType":        SubjectLeaveApplication,
		"subjectId":          ids.Encode(ids.Reference, applicationID),
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, 7001),
		"reasonCode":         reason,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	message := messaging.Message{Envelope: messaging.Envelope{
		TenantID: testTenantID,
		EventID:  eventID,
		Source:   "workflow",
		Type:     eventType,
		Time:     time.Now().UTC(),
		Data:     payload,
	}}
	if err := e.service.HandleWorkflowEvent(e.ctx, e.boxes, message); err != nil {
		t.Fatalf("handle workflow event %s: %v", eventType, err)
	}
}

func TestWorkflowOutcomeMovesReservationToUsed(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)
	env.grant(t, "annual", 4800)
	view, err := env.service.SubmitLeave(env.ctx, SubmitLeaveInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-12-01T09:00:00+08:00",
		EndsAt:        "2026-12-02T18:00:00+08:00",
	}, RequestMeta{IdempotencyKey: "flow-1"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	applicationID, err := ids.Decode(ids.LeaveApp, view.ApplicationID)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	env.workflowEvent(t, "com.aihr.workflow.instance.started.v1", applicationID, "")
	pending, err := env.service.GetApplication(env.ctx, applicationID, true)
	if err != nil {
		t.Fatalf("get after start: %v", err)
	}
	if pending.Status != LeavePendingApproval || pending.WorkflowStartStatus != "started" {
		t.Fatalf("after start = %+v", pending)
	}

	// Broker delivery has no signed-in actor. Fail after the application and
	// ledger have been updated to prove both roll back with the inbox row.
	completion := messaging.Message{Envelope: workflowEnvelope(t, applicationID, SubjectLeaveApplication, "completed")}
	if err := env.db.Exec(`CREATE TRIGGER reject_inbox_completion BEFORE UPDATE OF status ON event_inbox
		BEGIN SELECT RAISE(ABORT, 'inbox completion failed'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.service.HandleWorkflowEvent(context.Background(), env.boxes, completion); err == nil {
		t.Fatal("inbox completion failure was not returned")
	}
	pending, err = env.service.GetApplication(env.ctx, applicationID, true)
	if err != nil || pending.Status != LeavePendingApproval {
		t.Fatalf("after failed approval = %+v, error = %v", pending, err)
	}
	beforeRetry, err := env.service.ListAccounts(env.ctx, 0, true)
	if err != nil || len(beforeRetry) != 1 || beforeRetry[0].UsedMinutes != 0 || beforeRetry[0].ReservedMinutes != 960 {
		t.Fatalf("balance after failed approval = %+v, error = %v", beforeRetry, err)
	}
	var rows int64
	if err := env.db.Model(&inbox.Record{}).Where("tenant_id = ? AND event_id = ?", testTenantID, completion.Envelope.EventID).Count(&rows).Error; err != nil || rows != 0 {
		t.Fatalf("failed approval inbox rows = %d, error = %v", rows, err)
	}
	if err := env.db.Exec("DROP TRIGGER reject_inbox_completion").Error; err != nil {
		t.Fatal(err)
	}
	if err := env.service.HandleWorkflowEvent(context.Background(), env.boxes, completion); err != nil {
		t.Fatal(err)
	}
	approved, err := env.service.GetApplication(env.ctx, applicationID, true)
	if err != nil {
		t.Fatalf("get after approval: %v", err)
	}
	if approved.Status != LeaveApproved {
		t.Fatalf("status = %s, want approved", approved.Status)
	}
	accounts, err := env.service.ListAccounts(env.ctx, 0, true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if accounts[0].UsedMinutes != 960 || accounts[0].ReservedMinutes != 0 {
		t.Fatalf("account after approval = %+v", accounts[0])
	}
	// A duplicate completion event must not double count.
	if err := env.service.HandleWorkflowEvent(context.Background(), env.boxes, completion); err != nil {
		t.Fatal(err)
	}
	accounts, err = env.service.ListAccounts(env.ctx, 0, true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if accounts[0].UsedMinutes != 960 {
		t.Fatalf("duplicate completion changed the balance: %+v", accounts[0])
	}
	// The ledger keeps the reserve and consume entries.
	accountID, err := ids.Decode(ids.LeaveAccount, accounts[0].AccountID)
	if err != nil {
		t.Fatalf("decode account: %v", err)
	}
	ledger, err := env.service.Ledger(env.ctx, accountID, true)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	entryTypes := map[string]int{}
	for _, entry := range ledger {
		entryTypes[entry.EntryType]++
	}
	if entryTypes[LedgerGrant] != 1 || entryTypes[LedgerReserve] != 1 || entryTypes[LedgerConsume] != 1 {
		t.Fatalf("ledger entry types = %v", entryTypes)
	}
}

func TestWithdrawReleasesReservation(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)
	env.grant(t, "annual", 4800)
	view, err := env.service.SubmitLeave(env.ctx, SubmitLeaveInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-12-03T09:00:00+08:00",
		EndsAt:        "2026-12-03T18:00:00+08:00",
	}, RequestMeta{IdempotencyKey: "withdraw-1"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	applicationID, err := ids.Decode(ids.LeaveApp, view.ApplicationID)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	withdrawn, err := env.service.WithdrawLeave(env.ctx, applicationID, RequestMeta{IdempotencyKey: "withdraw-2", IfMatch: view.Version})
	if err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if withdrawn.Status != LeaveWithdrawn {
		t.Fatalf("status = %s, want withdrawn", withdrawn.Status)
	}
	accounts, err := env.service.ListAccounts(env.ctx, 0, true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if accounts[0].ReservedMinutes != 0 || accounts[0].AvailableMinutes != 4800 {
		t.Fatalf("balance after withdraw = %+v", accounts[0])
	}
	// A withdrawn application cannot be withdrawn again.
	if _, err := env.service.WithdrawLeave(env.ctx, applicationID, RequestMeta{IdempotencyKey: "withdraw-3"}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("second withdraw error = %v", err)
	}
	// A rejected approval releases the reservation as well.
	second, err := env.service.SubmitLeave(env.ctx, SubmitLeaveInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-12-04T09:00:00+08:00",
		EndsAt:        "2026-12-04T18:00:00+08:00",
	}, RequestMeta{IdempotencyKey: "withdraw-4"})
	if err != nil {
		t.Fatalf("second submit: %v", err)
	}
	secondID, _ := ids.Decode(ids.LeaveApp, second.ApplicationID)
	env.workflowEvent(t, "com.aihr.workflow.instance.rejected.v1", secondID, "")
	rejected, err := env.service.GetApplication(env.ctx, secondID, true)
	if err != nil {
		t.Fatalf("get rejected: %v", err)
	}
	if rejected.Status != LeaveRejected {
		t.Fatalf("status = %s, want rejected", rejected.Status)
	}
	accounts, err = env.service.ListAccounts(env.ctx, 0, true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if accounts[0].ReservedMinutes != 0 || accounts[0].UsedMinutes != 0 {
		t.Fatalf("balance after rejection = %+v", accounts[0])
	}
}

func TestBlockedWorkflowCanBeRetried(t *testing.T) {
	env := newTestEnvironment(t)
	env.provision(t)
	env.grant(t, "annual", 4800)
	view, err := env.service.SubmitLeave(env.ctx, SubmitLeaveInput{
		LeaveTypeCode: "annual",
		StartsAt:      "2026-12-08T09:00:00+08:00",
		EndsAt:        "2026-12-08T18:00:00+08:00",
	}, RequestMeta{IdempotencyKey: "blocked-1"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	applicationID, _ := ids.Decode(ids.LeaveApp, view.ApplicationID)
	env.workflowEvent(t, "com.aihr.workflow.instance.blocked.v1", applicationID, "NO_MANAGER")
	blocked, err := env.service.GetApplication(env.ctx, applicationID, true)
	if err != nil {
		t.Fatalf("get blocked: %v", err)
	}
	if blocked.Status != LeaveBlocked || blocked.WorkflowStartStatus != "blocked" {
		t.Fatalf("blocked view = %+v", blocked)
	}
	if blocked.WorkflowStartErrorCode == nil || *blocked.WorkflowStartErrorCode != "NO_MANAGER" {
		t.Fatalf("blocked error code = %+v", blocked.WorkflowStartErrorCode)
	}
	retried, err := env.service.RetryLeaveWorkflow(env.ctx, applicationID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried.Status != LeavePendingApproval || retried.WorkflowStartStatus != "started" {
		t.Fatalf("retried view = %+v", retried)
	}
}

func TestRulesComputeBreakAndWorkdays(t *testing.T) {
	rules := defaultPolicyRules("Asia/Shanghai")
	if err := rules.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if rules.StandardDayMinutes() != 480 {
		t.Fatalf("standard day = %d", rules.StandardDayMinutes())
	}
	segments, err := rules.planSegments(
		time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("CST", 8*3600)),
		time.Date(2026, 12, 1, 12, 30, 0, 0, time.FixedZone("CST", 8*3600)),
	)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(segments) != 1 || segments[0].Minutes != 180 {
		t.Fatalf("segments = %+v, want 180 minutes (210 minutes minus the 30 minute break overlap)", segments)
	}
}
