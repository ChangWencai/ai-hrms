package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

// AssigneeResolver resolves the fixed assignee membership of every node at
// instance start. Resolution failures surface as a blocked instance.
type AssigneeResolver interface {
	ResolveAssignees(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64, nodes []NodeDefinition, requesterMembershipID uint64) (map[string]uint64, error)
}

// Reason codes returned by resolvers for blocked starts.
const (
	ReasonSubjectMissing      = "SUBJECT_NOT_FOUND"
	ReasonNoDirectManager     = "NO_DIRECT_MANAGER"
	ReasonNoQualifiedApprover = "NO_QUALIFIED_APPROVER"
	ReasonTemplateMissing     = "TEMPLATE_MISSING"
)

// Options configures the workflow engine.
type Options struct {
	Store     *Store
	Cipher    *secrets.Cipher
	Outbox    *outbox.Writer
	Audit     *audit.Store
	Resolver  AssigneeResolver
	Checker   AssigneeChecker
	Directory Directory
	Log       *slog.Logger
}

// AssigneeChecker verifies a membership is active in the tenant.
type AssigneeChecker interface {
	IsActiveMember(ctx context.Context, tenantID, membershipID uint64) (bool, error)
}

// Directory resolves display names for query projections.
type Directory interface {
	MembershipDisplayNameInTenant(ctx context.Context, tenantID, membershipID uint64) (string, error)
}

// Service is the workflow engine and query surface.
type Service struct {
	store          *Store
	cipher         *secrets.Cipher
	outbox         *outbox.Writer
	audit          *audit.Store
	resolver       AssigneeResolver
	offerApprovers OfferApproverDirectory
	checker        AssigneeChecker
	directory      Directory
	log            *slog.Logger
	now            func() time.Time
}

// NewService builds the workflow service.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("workflow store is required")
	case options.Cipher == nil:
		return nil, errors.New("workflow cipher is required")
	case options.Outbox == nil:
		return nil, errors.New("workflow outbox writer is required")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:     options.Store,
		cipher:    options.Cipher,
		outbox:    options.Outbox,
		audit:     options.Audit,
		resolver:  options.Resolver,
		checker:   options.Checker,
		directory: options.Directory,
		log:       logger,
		now:       time.Now,
	}, nil
}

// Store exposes the workflow store.
func (s *Service) Store() *Store { return s.store }

// SetResolver wires the assignee resolver after both domains are constructed.
func (s *Service) SetResolver(resolver AssigneeResolver) {
	s.resolver = resolver
}

// SetDirectory wires display-name resolution used by query projections.
func (s *Service) SetDirectory(directory Directory) {
	s.directory = directory
}

// StartRequest describes a business subject to start approval for.
type StartRequest struct {
	TenantID              uint64
	SubjectType           string
	SubjectID             uint64
	RequesterMembershipID uint64
	Variables             map[string]any
	CorrelationID         types.UUID
}

type instanceVariables struct {
	SubjectType           string            `json:"subjectType"`
	SubjectID             uint64            `json:"subjectId"`
	RequesterMembershipID uint64            `json:"requesterMembershipId"`
	Nodes                 []NodeDefinition  `json:"nodes"`
	Assignees             map[string]uint64 `json:"assignees"`
	Extra                 map[string]any    `json:"extra,omitempty"`
	BlockedReason         string            `json:"blockedReason,omitempty"`
}

// Start starts an approval instance idempotently for a business subject.
// It returns the instance and whether a new instance was created.
func (s *Service) Start(ctx context.Context, request StartRequest) (Instance, bool, error) {
	if request.TenantID == 0 || request.SubjectType == "" || request.SubjectID == 0 {
		return Instance{}, false, errors.New("workflow start request is incomplete")
	}
	if existing, err := s.store.InstanceBySubject(ctx, request.TenantID, request.SubjectType, request.SubjectID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return existing, false, err
	}
	plan, prepareErr := s.prepareStart(ctx, request)
	var instance Instance
	var created bool
	err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		instance, created, err = s.startPrepared(ctx, tx, request, plan, prepareErr)
		return err
	})
	if err != nil {
		return Instance{}, false, err
	}
	return instance, created, nil
}

