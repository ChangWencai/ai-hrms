package notification

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID       = uint64(8101)
	testUserID         = uint64(8102)
	testMembershipID   = uint64(8103)
	testOtherMemberID  = uint64(8104)
	testWorkflowInstID = uint64(8105)
	testTaskID         = uint64(8106)
)

type stubWorkflow struct{ initiator uint64 }

func (s stubWorkflow) InstanceInitiator(_ context.Context, _ uint64, instanceID uint64) (uint64, bool) {
	if instanceID != testWorkflowInstID {
		return 0, false
	}
	return s.initiator, true
}

func newTestService(t *testing.T) (*Service, *inbox.Store, context.Context) {
	t.Helper()
	dsn := "file:notification_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), inbox.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 500000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	boxes, err := inbox.NewStore(db, nextID)
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	service, err := NewService(Options{Store: store, Cipher: cipher, Workflow: stubWorkflow{initiator: testMembershipID}})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, boxes, ctx
}

func workflowMessage(t *testing.T, eventType string, payload map[string]any) messaging.Message {
	t.Helper()
	data, _ := json.Marshal(payload)
	eventID, err := types.NewUUID()
	if err != nil {
		t.Fatalf("event id: %v", err)
	}
	return messaging.Message{Envelope: messaging.Envelope{
		TenantID: testTenantID,
		EventID:  eventID,
		Type:     eventType,
		Source:   "workflow",
		Data:     data,
	}}
}

