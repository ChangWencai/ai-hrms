package ai

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

type recoveryEmployment struct{}

type recoveryReadOnlyAttendance struct {
	*attendance.Service
	t *testing.T
}

func (a recoveryReadOnlyAttendance) SubmitAdjustment(context.Context, attendance.SubmitAdjustmentInput, attendance.RequestMeta) (attendance.AttendanceAdjustmentView, error) {
	a.t.Fatal("recovery tried to resubmit an attendance correction")
	return attendance.AttendanceAdjustmentView{}, nil
}

func (a recoveryReadOnlyAttendance) SubmitLeave(context.Context, attendance.SubmitLeaveInput, attendance.RequestMeta) (attendance.LeaveApplicationView, error) {
	a.t.Fatal("recovery tried to resubmit leave")
	return attendance.LeaveApplicationView{}, nil
}

func (recoveryEmployment) SelfEmployeeID(context.Context) (uint64, bool) {
	return testEmployeeID, true
}

func (recoveryEmployment) EmploymentSnapshotsByEmployees(context.Context, []uint64) ([]employee.EmploymentSnapshot, error) {
	return []employee.EmploymentSnapshot{{EmploymentID: testEmploymentID, EmployeeID: testEmployeeID, Status: employee.EmploymentActive}}, nil
}

func (recoveryEmployment) EmploymentSnapshot(context.Context, uint64) (employee.EmploymentSnapshot, error) {
	return employee.EmploymentSnapshot{EmploymentID: testEmploymentID, EmployeeID: testEmployeeID, Status: employee.EmploymentActive}, nil
}

func (recoveryEmployment) ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error) {
	return map[uint64]struct{}{testEmployeeID: {}}, nil
}

