package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idgen"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/tenant"
)

type fakeResolver struct {
	assignees map[string]uint64
}

func (f *fakeResolver) ResolveAssignees(_ context.Context, _ uint64, _ string, _ uint64, nodes []NodeDefinition, _ uint64) (map[string]uint64, error) {
	result := map[string]uint64{}
	for _, node := range nodes {
		result[node.Code] = f.assignees[node.Code]
	}
	return result, nil
}

type workflowEnv struct {
	service  *Service
	store    *Store
	resolver *fakeResolver
	version  uint64
}

func newWorkflowEnv(t *testing.T) *workflowEnv {
	t.Helper()
	connections, err := store.OpenSQLite(t.TempDir() + "/workflow.db")
	if err != nil {
		t.Fatalf("OpenSQLite() error = %v", err)
	}
	t.Cleanup(func() { _ = connections.Close() })
	models := append(Models(), outbox.Models()...)
	if err := store.AutoMigrate(connections.DB, models...); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	identifier, err := idgen.New(1)
	if err != nil {
		t.Fatalf("idgen.New() error = %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), make([]byte, 32))
	if err != nil {
		t.Fatalf("secrets.New() error = %v", err)
	}
	writer, err := outbox.NewWriter(identifier.Next)
	if err != nil {
		t.Fatalf("outbox.NewWriter() error = %v", err)
	}
	wfStore, err := NewStore(connections.DB, identifier.Next)
	if err != nil {
		t.Fatalf("NewStore() error = %v", err)
	}
	resolver := &fakeResolver{assignees: map[string]uint64{"manager": 101, "hr": 202}}
	service, err := NewService(Options{
		Store:    wfStore,
		Cipher:   cipher,
		Outbox:   writer,
		Resolver: resolver,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	definitionID, err := identifier.Next()
	if err != nil {
		t.Fatalf("next id: %v", err)
	}
	definition := Definition{
		TenantID: 7, ID: definitionID, Code: "leave_application", Name: "请假审批",
		Status: "active", CreatedByMembershipID: 1,
	}
	if err := wfStore.CreateDefinition(connections.DB, definition); err != nil {
		t.Fatalf("CreateDefinition() error = %v", err)
	}
	versionID, err := identifier.Next()
	if err != nil {
		t.Fatalf("next id: %v", err)
	}
	template := TemplateDefinition{
		Type: "sequential",
		Nodes: []NodeDefinition{
			{Code: "manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 24},
			{Code: "hr", Name: "人事审批", AssigneeType: AssigneePermission, PermissionCode: "attendance.leave.approve", DueInHours: 24},
		},
	}
	payload, _ := json.Marshal(template)
	now := time.Now().UTC()
	version := Version{
		TenantID: 7, ID: versionID, WorkflowDefinitionID: definitionID, VersionNo: 1,
		DefinitionJSON: payload, PublishedAt: &now, CreatedByMembershipID: 1,
	}
	if err := wfStore.CreateVersion(connections.DB, version); err != nil {
		t.Fatalf("CreateVersion() error = %v", err)
	}
	return &workflowEnv{service: service, store: wfStore, resolver: resolver, version: versionID}
}

func (e *workflowEnv) start(t *testing.T, subjectID uint64) (Instance, bool) {
	t.Helper()
	instance, created, err := e.service.Start(context.Background(), StartRequest{
		TenantID: 7, SubjectType: "leave_application", SubjectID: subjectID, RequesterMembershipID: 5,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	return instance, created
}

func TestWorkflowSequentialApprovalCompletes(t *testing.T) {
	env := newWorkflowEnv(t)
	instance, created := env.start(t, 1001)
	if !created || instance.Status != InstanceRunning {
		t.Fatalf("instance = %+v, created = %v", instance, created)
	}
	// Idempotent start for the same subject.
	again, createdAgain := env.start(t, 1001)
	if createdAgain || again.ID != instance.ID {
		t.Fatalf("duplicate start created a new instance: %d vs %d", again.ID, instance.ID)
	}
	tasks, err := env.store.PendingTasksForInstance(context.Background(), 7, instance.ID)
	if err != nil {
		t.Fatalf("PendingTasksForInstance() error = %v", err)
	}
	if len(tasks) != 1 || tasks[0].NodeCode != "manager" || *tasks[0].AssigneeMembershipID != 101 {
		t.Fatalf("first task = %+v", tasks)
	}
	// A non-assignee cannot decide the task.
	if _, err := env.service.Act(context.Background(), ActRequest{
		TenantID: 7, TaskID: tasks[0].ID, ActorMembershipID: 999, Action: ActionApprove,
	}); !apperr.Is(err, "PERMISSION_DENIED") {
		t.Fatalf("non-assignee decision error = %v", err)
	}
	// Approve the first node: the next task is created for the selected assignee.
	if _, err := env.service.Act(context.Background(), ActRequest{
		TenantID: 7, TaskID: tasks[0].ID, ActorMembershipID: 101, Action: ActionApprove, Comment: "同意",
		ExpectedTaskVersion: tasks[0].Version, ExpectedInstanceVersion: instance.Version,
	}); err != nil {
		t.Fatalf("first Act() error = %v", err)
	}
	tasks, _ = env.store.PendingTasksForInstance(context.Background(), 7, instance.ID)
	if len(tasks) != 1 || tasks[0].NodeCode != "hr" || *tasks[0].AssigneeMembershipID != 202 {
		t.Fatalf("second task = %+v", tasks)
	}
	// Stale versions are rejected.
	if _, err := env.service.Act(context.Background(), ActRequest{
		TenantID: 7, TaskID: tasks[0].ID, ActorMembershipID: 202, Action: ActionApprove, ExpectedTaskVersion: 99,
	}); !apperr.Is(err, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("stale version error = %v", err)
	}
	// Approve the final node: the instance completes.
	updated, _ := env.store.InstanceBySubject(context.Background(), 7, "leave_application", 1001)
	if _, err := env.service.Act(context.Background(), ActRequest{
		TenantID: 7, TaskID: tasks[0].ID, ActorMembershipID: 202, Action: ActionApprove,
		ExpectedTaskVersion: tasks[0].Version, ExpectedInstanceVersion: updated.Version,
	}); err != nil {
		t.Fatalf("final Act() error = %v", err)
	}
	final, err := env.store.InstanceBySubject(context.Background(), 7, "leave_application", 1001)
	if err != nil {
		t.Fatalf("InstanceBySubject() error = %v", err)
	}
	if final.Status != InstanceCompleted || final.CompletedAt == nil {
		t.Fatalf("final instance = %+v", final)
	}
	var events []outbox.Event
	if err := env.store.db.Where("tenant_id = ?", 7).Order("created_at ASC").Find(&events).Error; err != nil {
		t.Fatalf("load outbox: %v", err)
	}
	typesSeen := map[string]bool{}
	for _, event := range events {
		typesSeen[event.EventType] = true
	}
	for _, expected := range []string{EventInstanceStarted, EventTaskAssigned, EventTaskCompleted, EventInstanceCompleted} {
		if !typesSeen[expected] {
			t.Fatalf("missing outbox event %q, saw %v", expected, typesSeen)
		}
	}
}

func TestWorkflowRejectTerminatesInstance(t *testing.T) {
	env := newWorkflowEnv(t)
	instance, _ := env.start(t, 1002)
	tasks, _ := env.store.PendingTasksForInstance(context.Background(), 7, instance.ID)
	if _, err := env.service.Act(context.Background(), ActRequest{
		TenantID: 7, TaskID: tasks[0].ID, ActorMembershipID: 101, Action: ActionReject, Comment: "档期冲突",
	}); err != nil {
		t.Fatalf("reject error = %v", err)
	}
	final, _ := env.store.InstanceBySubject(context.Background(), 7, "leave_application", 1002)
	if final.Status != InstanceRejected {
		t.Fatalf("instance status = %q", final.Status)
	}
	remaining, _ := env.store.PendingTasksForInstance(context.Background(), 7, instance.ID)
	if len(remaining) != 0 {
		t.Fatalf("pending tasks after reject = %d", len(remaining))
	}
	// Rejecting requires a reason.
	if _, err := env.service.Act(context.Background(), ActRequest{
		TenantID: 7, TaskID: tasks[0].ID, ActorMembershipID: 101, Action: ActionReject,
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("reject without comment error = %v", err)
	}
}

func TestWorkflowBlockedStartAndRetry(t *testing.T) {
	env := newWorkflowEnv(t)
	env.resolver.assignees = map[string]uint64{"manager": 0, "hr": 202}
	instance, created := env.start(t, 1003)
	if !created || instance.Status != InstanceBlocked {
		t.Fatalf("blocked instance = %+v, created = %v", instance, created)
	}
	if _, err := env.service.RetryStart(context.Background(), 7, "leave_application", 1003); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("retry while unresolved error = %v", err)
	}
	env.resolver.assignees = map[string]uint64{"manager": 101, "hr": 202}
	retried, err := env.service.RetryStart(context.Background(), 7, "leave_application", 1003)
	if err != nil {
		t.Fatalf("RetryStart() error = %v", err)
	}
	if retried.Status != InstanceRunning {
		t.Fatalf("retried instance status = %q", retried.Status)
	}
	tasks, _ := env.store.PendingTasksForInstance(context.Background(), 7, retried.ID)
	if len(tasks) != 1 || tasks[0].NodeCode != "manager" {
		t.Fatalf("retry tasks = %+v", tasks)
	}
}

func TestWorkflowCancelStopsPendingTasks(t *testing.T) {
	env := newWorkflowEnv(t)
	instance, _ := env.start(t, 1004)
	if err := env.service.Cancel(context.Background(), 7, "leave_application", 1004, 5); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	final, _ := env.store.InstanceBySubject(context.Background(), 7, "leave_application", 1004)
	if final.Status != InstanceCancelled {
		t.Fatalf("instance status = %q", final.Status)
	}
	remaining, _ := env.store.PendingTasksForInstance(context.Background(), 7, instance.ID)
	if len(remaining) != 0 {
		t.Fatalf("pending tasks after cancel = %d", len(remaining))
	}
	if err := env.service.Cancel(context.Background(), 7, "leave_application", 1004, 5); err == nil {
		t.Fatal("Cancel() accepted an already finished instance")
	}
}

func TestWorkflowInstanceViewMasksNonParticipants(t *testing.T) {
	env := newWorkflowEnv(t)
	instance, _ := env.start(t, 1005)
	ctx := tenantContext(7, 5, 5)
	// The requester can read the instance.
	view, err := env.service.GetInstance(ctx, instance.ID, false)
	if err != nil {
		t.Fatalf("GetInstance() error = %v", err)
	}
	if view.InstanceID == "" || len(view.Nodes) != 1 {
		t.Fatalf("instance view = %+v", view)
	}
	// An unrelated member without permission cannot see it.
	otherCtx := tenantContext(7, 88, 89)
	if _, err := env.service.GetInstance(otherCtx, instance.ID, false); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		t.Fatalf("non-participant error = %v", err)
	}
}

func tenantContext(tenantID, userID, membershipID uint64) context.Context {
	return tenant.WithContext(context.Background(), tenant.Context{
		TenantID: tenantID, UserID: userID, MembershipID: membershipID,
	})
}

var _ = errors.Is

// TestConfigureWorkflowTemplatePublishesNewVersion 验证管理员配置节点负责人
// 与审批顺序会发布新版本(PRD 首版要求),且旧版本保持不变。
func TestConfigureWorkflowTemplatePublishesNewVersion(t *testing.T) {
	env := newWorkflowEnv(t)
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: 7, UserID: 1, MembershipID: 1})

	before, err := env.service.WorkflowTemplateDetail(ctx, "leave_application")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if before.VersionNo != 1 || len(before.Nodes) != 2 {
		t.Fatalf("before = %+v", before)
	}
	if before.Nodes[0].Code != "manager" {
		t.Fatalf("original order = %+v", before.Nodes)
	}

	// 调整:顺序改为「人事审批 → 直属上级」,并把人事节点改为指派到具体成员。
	configured, err := env.service.ConfigureWorkflowTemplate(ctx, "leave_application", []ConfigureTemplateNodeInput{
		{Code: "hr", Name: "人事审批", AssigneeType: AssigneeMembership, MembershipID: "mem_9", DueInHours: 12},
		{Code: "manager", Name: "直属上级审批", AssigneeType: AssigneeDirectManager, DueInHours: 12},
	})
	if err != nil {
		t.Fatalf("configure: %v", err)
	}
	if configured.VersionNo != 2 {
		t.Fatalf("version = %d, want 2(发布新版本)", configured.VersionNo)
	}
	if len(configured.Nodes) != 2 || configured.Nodes[0].Code != "hr" {
		t.Fatalf("configured order = %+v", configured.Nodes)
	}
	if configured.Nodes[0].AssigneeType != AssigneeMembership || configured.Nodes[0].MembershipID != "mem_9" {
		t.Fatalf("assignee not applied: %+v", configured.Nodes[0])
	}
	if configured.Nodes[0].DueInHours != 12 {
		t.Fatalf("dueInHours = %d", configured.Nodes[0].DueInHours)
	}

	// 模板解析应使用最新版本。
	template, err := env.service.TemplateForSubject(ctx, 7, "leave_application")
	if err != nil {
		t.Fatalf("template: %v", err)
	}
	if template.Nodes[0].Code != "hr" {
		t.Fatalf("resolved template order = %+v", template.Nodes)
	}
}

// TestConfigureWorkflowTemplateRejectsInvalidNodes 验证非法节点配置被拒绝。
func TestConfigureWorkflowTemplateRejectsInvalidNodes(t *testing.T) {
	env := newWorkflowEnv(t)
	ctx := tenant.WithContext(context.Background(), tenant.Context{TenantID: 7, UserID: 1, MembershipID: 1})
	// 权限节点缺少权限码。
	if _, err := env.service.ConfigureWorkflowTemplate(ctx, "leave_application", []ConfigureTemplateNodeInput{
		{Code: "hr", Name: "人事审批", AssigneeType: AssigneePermission},
	}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("error = %v, want VALIDATION_FAILED", err)
	}
	// 空节点列表。
	if _, err := env.service.ConfigureWorkflowTemplate(ctx, "leave_application", nil); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty nodes error = %v", err)
	}
}

func TestWorkflowMissingTemplateResumesSameInstance(t *testing.T) {
	env := newWorkflowEnv(t)
	ctx := context.Background()
	const subjectID = 1010
	// An unpublished version represents a definition with no usable template.
	versionQuery := env.store.db.Model(&Version{}).Where("tenant_id = ? AND id = ?", 7, env.version)
	if err := versionQuery.Update("published_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	blocked, created := env.start(t, subjectID)
	if !created || blocked.Status != InstanceBlocked || blocked.WorkflowVersionID != nil {
		t.Fatalf("missing template instance = %+v, created = %v", blocked, created)
	}
	if _, err := env.service.RetryStart(ctx, 7, SubjectLeaveApplication, subjectID); !apperr.Is(err, "WORKFLOW_TEMPLATE_MISSING") {
		t.Fatalf("retry with missing template error = %v", err)
	}
	if err := versionQuery.Update("published_at", time.Now().UTC()).Error; err != nil {
		t.Fatal(err)
	}
	env.resolver.assignees = nil
	if _, err := env.service.RetryStart(ctx, 7, SubjectLeaveApplication, subjectID); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("retry without assignees error = %v", err)
	}
	env.resolver.assignees = map[string]uint64{"manager": 101, "hr": 202}
	retried, err := env.service.RetryStart(ctx, 7, SubjectLeaveApplication, subjectID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.ID != blocked.ID || retried.Version != blocked.Version+1 || retried.Status != InstanceRunning ||
		retried.WorkflowVersionID == nil || *retried.WorkflowVersionID != env.version {
		t.Fatalf("retried instance = %+v; blocked instance = %+v", retried, blocked)
	}
	tasks, err := env.store.PendingTasksForInstance(ctx, 7, blocked.ID)
	if err != nil || len(tasks) != 1 || tasks[0].NodeCode != "manager" {
		t.Fatalf("retry tasks = %+v, error = %v", tasks, err)
	}
	var actions []Action
	if err := env.store.db.Where("tenant_id = ? AND workflow_instance_id = ?", 7, blocked.ID).
		Order("id").Find(&actions).Error; err != nil || len(actions) != 2 ||
		actions[0].ActionCode != ActionBlocked || actions[1].ActionCode != ActionStart {
		t.Fatalf("instance actions = %+v, error = %v", actions, err)
	}
}