func TestTaskAssignedCreatesNotification(t *testing.T) {
	service, boxes, ctx := newTestService(t)
	message := workflowMessage(t, "com.aihr.workflow.task.assigned.v1", map[string]any{
		"taskId":               ids.Encode(ids.WorkflowTask, testTaskID),
		"workflowInstanceId":   ids.Encode(ids.WorkflowInst, testWorkflowInstID),
		"subjectType":          "leave_application",
		"subjectId":            ids.Encode(ids.Reference, 77),
		"assigneeMembershipId": ids.Encode(ids.Membership, testOtherMemberID),
	})
	if err := service.HandleWorkflowEvent(ctx, boxes, message); err != nil {
		t.Fatalf("handle event: %v", err)
	}
	// The recipient is the assignee, so the caller's own inbox stays empty.
	if result, err := service.List(ctx, ListInput{}); err != nil || len(result.Items) != 0 || result.UnreadCount != 0 {
		t.Fatalf("caller inbox = %+v, %v", result, err)
	}
	// Replaying the same event is a no-op thanks to the inbox record.
	if err := service.HandleWorkflowEvent(ctx, boxes, message); err != nil {
		t.Fatalf("replay: %v", err)
	}
	otherCtx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testOtherMemberID,
	})
	result, err := service.List(otherCtx, ListInput{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(result.Items) != 1 || result.UnreadCount != 1 {
		t.Fatalf("assignee inbox = %+v", result)
	}
	item := result.Items[0]
	if item.DeepLink == nil || !strings.Contains(*item.DeepLink, "/workflow/tasks/") {
		t.Fatalf("deep link = %v", item.DeepLink)
	}
	if item.Title == "" || !strings.Contains(item.Body, "请假申请") {
		t.Fatalf("notification content = %+v", item)
	}
}

func TestNotificationRollsBackWhenInboxCheckpointFails(t *testing.T) {
	service, boxes, ctx := newTestService(t)
	db := service.store.DB()
	if err := db.Exec(`CREATE TRIGGER test_inbox_failure
		BEFORE UPDATE ON event_inbox
		BEGIN SELECT RAISE(ABORT, 'test inbox update failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	message := workflowMessage(t, "com.aihr.workflow.task.assigned.v1", map[string]any{
		"taskId":               ids.Encode(ids.WorkflowTask, testTaskID),
		"subjectType":          "leave_application",
		"assigneeMembershipId": ids.Encode(ids.Membership, testMembershipID),
	})
	if err := service.HandleWorkflowEvent(ctx, boxes, message); err == nil {
		t.Fatal("expected failed inbox checkpoint")
	}
	if result, err := service.List(ctx, ListInput{}); err != nil || len(result.Items) != 0 {
		t.Fatalf("notification survived failed checkpoint: %+v, %v", result, err)
	}
	if err := db.Exec("DROP TRIGGER test_inbox_failure").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := service.HandleWorkflowEvent(ctx, boxes, message); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := service.List(ctx, ListInput{}); err != nil || len(result.Items) != 1 {
		t.Fatalf("expected one notification after retry: %+v, %v", result, err)
	}
}

func TestInstanceOutcomeNotifiesInitiator(t *testing.T) {
	service, boxes, ctx := newTestService(t)
	events := []struct {
		eventType string
		title     string
	}{
		{"com.aihr.workflow.instance.started.v1", "你的申请已进入审批"},
		{"com.aihr.workflow.instance.completed.v1", "你的申请已通过"},
		{"com.aihr.workflow.instance.rejected.v1", "你的申请被拒绝"},
		{"com.aihr.workflow.instance.cancelled.v1", "审批流程已取消"},
	}
	for _, event := range events {
		message := workflowMessage(t, event.eventType, map[string]any{
			"workflowInstanceId": ids.Encode(ids.WorkflowInst, testWorkflowInstID),
			"subjectType":        "leave_application",
			"subjectId":          ids.Encode(ids.Reference, 88),
			"status":             "running",
		})
		if err := service.HandleWorkflowEvent(ctx, boxes, message); err != nil {
			t.Fatalf("handle %s: %v", event.eventType, err)
		}
	}
	result, err := service.List(ctx, ListInput{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(result.Items) != len(events) || result.UnreadCount != int64(len(events)) {
		t.Fatalf("inbox = %+v", result)
	}
	titles := map[string]bool{}
	for _, item := range result.Items {
		titles[item.Title] = true
		if item.BusinessRefType == nil || *item.BusinessRefType != "workflow_instance" {
			t.Fatalf("business ref = %v", item.BusinessRefType)
		}
	}
	for _, event := range events {
		if !titles[event.title] {
			t.Fatalf("missing title %q in %v", event.title, titles)
		}
	}
	// An unknown instance yields no notification (no recipient to notify).
	unknown := workflowMessage(t, "com.aihr.workflow.instance.completed.v1", map[string]any{
		"workflowInstanceId": ids.Encode(ids.WorkflowInst, 999999),
		"subjectType":        "leave_application",
	})
	if err := service.HandleWorkflowEvent(ctx, boxes, unknown); err != nil {
		t.Fatalf("unknown instance: %v", err)
	}
	if result, err := service.List(ctx, ListInput{}); err != nil || len(result.Items) != len(events) {
		t.Fatalf("inbox after unknown instance = %+v, %v", result, err)
	}
}

func TestMarkReadAndUnreadFilter(t *testing.T) {
	service, _, ctx := newTestService(t)
	for index := 0; index < 3; index++ {
		if err := service.Notify(ctx, nil, testTenantID, NotifyInput{
			RecipientMembershipID: testMembershipID,
			TemplateCode:          "custom",
			Title:                 "测试通知",
			Body:                  "内容",
		}); err != nil {
			t.Fatalf("notify: %v", err)
		}
	}
	result, err := service.List(ctx, ListInput{})
	if err != nil || result.UnreadCount != 3 {
		t.Fatalf("initial inbox = %+v, %v", result, err)
	}
	notificationID, _ := ids.Decode(ids.Notification, result.Items[0].NotificationID)
	view, err := service.MarkRead(ctx, notificationID)
	if err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if view.ReadAt == nil {
		t.Fatalf("readAt missing: %+v", view)
	}
	unread, err := service.List(ctx, ListInput{UnreadOnly: true})
	if err != nil || len(unread.Items) != 2 || unread.UnreadCount != 2 {
		t.Fatalf("unread inbox = %+v, %v", unread, err)
	}
	// Another member cannot read the caller's notification.
	otherCtx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testOtherMemberID,
	})
	if _, err := service.MarkRead(otherCtx, notificationID); err == nil {
		t.Fatal("foreign notification should not be readable")
	}
	marked, err := service.MarkAllRead(ctx)
	if err != nil || marked.Updated != 2 {
		t.Fatalf("mark all read = %+v, %v", marked, err)
	}
	after, err := service.List(ctx, ListInput{})
	if err != nil || after.UnreadCount != 0 {
		t.Fatalf("inbox after mark all = %+v, %v", after, err)
	}
}

var _ = time.Now
