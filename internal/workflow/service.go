package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// SummaryField is a labelled value shown in list rows.
type SummaryField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// TaskView is the public representation of a workflow task.
type TaskView struct {
	TaskID         string         `json:"taskId"`
	InstanceID     string         `json:"instanceId"`
	NodeCode       string         `json:"nodeCode"`
	NodeName       string         `json:"nodeName"`
	Status         string         `json:"status"`
	SubjectType    string         `json:"subjectType"`
	SubjectID      string         `json:"subjectId"`
	SubjectTitle   string         `json:"subjectTitle"`
	ApplicantName  string         `json:"applicantName"`
	DueAt          *time.Time     `json:"dueAt,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	CompletedAt    *time.Time     `json:"completedAt,omitempty"`
	Version        uint64         `json:"version"`
	AllowedActions []string       `json:"allowedActions"`
	SummaryFields  []SummaryField `json:"summaryFields"`
}

// NodeView is one step of the instance timeline.
type NodeView struct {
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	State        string     `json:"state"`
	AssigneeID   string     `json:"assigneeMembershipId,omitempty"`
	AssigneeName *string    `json:"assigneeName"`
	DecidedAt    *time.Time `json:"decidedAt,omitempty"`
	Comment      string     `json:"comment,omitempty"`
	DueAt        *time.Time `json:"dueAt,omitempty"`
}

// InstanceView is the public representation of a workflow instance.
type InstanceView struct {
	InstanceID      string         `json:"instanceId"`
	SubjectType     string         `json:"subjectType"`
	SubjectID       string         `json:"subjectId"`
	SubjectTitle    string         `json:"subjectTitle"`
	ApplicantName   string         `json:"applicantName"`
	Status          string         `json:"status"`
	CurrentNode     string         `json:"currentNodeCode,omitempty"`
	CurrentNodeName string         `json:"currentNodeName,omitempty"`
	Version         uint64         `json:"version"`
	StartedAt       time.Time      `json:"startedAt"`
	CompletedAt     *time.Time     `json:"completedAt,omitempty"`
	Nodes           []NodeView     `json:"nodes"`
	AllowedActions  []string       `json:"allowedActions"`
	SummaryFields   []SummaryField `json:"summaryFields"`
}

// ListTasks returns the current member's assigned tasks.
func (s *Service) ListTasks(ctx context.Context, status string, limit int) ([]TaskView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := s.store.PendingTasksForAssignee(ctx, actor.TenantID, actor.MembershipID, status, limit)
	if err != nil {
		return nil, err
	}
	result := make([]TaskView, 0, len(tasks))
	for _, task := range tasks {
		instance, instanceErr := s.store.InstanceByID(ctx, actor.TenantID, task.WorkflowInstanceID)
		if instanceErr != nil {
			continue
		}
		allowed := []string{}
		if task.Status == TaskPending && task.AssigneeMembershipID != nil && *task.AssigneeMembershipID == actor.MembershipID {
			allowed = []string{ActionApprove, ActionReject}
		}
		nodeName, applicantName, subjectTitle, summary := s.projection(ctx, actor.TenantID, instance, task.NodeCode)
		result = append(result, TaskView{
			TaskID:         ids.Encode(ids.WorkflowTask, task.ID),
			InstanceID:     ids.Encode(ids.WorkflowInst, task.WorkflowInstanceID),
			NodeCode:       task.NodeCode,
			NodeName:       nodeName,
			Status:         task.Status,
			SubjectType:    instance.SubjectType,
			SubjectID:      ids.Encode(ids.Reference, instance.SubjectID),
			SubjectTitle:   subjectTitle,
			ApplicantName:  applicantName,
			DueAt:          task.DueAt,
			CreatedAt:      task.CreatedAt,
			CompletedAt:    task.CompletedAt,
			Version:        task.Version,
			AllowedActions: allowed,
			SummaryFields:  summary,
		})
	}
	return result, nil
}

// GetInstance returns the instance timeline when the caller may read it.
func (s *Service) GetInstance(ctx context.Context, instanceID uint64, canReadAll bool) (InstanceView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return InstanceView{}, err
	}
	instance, err := s.store.InstanceByID(ctx, actor.TenantID, instanceID)
	if err != nil {
		return InstanceView{}, err
	}
	if !canReadAll && !s.isParticipant(ctx, instance, actor.MembershipID) {
		return InstanceView{}, apperr.NotFound
	}
	tasks, err := s.store.TasksForInstance(ctx, actor.TenantID, instance.ID)
	if err != nil {
		return InstanceView{}, err
	}
	actions, err := s.store.ActionsForInstance(ctx, actor.TenantID, instance.ID)
	if err != nil {
		return InstanceView{}, err
	}
	comments := map[uint64]string{}
	for _, action := range actions {
		if action.WorkflowTaskID != nil && len(action.CommentCiphertext) > 0 {
			if plain, decryptErr := s.cipher.DecryptString(action.CommentCiphertext); decryptErr == nil {
				comments[*action.WorkflowTaskID] = plain
			}
		}
	}
	var variables instanceVariables
	if err := s.decryptVariables(instance, &variables); err != nil {
		return InstanceView{}, apperr.Internal.WithDetail("流程快照不可读。")
	}
	nodeNames := map[string]string{}
	for _, node := range variables.Nodes {
		nodeNames[node.Code] = node.Name
	}
	nodes := make([]NodeView, 0, len(tasks))
	allowed := []string{}
	for _, task := range tasks {
		state := "waiting"
		switch task.Status {
		case TaskPending:
			state = "pending"
			if task.AssigneeMembershipID != nil && *task.AssigneeMembershipID == actor.MembershipID {
				allowed = []string{ActionApprove, ActionReject}
			}
		case TaskApproved:
			state = "approved"
		case TaskRejected:
			state = "rejected"
		case TaskCancelled:
			state = "cancelled"
		}
		node := NodeView{
			Code:      task.NodeCode,
			Name:      nodeNames[task.NodeCode],
			State:     state,
			DecidedAt: task.CompletedAt,
			Comment:   comments[task.ID],
			DueAt:     task.DueAt,
		}
		if node.Name == "" {
			node.Name = task.NodeCode
		}
		if task.AssigneeMembershipID != nil {
			node.AssigneeID = ids.Encode(ids.Membership, *task.AssigneeMembershipID)
			node.AssigneeName = s.displayName(ctx, actor.TenantID, *task.AssigneeMembershipID)
		}
		nodes = append(nodes, node)
	}
	currentNode := ""
	currentNodeName := ""
	if instance.CurrentNodeCode != nil {
		currentNode = *instance.CurrentNodeCode
		currentNodeName = nodeNames[currentNode]
		if currentNodeName == "" {
			currentNodeName = currentNode
		}
	}
	applicantName, subjectTitle, summary := s.instanceProjection(ctx, actor.TenantID, instance)
	return InstanceView{
		InstanceID:      ids.Encode(ids.WorkflowInst, instance.ID),
		SubjectType:     instance.SubjectType,
		SubjectID:       ids.Encode(ids.Reference, instance.SubjectID),
		SubjectTitle:    subjectTitle,
		ApplicantName:   applicantName,
		Status:          instance.Status,
		CurrentNode:     currentNode,
		CurrentNodeName: currentNodeName,
		Version:         instance.Version,
		StartedAt:       instance.StartedAt,
		CompletedAt:     instance.CompletedAt,
		Nodes:           nodes,
		AllowedActions:  allowed,
		SummaryFields:   summary,
	}, nil
}

func (s *Service) projection(ctx context.Context, tenantID uint64, instance Instance, nodeCode string) (nodeName, applicantName, subjectTitle string, summary []SummaryField) {
	var variables instanceVariables
	if err := s.decryptVariables(instance, &variables); err != nil {
		// 解密失败时降级为用节点编码展示,但必须留下日志:这通常意味着密钥轮换或密文损坏。
		s.log.Warn("could not decrypt workflow variables for projection", "instanceId", instance.ID, "error", err)
	} else {
		for _, node := range variables.Nodes {
			if node.Code == nodeCode {
				nodeName = node.Name
				break
			}
		}
	}
	nodeName = firstNonEmpty(nodeName, nodeCode)
	applicantName, subjectTitle, summary = s.instanceProjection(ctx, tenantID, instance)
	return nodeName, applicantName, subjectTitle, summary
}

func (s *Service) instanceProjection(ctx context.Context, tenantID uint64, instance Instance) (applicantName, subjectTitle string, summary []SummaryField) {
	var variables instanceVariables
	if err := s.decryptVariables(instance, &variables); err == nil && variables.RequesterMembershipID != 0 {
		if name := s.displayName(ctx, tenantID, variables.RequesterMembershipID); name != nil {
			applicantName = *name
		}
	}
	subjectTitle = subjectTypeLabel(instance.SubjectType) + " " + ids.Encode("", instance.SubjectID)
	summary = []SummaryField{{Label: "业务类型", Value: subjectTypeLabel(instance.SubjectType)}}
	if instance.CurrentNodeCode != nil {
		summary = append(summary, SummaryField{Label: "当前节点", Value: *instance.CurrentNodeCode})
	}
	return applicantName, subjectTitle, summary
}

func (s *Service) displayName(ctx context.Context, tenantID, membershipID uint64) *string {
	if s.directory == nil || membershipID == 0 {
		return nil
	}
	name, err := s.directory.MembershipDisplayNameInTenant(ctx, tenantID, membershipID)
	if err != nil || name == "" {
		return nil
	}
	return &name
}

func subjectTypeLabel(subjectType string) string {
	switch subjectType {
	case SubjectOffer:
		return "Offer"
	case SubjectLeaveApplication:
		return "请假申请"
	case SubjectOnboardingCase:
		return "入职办理"
	case SubjectProbationReview:
		return "转正评价"
	case SubjectOffboardingCase:
		return "离职办理"
	case SubjectJobRequisition:
		return "招聘需求"
	case SubjectOvertimeApplication:
		return "加班申请"
	case SubjectBusinessTripApplication:
		return "出差申请"
	case SubjectAttendanceAdjustment:
		return "补卡申请"
	default:
		return subjectType
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (s *Service) isParticipant(ctx context.Context, instance Instance, membershipID uint64) bool {
	if instance.StartedByMembershipID != nil && *instance.StartedByMembershipID == membershipID {
		return true
	}
	tasks, err := s.store.TasksForInstance(ctx, instance.TenantID, instance.ID)
	if err != nil {
		return false
	}
	for _, task := range tasks {
		if task.AssigneeMembershipID != nil && *task.AssigneeMembershipID == membershipID {
			return true
		}
	}
	return false
}

// InstanceRef reports the latest instance of a business subject.
func (s *Service) InstanceRef(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (Instance, bool) {
	return s.StatusForSubject(ctx, tenantID, subjectType, subjectID)
}

// StatusForSubject reports the instance status for a business subject.
func (s *Service) StatusForSubject(ctx context.Context, tenantID uint64, subjectType string, subjectID uint64) (Instance, bool) {
	instance, err := s.store.InstanceBySubject(ctx, tenantID, subjectType, subjectID)
	if err != nil {
		return Instance{}, false
	}
	return instance, true
}

// AttachWorkflowReference stores the instance reference on a domain record. The
// domain performs the write; this helper only resolves the instance id.
func (s *Service) TemplateForSubject(ctx context.Context, tenantID uint64, subjectType string) (TemplateDefinition, error) {
	definition, err := s.store.DefinitionByCode(ctx, tenantID, subjectType)
	if err != nil {
		return TemplateDefinition{}, err
	}
	version, err := s.store.LatestPublishedVersion(ctx, tenantID, definition.ID)
	if err != nil {
		return TemplateDefinition{}, err
	}
	var template TemplateDefinition
	if err := json.Unmarshal(version.DefinitionJSON, &template); err != nil {
		return TemplateDefinition{}, errors.New("workflow version definition is malformed")
	}
	return template, nil
}

// RecordRecoveryAudit records an administrative recovery action.
func (s *Service) RecordRecoveryAudit(ctx context.Context, tenantID uint64, actorMembershipID uint64, subjectType string, subjectID uint64) {
	if s.audit == nil {
		return
	}
	actor := tenant.Context{TenantID: tenantID, UserID: 0, MembershipID: actorMembershipID, PolicyVersion: ""}
	auditCtx := tenant.WithContext(context.WithoutCancel(ctx), actor)
	if err := s.audit.Execute(auditCtx, audit.Event{ActionCode: "workflow.start.recover", ResourceType: subjectType, ResourceID: subjectID}, func(*gorm.DB) error {
		return nil
	}); err != nil {
		// 恢复动作本身已完成,审计失败只告警,避免掩盖已生效的业务修复。
		s.log.Warn("could not record recovery audit",
			"subjectType", subjectType, "subjectId", subjectID, "error", err.Error())
	}
}

// ActionView is one append-only workflow action, exposed for traceability.
type ActionView struct {
	ActionID        string    `json:"actionId"`
	ActionCode      string    `json:"actionCode"`
	ActionLabel     string    `json:"actionLabel"`
	TaskID          *string   `json:"taskId,omitempty"`
	ActorMembership *string   `json:"actorMembershipId,omitempty"`
	HasComment      bool      `json:"hasComment"`
	ReasonCode      string    `json:"reasonCode,omitempty"`
	ActedAt         time.Time `json:"actedAt"`
}

// ListInstanceActions returns the append-only action log of one instance. The
// actions are written on start, blocked, approve, reject and cancel, but were not
// readable through the API, so approval history could not be audited.
func (s *Service) ListInstanceActions(ctx context.Context, instanceID uint64, canReadAll bool) ([]ActionView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	instance, err := s.store.InstanceByID(ctx, actor.TenantID, instanceID)
	if err != nil {
		return nil, err
	}
	if !canReadAll && !s.isParticipant(ctx, instance, actor.MembershipID) {
		return nil, apperr.NotFound
	}
	actions, err := s.store.ActionsForInstance(ctx, actor.TenantID, instance.ID)
	if err != nil {
		return nil, err
	}
	views := make([]ActionView, 0, len(actions))
	for _, action := range actions {
		views = append(views, actionView(action))
	}
	return views, nil
}

func actionView(action Action) ActionView {
	view := ActionView{
		ActionID:    ids.Encode(ids.WorkflowAction, action.ID),
		ActionCode:  action.ActionCode,
		ActionLabel: actionLabel(action.ActionCode),
		HasComment:  len(action.CommentCiphertext) > 0,
		ActedAt:     action.ActedAt,
	}
	if action.WorkflowTaskID != nil {
		taskID := ids.Encode(ids.WorkflowTask, *action.WorkflowTaskID)
		view.TaskID = &taskID
	}
	if action.ActorMembershipID != nil {
		membership := ids.Encode(ids.Membership, *action.ActorMembershipID)
		view.ActorMembership = &membership
	}
	// Business reason codes are safe to expose; comment text is encrypted at rest
	// and intentionally not decrypted here.
	if len(action.PayloadJSON) > 0 {
		var payload map[string]any
		if err := json.Unmarshal(action.PayloadJSON, &payload); err == nil {
			if code, ok := payload["reasonCode"].(string); ok {
				view.ReasonCode = code
			}
		}
	}
	return view
}

// actionLabel renders a human-readable label for an action code.
func actionLabel(code string) string {
	switch code {
	case ActionStart:
		return "发起"
	case ActionApprove:
		return "同意"
	case ActionReject:
		return "驳回"
	case ActionCancel:
		return "撤销"
	case ActionBlocked:
		return "阻塞"
	default:
		return code
	}
}

// WorkflowTemplateView exposes one tenant's approval template.
type WorkflowTemplateView struct {
	TemplateCode   string           `json:"templateCode"`
	Name           string           `json:"name"`
	VersionNo      uint32           `json:"versionNo"`
	Nodes          []NodeDefinition `json:"nodes"`
	AllowedActions []string         `json:"allowedActions"`
}

// ConfigureTemplateNodeInput describes one configured node.
type ConfigureTemplateNodeInput struct {
	Code           string
	Name           string
	AssigneeType   string
	PermissionCode string
	MembershipID   string
	DueInHours     uint32
}

// WorkflowTemplateDetail loads a tenant's active template with its nodes.
func (s *Service) WorkflowTemplateDetail(ctx context.Context, templateCode string) (WorkflowTemplateView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return WorkflowTemplateView{}, err
	}
	code := strings.TrimSpace(templateCode)
	if code == "" {
		return WorkflowTemplateView{}, apperr.Validation(apperr.FieldError{Field: "templateCode", Code: "REQUIRED", Message: "模板编码不能为空。"})
	}
	definition, err := s.store.DefinitionByCode(ctx, actor.TenantID, code)
	if err != nil {
		return WorkflowTemplateView{}, apperr.From(err)
	}
	version, err := s.store.LatestPublishedVersion(ctx, actor.TenantID, definition.ID)
	if err != nil {
		return WorkflowTemplateView{}, apperr.From(err)
	}
	var template TemplateDefinition
	if unmarshalErr := json.Unmarshal(version.DefinitionJSON, &template); unmarshalErr != nil {
		return WorkflowTemplateView{}, apperr.Internal
	}
	return WorkflowTemplateView{
		TemplateCode:   definition.Code,
		Name:           definition.Name,
		VersionNo:      version.VersionNo,
		Nodes:          template.Nodes,
		AllowedActions: []string{"configure"},
	}, nil
}

// ConfigureWorkflowTemplate publishes a new template version with the given
// node assignees and approval order (PRD 首版要求:管理员配置节点负责人和审批顺序).
//
// 已发布版本不可变,因此配置以「新增版本」的方式生效:运行中的实例继续使用
// 旧版本,新发起的审批才使用新配置。
func (s *Service) ConfigureWorkflowTemplate(ctx context.Context, templateCode string, nodes []ConfigureTemplateNodeInput) (WorkflowTemplateView, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return WorkflowTemplateView{}, err
	}
	code := strings.TrimSpace(templateCode)
	if code == "" {
		return WorkflowTemplateView{}, apperr.Validation(apperr.FieldError{Field: "templateCode", Code: "REQUIRED", Message: "模板编码不能为空。"})
	}
	if len(nodes) == 0 {
		return WorkflowTemplateView{}, apperr.Validation(apperr.FieldError{Field: "nodes", Code: "REQUIRED", Message: "审批节点不能为空。"})
	}
	definition, err := s.store.DefinitionByCode(ctx, actor.TenantID, code)
	if err != nil {
		return WorkflowTemplateView{}, apperr.From(err)
	}
	configured := make([]NodeDefinition, 0, len(nodes))
	for index, node := range nodes {
		configured = append(configured, builtinNodeFromInput(node, index))
	}
	template := TemplateDefinition{Type: "sequential", Nodes: configured}
	if validateErr := template.Validate(); validateErr != nil {
		return WorkflowTemplateView{}, apperr.Validation(apperr.FieldError{Field: "nodes", Code: "INVALID_NODES", Message: "审批节点配置不合法:" + validateErr.Error()})
	}
	payload, marshalErr := json.Marshal(template)
	if marshalErr != nil {
		return WorkflowTemplateView{}, apperr.Internal
	}
	now := s.now().UTC()
	err = s.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		versionNo, maxErr := s.store.MaxVersionNo(tx, actor.TenantID, definition.ID)
		if maxErr != nil {
			return maxErr
		}
		versionID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		if createErr := s.store.CreateVersion(tx, Version{
			TenantID:              actor.TenantID,
			ID:                    versionID,
			WorkflowDefinitionID:  definition.ID,
			VersionNo:             versionNo + 1,
			DefinitionJSON:        payload,
			PublishedAt:           &now,
			CreatedByMembershipID: actor.MembershipID,
		}); createErr != nil {
			return createErr
		}
		return s.recordTemplateAudit(ctx, tx, definition.ID)
	})
	if err != nil {
		return WorkflowTemplateView{}, apperr.From(err)
	}
	return s.WorkflowTemplateDetail(ctx, code)
}

// builtinNodeFromInput converts one configured node, keeping caller order.
func builtinNodeFromInput(node ConfigureTemplateNodeInput, index int) NodeDefinition {
	code := strings.TrimSpace(node.Code)
	if code == "" {
		code = "node_" + strconv.Itoa(index+1)
	}
	name := strings.TrimSpace(node.Name)
	if name == "" {
		name = "审批节点 " + strconv.Itoa(index+1)
	}
	assigneeType := strings.TrimSpace(node.AssigneeType)
	if assigneeType == "" {
		assigneeType = AssigneeDirectManager
	}
	dueInHours := node.DueInHours
	if dueInHours == 0 {
		dueInHours = 48
	}
	return NodeDefinition{
		Code: code, Name: name, AssigneeType: assigneeType,
		PermissionCode: strings.TrimSpace(node.PermissionCode),
		MembershipID:   strings.TrimSpace(node.MembershipID),
		DueInHours:     int(dueInHours),
	}
}

// recordTemplateAudit records a template configuration change inside the tx.
func (s *Service) recordTemplateAudit(ctx context.Context, tx *gorm.DB, definitionID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{
		ActionCode: "workflow.template.configure", ResourceType: "workflow_definition", ResourceID: definitionID,
	})
}
