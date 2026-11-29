package recruitment

import (
	"context"
	"encoding/json"
	"testing"

	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"example.com/aihr/hrms/internal/workflow"
)

const offerApproverID = testMembershipID + 100

type offerTestDirectory struct{ independent bool }

func (d *offerTestDirectory) MembersWithPermissionInTenant(_ context.Context, tenantID uint64, _ string) ([]iam.TenantMembership, error) {
	if tenantID != testTenantID {
		return nil, nil
	}
	members := []iam.TenantMembership{{ID: testMembershipID}}
	if d.independent {
		members = append(members, iam.TenantMembership{ID: offerApproverID})
	}
	return members, nil
}

func wireOfferWorkflow(t *testing.T, s *Service, directory *offerTestDirectory) *inbox.Store {
	t.Helper()
	store, err := workflow.NewStore(s.store.DB(), s.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	s.workflow, err = workflow.NewService(workflow.Options{Store: store, Cipher: s.cipher, Outbox: s.outbox})
	if err != nil {
		t.Fatal(err)
	}
	s.workflow.SetOfferApproverDirectory(directory)
	boxes, err := inbox.NewStore(s.store.DB(), s.store.NewID)
	if err != nil {
		t.Fatal(err)
	}
	return boxes
}

func offerTask(t *testing.T, s *Service, instanceID uint64) workflow.Task {
	t.Helper()
	var task workflow.Task
	if err := s.store.DB().Where("tenant_id = ? AND workflow_instance_id = ?", testTenantID, instanceID).First(&task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

func offerDecisionEvent(t *testing.T, s *Service, instanceID uint64, eventType string) messaging.Message {
	t.Helper()
	var event outbox.Event
	if err := s.store.DB().Where("tenant_id = ? AND aggregate_id = ? AND event_type = ?", testTenantID, instanceID, eventType).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	return messaging.Message{Envelope: messaging.Envelope{TenantID: event.TenantID, EventID: event.EventID,
		Type: event.EventType, Source: messaging.SourceForType(event.EventType), Data: event.PayloadJSON}}
}

func approveTestOffer(t *testing.T, ctx context.Context, s *Service, offerID uint64) {
	t.Helper()
	boxes := wireOfferWorkflow(t, s, &offerTestDirectory{independent: true})
	pending, err := s.SubmitOffer(ctx, offerID)
	if err != nil || pending.Status != OfferPendingApproval {
		t.Fatalf("submit offer = %+v, %v", pending, err)
	}
	instanceID, err := ids.Decode(ids.WorkflowInst, pending.WorkflowInstanceID)
	if err != nil {
		t.Fatal(err)
	}
	task := offerTask(t, s, instanceID)
	if _, err := s.workflow.Act(ctx, workflow.ActRequest{TenantID: testTenantID, TaskID: task.ID, ActorMembershipID: offerApproverID, Action: workflow.ActionApprove}); err != nil {
		t.Fatal(err)
	}
	if err := s.handleOfferApproval(ctx, boxes, offerDecisionEvent(t, s, instanceID, workflow.EventInstanceCompleted)); err != nil {
		t.Fatal(err)
	}
}

func TestOfferApprovalRejectsBypassesAndReplays(t *testing.T) {
	s, ctx := newTestService(t)
	directory := &offerTestDirectory{}
	boxes := wireOfferWorkflow(t, s, directory)
	db := s.store.DB()
	application := Application{TenantID: testTenantID, ID: 8001, StageCode: StageOffer, Status: ApplicationActive}
	if err := db.Create(&application).Error; err != nil {
		t.Fatal(err)
	}
	draft, err := s.CreateOffer(ctx, application.ID, CreateOfferInput{})
	if err != nil {
		t.Fatal(err)
	}
	offerID, _ := ids.Decode(ids.Offer, draft.OfferID)
	assertCannotIssue := func() {
		t.Helper()
		if _, err := s.IssueOffer(ctx, offerID); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
			t.Fatalf("issue without approval: %v", err)
		}
	}
	assertCannotIssue()
	if _, err := s.RespondOffer(ctx, offerID, RespondOfferInput{Accepted: true}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("respond to draft: %v", err)
	}
	if _, err := s.AdvanceApplication(ctx, application.ID, AdvanceApplicationInput{Stage: StageHired}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("direct hire: %v", err)
	}
	// If the recruitment-side write fails, the instance, tasks and events must roll back.
	if err := db.Exec(`CREATE TRIGGER reject_offer_submission BEFORE UPDATE OF workflow_instance_id ON offers
		BEGIN SELECT RAISE(ABORT, 'link unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitOffer(ctx, offerID); err == nil {
		t.Fatal("failed link did not abort submission")
	}
	if _, err := s.workflow.Store().InstanceBySubject(ctx, testTenantID, workflow.SubjectOffer, offerID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("orphaned workflow after failed link: %v", err)
	}
	if err := db.Exec("DROP TRIGGER reject_offer_submission").Error; err != nil {
		t.Fatal(err)
	}
	pending, err := s.SubmitOffer(ctx, offerID)
	if err != nil || pending.Status != OfferPendingApproval {
		t.Fatalf("submit offer = %+v, %v", pending, err)
	}
	instanceID, _ := ids.Decode(ids.WorkflowInst, pending.WorkflowInstanceID)
	blocked, err := s.workflow.OfferApproval(ctx, testTenantID, instanceID)
	if err != nil || blocked.Status != workflow.InstanceBlocked {
		t.Fatalf("workflow should block rather than self-assign: %+v %v", blocked, err)
	}
	assertCannotIssue()
	foreign := tenant.WithContext(ctx, tenant.Context{TenantID: testTenantID + 1, UserID: testUserID, MembershipID: testMembershipID})
	if _, err := s.SubmitOffer(foreign, offerID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("cross-tenant submit: %v", err)
	}
	forgedData, err := json.Marshal(map[string]string{
		"subjectType": workflow.SubjectOffer, "subjectId": ids.Encode(ids.Reference, offerID),
		"workflowInstanceId": pending.WorkflowInstanceID, "status": workflow.InstanceCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	forgedID, err := types.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	forged := messaging.Message{Envelope: messaging.Envelope{
		TenantID: testTenantID, EventID: forgedID, Type: workflow.EventInstanceCompleted,
		Source: messaging.SourceForType(workflow.EventInstanceCompleted), Data: forgedData,
	}}
	if err := s.handleOfferApproval(ctx, boxes, forged); err != nil {
		t.Fatal(err)
	}
	assertCannotIssue()
	directory.independent = true
	resumed, err := s.workflow.RetryStart(ctx, testTenantID, workflow.SubjectOffer, offerID)
	if err != nil || resumed.Status != workflow.InstanceRunning || resumed.ID != instanceID {
		t.Fatalf("retry start = %+v, %v", resumed, err)
	}
	if replay, err := s.SubmitOffer(ctx, offerID); err != nil || replay.WorkflowInstanceID != pending.WorkflowInstanceID {
		t.Fatalf("repeat submission = %+v, %v", replay, err)
	}
	task := offerTask(t, s, instanceID)
	request := workflow.ActRequest{TenantID: testTenantID, TaskID: task.ID, ActorMembershipID: testMembershipID, Action: workflow.ActionReject, Comment: "预算不符"}
	if _, err := s.workflow.Act(ctx, request); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("submitter can reject their own offer: %v", err)
	}
	request.ActorMembershipID = offerApproverID
	if _, err := s.workflow.Act(ctx, request); err != nil {
		t.Fatal(err)
	}
	message := offerDecisionEvent(t, s, instanceID, workflow.EventInstanceRejected)
	if err := db.Exec(`CREATE TRIGGER reject_offer_decision BEFORE UPDATE OF status ON offers
		BEGIN SELECT RAISE(ABORT, 'writeback unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.handleOfferApproval(ctx, boxes, message); err == nil {
		t.Fatal("writeback failure was acknowledged")
	}
	if err := db.Exec("DROP TRIGGER reject_offer_decision").Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.handleOfferApproval(ctx, boxes, message); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.handleOfferApproval(ctx, boxes, forged); err != nil {
		t.Fatal(err)
	}
	stored, err := s.store.OfferByID(ctx, testTenantID, offerID)
	if err != nil || stored.Status != OfferRejected || stored.IssuedAt != nil {
		t.Fatalf("offer after rejection/replay = %+v, %v", stored, err)
	}
	assertCannotIssue()
}