type startPlan struct {
	versionID uint64
	variables instanceVariables
}

// prepareStart reads the template and resolves assignees before opening the
// write transaction. The resolver uses other domains' read interfaces and may
// need the same database pool, including on a single-connection SQLite store.
func (s *Service) prepareStart(ctx context.Context, request StartRequest) (startPlan, error) {
	plan := startPlan{variables: instanceVariables{
		SubjectType:           request.SubjectType,
		SubjectID:             request.SubjectID,
		RequesterMembershipID: request.RequesterMembershipID,
		Extra:                 request.Variables,
	}}
	version, template, err := s.startTemplate(ctx, request.TenantID, request.SubjectType)
	if apperr.Is(err, "WORKFLOW_TEMPLATE_MISSING") {
		plan.variables.BlockedReason = ReasonTemplateMissing
		return plan, nil
	}
	if err != nil {
		return startPlan{}, err
	}
	plan.versionID = version.ID
	plan.variables.Nodes = template.Nodes
	plan.variables.Assignees, err = s.resolveStartAssignees(ctx, plan.variables, request.TenantID)
	if err != nil {
		return startPlan{}, err
	}
	for _, node := range template.Nodes {
		if plan.variables.Assignees[node.Code] == 0 {
			plan.variables.BlockedReason = ReasonNoQualifiedApprover
			break
		}
	}
	return plan, nil
}

func (s *Service) startTemplate(ctx context.Context, tenantID uint64, subjectType string) (Version, TemplateDefinition, error) {
	definition, err := s.store.DefinitionByCode(ctx, tenantID, subjectType)
	if apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return Version{}, TemplateDefinition{}, missingTemplate()
	}
	if err != nil {
		return Version{}, TemplateDefinition{}, err
	}
	version, err := s.store.LatestPublishedVersion(ctx, tenantID, definition.ID)
	if err != nil {
		return Version{}, TemplateDefinition{}, err
	}
	var template TemplateDefinition
	if err := json.Unmarshal(version.DefinitionJSON, &template); err != nil {
		return Version{}, TemplateDefinition{}, errors.New("workflow version definition is malformed")
	}
	return version, template, template.Validate()
}

func (s *Service) resolveStartAssignees(ctx context.Context, variables instanceVariables, tenantID uint64) (map[string]uint64, error) {
	if variables.SubjectType == SubjectOffer {
		return s.resolveOfferAssignees(ctx, tenantID, variables.Nodes, variables.RequesterMembershipID)
	}
	if s.resolver == nil {
		return nil, nil
	}
	return s.resolver.ResolveAssignees(ctx, tenantID, variables.SubjectType, variables.SubjectID, variables.Nodes, variables.RequesterMembershipID)
}