func recoveryAttendance(t *testing.T, env *testEnv) (*attendance.Service, *idempotency.Store) {
	t.Helper()
	if err := env.db.AutoMigrate(append(attendance.Models(), idempotency.Models()...)...); err != nil {
		t.Fatal(err)
	}
	store, err := attendance.NewStore(env.db, env.service.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := idempotency.NewStore(env.service.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	directory := recoveryEmployment{}
	domain, err := attendance.NewService(attendance.Options{
		Store: store, Idempotency: keys, Outbox: env.service.outbox, Cipher: env.service.cipher, Identity: directory, Employment: directory,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.db.Transaction(func(tx *gorm.DB) error { return domain.ProvisionTenant(env.ctx, tx, iamBootstrap()) }); err != nil {
		t.Fatal(err)
	}
	if _, err := domain.GrantLeave(env.ctx, attendance.GrantLeaveInput{
		EmploymentID: testEmploymentID, LeaveTypeCode: "annual", GrantedMinutes: 960, PeriodStart: "2026-01-01", PeriodEnd: "2026-12-31",
	}); err != nil {
		t.Fatal(err)
	}
	return domain, keys
}

func TestWorkflowSubmissionRecoveryAfterAttendanceCommit(t *testing.T) {
	for _, tc := range []struct {
		tool, permission, subject, outcome, status string
		args                                       map[string]any
		model                                      any
	}{
		{ToolAdjustmentSubmit, "attendance.adjustment.create_self", attendance.SubjectAttendanceAdjustment, workflow.EventInstanceCompleted, RunSucceeded,
			map[string]any{"punchType": "out", "punchAt": "2026-10-01T18:00:00+08:00", "reason": "missed punch"}, &attendance.AttendanceAdjustment{}},
		{ToolLeaveSubmit, "attendance.leave.create_self", attendance.SubjectLeaveApplication, workflow.EventInstanceRejected, RunRejected,
			map[string]any{"leaveTypeCode": "annual", "startAt": "2026-12-01T09:00:00+08:00", "endAt": "2026-12-01T18:00:00+08:00", "reason": "annual leave"}, &attendance.LeaveApplication{}},
	} {
		t.Run(tc.subject, func(t *testing.T) {
			env := newTestEnv(t, []string{"ai.use", tc.permission})
			boxes := approvalInbox(t, env)
			domain, keys := recoveryAttendance(t, env)
			env.service.attendance = domain
			env.service.gateway = fixedToolPlan{{Code: tc.tool, Arguments: tc.args}}
			runID := queueToolTestRun(t, env, "crash-window")
			if _, err := env.service.ProcessRunsOnce(env.ctx); err != nil {
				t.Fatal(err)
			}
			requestID, token := recoveryConfirmation(t, env, runID)
			if err := env.db.Exec(`CREATE TRIGGER simulate_crash BEFORE INSERT ON ai_approval_requests WHEN NEW.decision_type = 'workflow_gate' BEGIN SELECT RAISE(ABORT, 'simulated crash'); END`).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := env.service.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); err == nil {
				t.Fatal("expected AI writeback to fail after attendance committed")
			}
			confirmation, err := env.service.store.ApprovalRequestByID(env.ctx, testTenantID, requestID)
			if err != nil || confirmation.Status != ConfirmationConfirmed {
				t.Fatalf("confirmation = %+v, %v", confirmation, err)
			}
			inv, err := env.service.store.ToolInvocationForRun(env.ctx, testTenantID, runID, confirmation.ToolInvocationID)
			if err != nil || inv.BusinessRefID != nil {
				t.Fatalf("AI reference unexpectedly persisted: %+v, %v", inv, err)
			}
			id, err := domain.CommittedAISubmission(env.ctx, testTenantID, testMembershipID, tc.subject, inv.IdempotencyKey)
			if err != nil || id == 0 {
				t.Fatalf("committed receipt = %d, %v", id, err)
			}
			for _, scope := range [][2]uint64{{testTenantID + 1, testMembershipID}, {testTenantID, testMembershipID + 1}} {
				if ref, err := domain.CommittedAISubmission(env.ctx, scope[0], scope[1], tc.subject, inv.IdempotencyKey); err != nil || ref != 0 {
					t.Fatalf("receipt visible under wrong scope: %d, %v", ref, err)
				}
			}
			var receipt idempotency.Record
			if err := env.db.Where("tenant_id = ? AND idempotency_key = ?", testTenantID, inv.IdempotencyKey).Take(&receipt).Error; err != nil || receipt.ExpiresAt.Year() != 9999 {
				t.Fatalf("receipt is not durable: %v / %v", receipt.ExpiresAt, err)
			}
			early := workflowMessage(t, testTenantID, tc.outcome, tc.subject, id, 8801)
			if err := env.service.HandleWorkflowEvent(context.Background(), boxes, early); err != nil {
				t.Fatal(err)
			}
			if err := env.db.Exec(`DROP TRIGGER simulate_crash`).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := keys.PurgeExpired(env.ctx, env.db, 100); err != nil {
				t.Fatal(err)
			}
			// Restart with no model plan and no live request identity. Current
			// permissions are irrelevant to projecting the already-committed write.
			restarted, err := NewService(Options{
				Store: env.service.store, Cipher: env.service.cipher, Outbox: env.service.outbox,
				Identity: stubIdentity{}, Attendance: recoveryReadOnlyAttendance{Service: domain, t: t},
			})
			if err != nil {
				t.Fatal(err)
			}
			background := context.Background()
			if n, err := restarted.ProcessRunsOnce(background); n != 0 || err != nil {
				t.Fatalf("recovery tick = %d, %v", n, err)
			}
			if view, err := restarted.GetRun(env.ctx, runID); err != nil || view.Status != RunAwaitingApproval || view.PendingConfirmation != nil {
				t.Fatalf("recovered run = %+v, %v", view, err)
			}
			workflowStatus := workflow.InstanceCompleted
			if tc.status == RunRejected {
				workflowStatus = workflow.InstanceRejected
			}
			restarted.SetWorkflowApprovalReader(approvalStatusReader{workflow.Instance{TenantID: testTenantID, ID: 8801, SubjectType: tc.subject, SubjectID: id, Status: workflowStatus}})
			restarted.now = func() time.Time { return time.Now().Add(time.Minute) }
			if _, err := restarted.ProcessRunsOnce(background); err != nil {
				t.Fatal(err)
			}
			// A late original caller must not overwrite the recovered Workflow link.
			if err := restarted.waitForWorkflow(env.ctx, Run{TenantID: testTenantID, ID: runID}, inv, "late response", &workflowSubmission{subjectType: tc.subject, subjectID: id}, false); err != nil {
				t.Fatal(err)
			}
			linked, err := restarted.store.ToolInvocationForRun(env.ctx, testTenantID, runID, inv.ID)
			if err != nil || linked.BusinessRefType == nil || *linked.BusinessRefType != workflowRef || linked.BusinessRefID == nil || *linked.BusinessRefID != 8801 {
				t.Fatalf("late response overwrote Workflow reference: %+v, %v", linked, err)
			}
			for _, replay := range []bool{true, false} {
				message := early
				if !replay {
					message = workflowMessage(t, testTenantID, tc.outcome, tc.subject, id, 8801)
				}
				if err := restarted.HandleWorkflowEvent(background, boxes, message); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := restarted.DecideConfirmation(env.ctx, runID, requestID, ConfirmationConfirmed, token); err == nil {
				t.Fatal("replayed confirmation was accepted")
			}
			if view, err := restarted.GetRun(env.ctx, runID); err != nil || view.Status != tc.status {
				t.Fatalf("final run = %+v, %v", view, err)
			}
			for _, q := range []*gorm.DB{
				env.db.Model(tc.model).Where("tenant_id = ?", testTenantID),
				env.db.Model(&ApprovalRequest{}).Where("tenant_id = ? AND decision_type = ?", testTenantID, workflowGate),
				env.db.Model(&outbox.Event{}).Where("tenant_id = ? AND aggregate_type = ? AND aggregate_id = ?", testTenantID, tc.subject, id),
				env.db.Model(&Message{}).Where("tenant_id = ? AND message_role = ?", testTenantID, RoleAssistant),
			} {
				var count int64
				if err := q.Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("expected exactly one %T, got %d, %v", q.Statement.Model, count, err)
				}
			}
		})
	}
}

func recoveryConfirmation(t *testing.T, env *testEnv, runID uint64) (uint64, string) {
	t.Helper()
	events, err := env.service.RunEvents(env.ctx, runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.EventType != "confirmation.required" {
			continue
		}
		payload, err := env.service.EventPayload(event)
		if err != nil {
			t.Fatal(err)
		}
		var data struct{ ConfirmationToken, RequestID string }
		if err := json.Unmarshal([]byte(payload), &data); err != nil {
			t.Fatal(err)
		}
		id, err := ids.Decode(ids.Approval, data.RequestID)
		if err != nil {
			t.Fatal(err)
		}
		return id, data.ConfirmationToken
	}
	t.Fatal("missing confirmation event")
	return 0, ""
}