func (s *Service) startPrepared(ctx context.Context, tx *gorm.DB, request StartRequest, plan startPlan, prepareErr error) (Instance, bool, error) {
	if existing, err := s.store.instanceBySubject(tx, request.TenantID, request.SubjectType, request.SubjectID); !apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return existing, false, err
	}
	if prepareErr != nil {
		return Instance{}, false, prepareErr
	}
	variables := plan.variables
	encrypted, err := s.cipher.Encrypt(mustJSON(variables))
	if err != nil {
		return Instance{}, false, errors.New("could not encrypt workflow variables")
	}
	instanceID, err := s.store.NewID()
	if err != nil {
		return Instance{}, false, err
	}
	now := s.now().UTC()
	instance := Instance{
		TenantID: request.TenantID,
		ID:       instanceID,

		SubjectType:         request.SubjectType,
		SubjectID:           request.SubjectID,
		Status:              InstanceRunning,
		VariablesCiphertext: encrypted,
		Version:             1,
		StartedAt:           now,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if plan.versionID != 0 {
		instance.WorkflowVersionID = &plan.versionID
	}
	if request.RequesterMembershipID != 0 {
		requester := request.RequesterMembershipID
		instance.StartedByMembershipID = &requester
	}
	if variables.BlockedReason != "" {
		instance.Status = InstanceBlocked
		instance.CompletedAt = &now
	} else {
		instance.CurrentNodeCode = &variables.Nodes[0].Code
	}
	if err := s.store.CreateInstance(tx, instance); err != nil {
		return Instance{}, false, err
	}
	if plan.versionID != 0 {
		if err := s.appendAction(tx, request.TenantID, instance, nil, ActionStart, 0, map[string]any{
			"subjectType": request.SubjectType,
			"subjectId":   request.SubjectID,
			"status":      instance.Status,
		}); err != nil {
			return Instance{}, false, err
		}
	}
	if variables.BlockedReason != "" {
		if err := s.appendAction(tx, request.TenantID, instance, nil, ActionBlocked, 0, map[string]any{"reasonCode": variables.BlockedReason}); err != nil {
			return Instance{}, false, err
		}
		return instance, true, s.emitInstanceBlocked(tx, instance, variables.BlockedReason)
	}
	if err := s.emitInstanceStarted(tx, instance, plan.versionID); err != nil {
		return Instance{}, false, err
	}
	return instance, true, s.createNodeTask(ctx, tx, instance, variables.Nodes[0], variables.Assignees[variables.Nodes[0].Code], now)
}

// ActRequest is a decision on a pending task.
type ActRequest struct {
	TenantID                uint64
	TaskID                  uint64
	ActorMembershipID       uint64
	Action                  string
	Comment                 string
	ExpectedTaskVersion     uint64
	ExpectedInstanceVersion uint64
}

// Act approves or rejects a task and advances or terminates the instance.
func (s *Service) Act(ctx context.Context, request ActRequest) (Task, error) {
	if request.Action != ActionApprove && request.Action != ActionReject {
		return Task{}, apperr.Validation(apperr.FieldError{Field: "action", Code: "INVALID_ACTION", Message: "动作仅支持 approve 或 reject。"})
	}
	if request.Action == ActionReject && len([]rune(request.Comment)) < 1 {
		return Task{}, apperr.Validation(apperr.FieldError{Field: "comment", Code: "REQUIRED", Message: "驳回必须填写理由。"})
	}
	var decided Task
	err := s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		task, lockErr := s.store.LockTask(tx, request.TenantID, request.TaskID)
		if lockErr != nil {
			return lockErr
		}
		if request.ExpectedTaskVersion != 0 && task.Version != request.ExpectedTaskVersion {
			return apperr.VersionConflict
		}
		if task.Status != TaskPending {
			return apperr.InvalidState.WithDetail("该待办已处理。")
		}
		if task.AssigneeMembershipID == nil || *task.AssigneeMembershipID != request.ActorMembershipID {
			return apperr.PermissionDenied.WithDetail("只有当前受派人可以处理该待办。")
		}
		instance, lockErr := s.store.LockInstance(tx, request.TenantID, task.WorkflowInstanceID)
		if lockErr != nil {
			return lockErr
		}
		if instance.SubjectType == SubjectOffer && (instance.StartedByMembershipID == nil || *instance.StartedByMembershipID == request.ActorMembershipID) {
			return apperr.PermissionDenied.WithDetail("不能处理自己提交的 Offer 审批。")
		}
		if request.ExpectedInstanceVersion != 0 && instance.Version != request.ExpectedInstanceVersion {
			return apperr.VersionConflict
		}
		if instance.Status != InstanceRunning {
			return apperr.InvalidState.WithDetail("流程已结束，不能继续处理。")
		}
		if s.checker != nil {
			active, checkErr := s.checker.IsActiveMember(ctx, request.TenantID, request.ActorMembershipID)
			if checkErr != nil {
				return checkErr
			}
			if !active {
				return apperr.PermissionDenied.WithDetail("成员关系已失效。")
			}
		}
		now := s.now().UTC()
		commentCiphertext, encryptErr := s.cipher.EncryptString(request.Comment)
		if encryptErr != nil {
			return errors.New("could not encrypt decision comment")
		}
		taskStatus := TaskApproved
		if request.Action == ActionReject {
			taskStatus = TaskRejected
		}
		if err := s.store.UpdateTask(tx, request.TenantID, task.ID, task.Version, map[string]any{
			"status":       taskStatus,
			"completed_at": now,
		}); err != nil {
			return err
		}
		if err := s.appendActionWithComment(tx, request.TenantID, instance, &task.ID, request.Action, request.ActorMembershipID, map[string]any{
			"taskStatus": taskStatus,
		}, commentCiphertext); err != nil {
			return err
		}
		decided = task
		decided.Status = taskStatus
		decided.CompletedAt = &now
		decided.Version = task.Version + 1

		if request.Action == ActionReject {
			if err := s.store.UpdateInstance(tx, request.TenantID, instance.ID, instance.Version, map[string]any{
				"status":       InstanceRejected,
				"completed_at": now,
			}); err != nil {
				return err
			}
			if err := s.store.CancelPendingTasks(tx, request.TenantID, instance.ID, now); err != nil {
				return err
			}
			if err := s.emitTaskCompleted(tx, instance, decided, "reject", InstanceRejected, now); err != nil {
				return err
			}
			return s.emitInstanceRejected(tx, instance, now)
		}

		nodeIndex := s.currentNodeIndex(ctx, instance, task.NodeCode)
		var parsed instanceVariables
		if err := s.decryptVariables(instance, &parsed); err != nil {
			return err
		}
		nextIndex := nodeIndex + 1
		if nextIndex >= len(parsed.Nodes) {
			if err := s.store.UpdateInstance(tx, request.TenantID, instance.ID, instance.Version, map[string]any{
				"status":            InstanceCompleted,
				"completed_at":      now,
				"current_node_code": nil,
			}); err != nil {
				return err
			}
			if err := s.emitTaskCompleted(tx, instance, decided, "approve", InstanceCompleted, now); err != nil {
				return err
			}
			return s.emitInstanceCompleted(tx, instance, now)
		}
		nextNode := parsed.Nodes[nextIndex]
		nextAssignee := parsed.Assignees[nextNode.Code]
		if nextAssignee == 0 {
			// The next node has no qualified assignee: block rather than skip.
			if err := s.store.UpdateInstance(tx, request.TenantID, instance.ID, instance.Version, map[string]any{
				"status":            InstanceBlocked,
				"current_node_code": nextNode.Code,
			}); err != nil {
				return err
			}
			if err := s.store.CancelPendingTasks(tx, request.TenantID, instance.ID, now); err != nil {
				return err
			}
			if err := s.appendAction(tx, request.TenantID, instance, nil, ActionBlocked, 0, map[string]any{"reasonCode": ReasonNoQualifiedApprover}); err != nil {
				return err
			}
			if err := s.emitTaskCompleted(tx, instance, decided, "approve", InstanceBlocked, now); err != nil {
				return err
			}
			return s.emitInstanceBlocked(tx, instance, ReasonNoQualifiedApprover)
		}
		currentNode := nextNode.Code
		if err := s.store.UpdateInstance(tx, request.TenantID, instance.ID, instance.Version, map[string]any{
			"status":            InstanceRunning,
			"current_node_code": currentNode,
		}); err != nil {
			return err
		}
		if err := s.createNodeTask(ctx, tx, instance, nextNode, nextAssignee, now); err != nil {
			return err
		}
		return s.emitTaskCompleted(tx, instance, decided, "approve", InstanceRunning, now)
	})
	if err != nil {
		if appError, ok := apperr.As(err); ok {
			return Task{}, appError
		}
		return Task{}, err
	}
	return decided, nil
}

func (s *Service) currentNodeIndex(ctx context.Context, instance Instance, nodeCode string) int {
	var parsed instanceVariables
	if err := s.decryptVariables(instance, &parsed); err != nil {
		return 0
	}
	for index, node := range parsed.Nodes {
		if node.Code == nodeCode {
			return index
		}
	}
	return 0
}

func (s *Service) decryptVariables(instance Instance, target *instanceVariables) error {
	plain, err := s.cipher.Decrypt(instance.VariablesCiphertext)
	if err != nil {
		return errors.New("could not decrypt workflow variables")
	}
	return json.Unmarshal(plain, target)
}

// Cancel cancels a running instance for a withdrawn business subject.
func (s *Service) Cancel(ctx context.Context, tenantID uint64, subjectType string, subjectID, actorMembershipID uint64) error {
	instance, err := s.store.InstanceBySubject(ctx, tenantID, subjectType, subjectID)
	if err != nil {
		return err
	}
	if instance.Status != InstanceRunning && instance.Status != InstanceBlocked {
		return apperr.InvalidState.WithDetail("流程已结束，不能撤回。")
	}
	now := s.now().UTC()
	return s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, lockErr := s.store.LockInstance(tx, tenantID, instance.ID)
		if lockErr != nil {
			return lockErr
		}
		if err := s.store.UpdateInstance(tx, tenantID, locked.ID, locked.Version, map[string]any{
			"status":       InstanceCancelled,
			"completed_at": now,
		}); err != nil {
			return err
		}
		if err := s.store.CancelPendingTasks(tx, tenantID, locked.ID, now); err != nil {
			return err
		}
		if err := s.appendAction(tx, tenantID, locked, nil, ActionCancel, actorMembershipID, nil); err != nil {
			return err
		}
		return s.emitInstanceCancelled(tx, locked, now)
	})
}

// RetryStart retries a blocked instance using the stored variables.
func (s *Service) RetryStart(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (Instance, error) {
	instance, err := s.store.InstanceBySubject(ctx, tenantID, subjectType, subjectID)
	if err != nil {
		return Instance{}, err
	}
	if instance.Status != InstanceBlocked {
		return Instance{}, apperr.InvalidState.WithDetail("只有阻塞的流程可以重试启动。")
	}
	var variables instanceVariables
	if err := s.decryptVariables(instance, &variables); err != nil {
		return Instance{}, err
	}
	versionID := instance.WorkflowVersionID
	// Older embedded databases stored zero for a missing template.
	if versionID == nil || *versionID == 0 {
		version, template, templateErr := s.startTemplate(ctx, tenantID, subjectType)
		if templateErr != nil {
			return Instance{}, templateErr
		}
		versionID = &version.ID
		variables.Nodes = template.Nodes
	}
	if subjectType != SubjectOffer && s.resolver == nil {
		return Instance{}, apperr.DependencyUnavailable
	}
	var pendingNodes []NodeDefinition
	for _, node := range variables.Nodes {
		if instance.CurrentNodeCode == nil || node.Code == *instance.CurrentNodeCode || len(pendingNodes) > 0 {
			pendingNodes = append(pendingNodes, node)
		}
	}
	if len(pendingNodes) == 0 {
		return Instance{}, apperr.InvalidState.WithDetail("找不到待恢复的审批节点。")
	}
	resolution := variables
	resolution.Nodes = pendingNodes
	assignees, err := s.resolveStartAssignees(ctx, resolution, tenantID)
	if err != nil {
		return Instance{}, err
	}
	if variables.Assignees == nil {
		variables.Assignees = make(map[string]uint64)
	}
	for _, node := range pendingNodes {
		if instance.CurrentNodeCode == nil || variables.Assignees[node.Code] == 0 {
			variables.Assignees[node.Code] = assignees[node.Code]
		}
		if variables.Assignees[node.Code] == 0 {
			return Instance{}, apperr.InvalidState.WithDetail("审批人仍未配置齐全，无法重试启动。")
		}
	}
	variables.BlockedReason = ""
	encrypted, err := s.cipher.Encrypt(mustJSON(variables))
	if err != nil {
		return Instance{}, apperr.Internal
	}
	now := s.now().UTC()
	var updated Instance
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, lockErr := s.store.LockInstance(tx, tenantID, instance.ID)
		if lockErr != nil {
			return lockErr
		}
		if locked.Status != InstanceBlocked || locked.Version != instance.Version {
			return apperr.VersionConflict
		}
		currentNode := pendingNodes[0].Code
		if err := s.store.UpdateInstance(tx, tenantID, locked.ID, locked.Version, map[string]any{
			"workflow_version_id":  *versionID,
			"status":               InstanceRunning,
			"current_node_code":    currentNode,
			"variables_ciphertext": encrypted,
			"completed_at":         nil,
		}); err != nil {
			return err
		}
		if err := s.appendAction(tx, tenantID, locked, nil, ActionStart, 0, map[string]any{"retried": true}); err != nil {
			return err
		}
		locked.WorkflowVersionID = versionID
		locked.Status = InstanceRunning
		locked.CurrentNodeCode = &currentNode
		locked.VariablesCiphertext = encrypted
		locked.CompletedAt = nil
		locked.Version++
		if err := s.emitInstanceStarted(tx, locked, *versionID); err != nil {
			return err
		}
		updated = locked
		return s.createNodeTask(ctx, tx, locked, pendingNodes[0], variables.Assignees[currentNode], now)
	})
	if err != nil {
		return Instance{}, apperr.From(err)
	}
	return updated, nil
}

func (s *Service) createNodeTask(ctx context.Context, tx *gorm.DB, instance Instance, node NodeDefinition, assigneeID uint64, now time.Time) error {
	taskID, err := s.store.NewID()
	if err != nil {
		return err
	}
	task := Task{
		TenantID:             instance.TenantID,
		ID:                   taskID,
		WorkflowInstanceID:   instance.ID,
		NodeCode:             node.Code,
		TaskType:             "approval",
		AssigneeMembershipID: &assigneeID,
		Status:               TaskPending,
		Version:              1,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if node.DueInHours > 0 {
		dueAt := now.Add(time.Duration(node.DueInHours) * time.Hour)
		task.DueAt = &dueAt
	}
	if err := s.store.CreateTask(tx, task); err != nil {
		return err
	}
	return s.emitTaskAssigned(tx, instance, task, now)
}

func (s *Service) appendAction(tx *gorm.DB, tenantID uint64, instance Instance, taskID *uint64, actionCode string, actorMembershipID uint64, payload map[string]any) error {
	return s.appendActionWithComment(tx, tenantID, instance, taskID, actionCode, actorMembershipID, payload, nil)
}

func (s *Service) appendActionWithComment(tx *gorm.DB, tenantID uint64, instance Instance, taskID *uint64, actionCode string, actorMembershipID uint64, payload map[string]any, commentCiphertext []byte) error {
	actionID, err := s.store.NewID()
	if err != nil {
		return err
	}
	action := Action{
		TenantID:           tenantID,
		ID:                 actionID,
		WorkflowInstanceID: instance.ID,
		WorkflowTaskID:     taskID,
		ActionCode:         actionCode,
		ActedAt:            s.now().UTC(),
	}
	if actorMembershipID != 0 {
		actor := actorMembershipID
		action.ActorMembershipID = &actor
	}
	if payload != nil {
		action.PayloadJSON = mustJSON(payload)
	}
	if len(commentCiphertext) > 0 {
		action.CommentCiphertext = commentCiphertext
	}
	return s.store.CreateAction(tx, action)
}

// HandleSubmitted is the broker consumer for business submission events.
func (s *Service) HandleSubmitted(ctx context.Context, tenantID uint64, subjectType string, subjectID, requesterMembershipID uint64, variables map[string]any) error {
	_, _, err := s.Start(ctx, StartRequest{
		TenantID:              tenantID,
		SubjectType:           subjectType,
		SubjectID:             subjectID,
		RequesterMembershipID: requesterMembershipID,
		Variables:             variables,
	})
	return err
}

func mustJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

func tenantFromContext(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

var _ = fmt.Sprintf
