package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/iam"
	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/hr/recruitment"
	"example.com/aihr/hrms/internal/hr/training"
	"example.com/aihr/hrms/internal/knowledge"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// Built-in tool codes.
const (
	ToolKnowledgeSearch      = "knowledge.search"
	ToolLeaveBalance         = "attendance.leave_balance.get_self"
	ToolAttendanceRecords    = "attendance.records.get_self"
	ToolAttendanceExceptions = "attendance.exceptions.analyze"
	ToolLeavePreview         = "attendance.leave_request.preview"
	ToolLeaveSubmit          = "attendance.leave_request.submit"
	ToolAdjustmentSubmit     = "attendance.adjustment_request.submit"
	ToolPayslipSelf          = "payroll.payslip.get_self"
	// PAY-005 AI 薪酬助手:异常检测、差异分析、人力成本统计与核算解释。
	ToolPayrollAnomaly  = "payroll.anomaly.detect"
	ToolPayrollDiff     = "payroll.change.analyze"
	ToolPayrollCost     = "payroll.cost.summarize"
	ToolPayrollExplain  = "payroll.calculation.explain"
	ToolPerformanceSelf = "performance.review.get_self"
	// PERF-006 AI 绩效助手:目标草稿、自评整理、反馈总结、面谈提纲。
	ToolPerformanceGoalDraft    = "performance.goal_draft.generate"
	ToolPerformanceSelfOrganize = "performance.self_review.organize"
	ToolPerformanceFeedback     = "performance.feedback.summarize"
	ToolPerformanceOutline      = "performance.interview.outline.generate"
	ToolTrainingSelf            = "training.enrollment.list_self"
	// TRAIN-005 AI 培训助手:课程推荐与培训内容总结
	// (制度学习与知识问答由 knowledge.search 覆盖)。
	ToolTrainingRecommend = "training.course.recommend"
	ToolTrainingSummary   = "training.content.summarize"
	// REC-005 人岗匹配:基于简历解析结果与岗位要求做辅助分析。
	ToolCandidateMatch = "recruitment.candidate_match"
	// REC-006 面试管理:AI 辅助生成面试问题与整理面试记录。
	ToolInterviewQuestions = "recruitment.interview.questions.generate"
	ToolInterviewSummary   = "recruitment.interview.summary"
	DefaultAgentCode       = "hr_assistant"
	TaskTypeGeneral        = "hr.assistant"
	confirmationTokenTTL   = 10 * time.Minute
)

// Identity is the IAM surface used by the runtime.
type Identity interface {
	AccessPrinciples(ctx context.Context) (uint64, []uint64, error)
	PermissionCodes(ctx context.Context) ([]string, error)
}

// KnowledgeGateway is the retrieval surface used by tools.
type KnowledgeGateway interface {
	Search(ctx context.Context, input knowledge.SearchInput) (knowledge.SearchResponse, error)
}

// AttendanceGateway is the attendance surface used by tools.
type AttendanceGateway interface {
	ListAccounts(ctx context.Context, employmentID uint64, canReadAll bool) ([]attendance.LeaveAccountView, error)
	PreviewLeave(ctx context.Context, input attendance.LeavePreviewInput) (attendance.LeavePreview, error)
	SubmitLeave(ctx context.Context, input attendance.SubmitLeaveInput, meta attendance.RequestMeta) (attendance.LeaveApplicationView, error)
	ListPunches(ctx context.Context, employmentID uint64, fromDate, toDate string, limit int) ([]attendance.PunchView, error)
	ListDailyResults(ctx context.Context, employmentID uint64, fromDate, toDate string) ([]attendance.DailyResultView, error)
	// SubmitAdjustment 供「提交补卡申请」工具使用(L3 写操作,需人工确认)。
	SubmitAdjustment(ctx context.Context, input attendance.SubmitAdjustmentInput, meta attendance.RequestMeta) (attendance.AttendanceAdjustmentView, error)
}

// PayrollGateway exposes the caller's payslips to AI tools.
type PayrollGateway interface {
	ListPayslips(ctx context.Context) ([]payroll.PayslipView, error)
}

// PerformanceGateway exposes the caller's performance reviews to AI tools.
type PerformanceGateway interface {
	ListReviews(ctx context.Context, cycleID, employmentID uint64, status string, selfOnly bool) ([]performance.ReviewView, error)
	// GetReview 供 PERF-006 生成类工具按评价标识读取单条评价。
	GetReview(ctx context.Context, reviewID uint64) (performance.ReviewView, error)
}

// RecruitmentGateway exposes candidate and requisition data to AI tools.
type RecruitmentGateway interface {
	GetCandidate(ctx context.Context, candidateID uint64) (recruitment.CandidateView, error)
	ListCandidateDocuments(ctx context.Context, candidateID uint64) ([]recruitment.CandidateDocumentView, error)
	ListResumeParses(ctx context.Context, candidateDocumentID uint64) ([]recruitment.ResumeParseView, error)
	GetRequisition(ctx context.Context, requisitionID uint64) (recruitment.RequisitionView, error)
	GetInterview(ctx context.Context, interviewID uint64) (recruitment.InterviewView, error)
}

// TrainingGateway exposes the caller's training enrollments to AI tools.
type TrainingGateway interface {
	ListEnrollments(ctx context.Context) ([]training.EnrollmentView, error)
	// ListCourses 供 TRAIN-005 课程推荐读取在架课程。
	ListCourses(ctx context.Context, status string) ([]training.CourseView, error)
	// ListSessions 供 TRAIN-005 读取课程场次。
	ListSessions(ctx context.Context, courseID uint64) ([]training.SessionView, error)
}

// Options configures the AI runtime.
type Options struct {
	Store    *Store
	Cipher   *secrets.Cipher
	Outbox   *outbox.Writer
	Audit    *audit.Store
	Identity Identity
	// AISettings supplies live tenant tool flags. Nil preserves built-in defaults.
	AISettings  AISettingsReader
	Knowledge   KnowledgeGateway
	Attendance  AttendanceGateway
	Payroll     PayrollGateway
	Performance PerformanceGateway
	Training    TrainingGateway
	Gateway     ModelGateway
	Log         *slog.Logger
	// ConversationRetention is how long a conversation is kept before the
	// retention job purges it. Zero keeps conversations indefinitely.
	ConversationRetention time.Duration
	// UsageRollup receives monthly token totals for the tenant usage table.
	// Optional: local deployments without a plan may leave it nil.
	UsageRollup UsageRollup
	// ModelProvider and ModelCode label usage records; empty means "mock".
	ModelProvider string
	ModelCode     string
}

// UsageRollup is the platform-usage surface owned by the IAM domain. The AI
// domain reports token consumption through it instead of writing another
// domain's table directly.
type UsageRollup interface {
	AddTenantUsage(ctx context.Context, tenantID uint64, occurredAt time.Time, inputTokens, outputTokens uint64) error
}

// Service implements conversations, runs, tools and memory.
type Service struct {
	store                 *Store
	cipher                *secrets.Cipher
	outbox                *outbox.Writer
	audit                 *audit.Store
	identity              Identity
	aiSettings            AISettingsReader
	workflowApprovals     WorkflowApprovalReader
	nextWorkflowReconcile atomic.Int64
	knowledge             KnowledgeGateway
	attendance            AttendanceGateway
	payroll               PayrollGateway
	humanCapitalCost      HumanCapitalCostReader
	performance           PerformanceGateway
	training              TrainingGateway
	recruitment           RecruitmentGateway
	gateway               ModelGateway
	log                   *slog.Logger
	now                   func() time.Time

	// planLimit gates new runs against the tenant plan quota. Nil means the
	// deployment does not enforce AI quotas (e.g. local development).
	planLimit PlanLimit
	// usageRollup receives monthly token totals; nil skips the rollup.
	usageRollup   UsageRollup
	modelProvider string
	modelCode     string

	conversationRetention time.Duration
}

// PlanLimit exposes the tenant plan's monthly AI run limit (PRD 模型成本控制).
type PlanLimit interface {
	// AIRunLimit returns the monthly limit; ok=false means unlimited.
	AIRunLimit(ctx context.Context) (limit uint64, ok bool)
}

// SetPlanLimit wires the quota source after construction, because billing is
// built after the AI service in the app wiring.
func (s *Service) SetPlanLimit(limit PlanLimit) { s.planLimit = limit }

// NewService builds the AI runtime.
func NewService(options Options) (*Service, error) {
	switch {
	case options.Store == nil:
		return nil, errors.New("ai store is required")
	case options.Cipher == nil:
		return nil, errors.New("ai cipher is required")
	case options.Identity == nil:
		return nil, errors.New("ai service requires the identity surface")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	gateway := options.Gateway
	if gateway == nil {
		gateway = NewMockGateway()
	}
	return &Service{
		store:                 options.Store,
		cipher:                options.Cipher,
		outbox:                options.Outbox,
		audit:                 options.Audit,
		identity:              options.Identity,
		aiSettings:            options.AISettings,
		knowledge:             options.Knowledge,
		attendance:            options.Attendance,
		payroll:               options.Payroll,
		performance:           options.Performance,
		training:              options.Training,
		gateway:               gateway,
		log:                   logger,
		now:                   time.Now,
		conversationRetention: options.ConversationRetention,
		usageRollup:           options.UsageRollup,
		modelProvider:         firstNonEmpty(options.ModelProvider, "mock"),
		modelCode:             firstNonEmpty(options.ModelCode, "mock-planner-v1"),
	}, nil
}

// SetDomainGateways attaches the P1 domain gateways after construction; the
// runtime and the domains reference each other, so wiring is two-phase.
func (s *Service) SetDomainGateways(payrollGateway PayrollGateway, performanceGateway PerformanceGateway, trainingGateway TrainingGateway) {
	s.payroll = payrollGateway
	s.performance = performanceGateway
	s.training = trainingGateway
}

// SetRecruitmentGateway wires the recruitment surface used by REC-005
// 人岗匹配. It is a separate setter so existing callers keep their signature.
func (s *Service) SetRecruitmentGateway(gateway RecruitmentGateway) {
	s.recruitment = gateway
}

func (s *Service) actor(ctx context.Context) (tenant.Context, error) {
	return tenant.FromContext(ctx)
}

func outboxEvent(aggregateType string, aggregateID uint64, eventType string, payload map[string]any) outbox.NewEvent {
	return outbox.NewEvent{
		AggregateType:    aggregateType,
		AggregateID:      aggregateID,
		AggregateVersion: 1,
		Type:             eventType,
		Data:             payload,
	}
}

func (s *Service) recordAudit(ctx context.Context, tx *gorm.DB, actionCode, resourceType string, resourceID uint64) error {
	if s.audit == nil {
		return nil
	}
	return s.audit.Record(ctx, tx, audit.Event{ActionCode: actionCode, ResourceType: resourceType, ResourceID: resourceID})
}

// ---------------------------------------------------------------- provisioning

// ProvisionTenant publishes the built-in assistant and its tool directory.
func (s *Service) ProvisionTenant(ctx context.Context, tx *gorm.DB, bootstrap iam.TenantBootstrap) error {
	agentID, err := s.store.NewID()
	if err != nil {
		return err
	}
	agent := Agent{
		TenantID:              bootstrap.TenantID,
		ID:                    agentID,
		AgentCode:             DefaultAgentCode,
		Name:                  "HR 助手",
		Status:                "published",
		CreatedByMembershipID: &bootstrap.OwnerMembershipID,
	}
	if createErr := s.store.CreateAgent(tx, agent); createErr != nil {
		return createErr
	}
	instructions, err := s.cipher.EncryptString("你是企业 HR 助手。只回答有企业制度或本人业务数据依据的问题，回答必须引用来源；缺少依据时明确说明未检索到依据。")
	if err != nil {
		return err
	}
	config := map[string]any{"responseLanguage": "zh-CN", "maxSteps": 6}
	configJSON, _ := json.Marshal(config)
	riskPolicy, _ := json.Marshal(map[string]any{"writeToolsRequireConfirmation": true})
	modelSnapshot, _ := json.Marshal(map[string]any{"provider": "mock", "name": "hr-chat"})
	// The configuration hash freezes the instruction set, policy and bound tool
	// contracts; a published version must not silently gain tools later.
	bindings := toolBindingDigest(builtinTools())
	hash := sha256.Sum256(append(append(instructions, configJSON...), bindings...))
	now := s.now().UTC()
	versionID, err := s.store.NewID()
	if err != nil {
		return err
	}
	version := AgentVersion{
		TenantID:               bootstrap.TenantID,
		ID:                     versionID,
		AgentID:                agentID,
		VersionNo:              1,
		ModelConfigSnapshot:    modelSnapshot,
		InstructionsCiphertext: instructions,
		ConfigurationJSON:      configJSON,
		RiskPolicyJSON:         riskPolicy,
		ConfigurationHash:      hash[:],
		Status:                 "published",
		PublishedAt:            &now,
	}
	if createErr := s.store.CreateAgentVersion(tx, version); createErr != nil {
		return createErr
	}
	return s.ensureToolsTx(tx, bootstrap.TenantID)
}

// ---------------------------------------------------------------- conversations

// ConversationView is the API projection of a conversation.
type ConversationView struct {
	ConversationID string     `json:"conversationId"`
	Channel        string     `json:"channel"`
	Status         string     `json:"status"`
	Title          *string    `json:"title,omitempty"`
	LastMessageAt  *time.Time `json:"lastMessageAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

// MessageView is the API projection of a message.
type MessageView struct {
	MessageID string          `json:"messageId"`
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

// CreateConversationInput creates a conversation.
type CreateConversationInput struct {
	Channel string
	Title   string
}

// CreateConversation creates a conversation owned by the caller.
func (s *Service) CreateConversation(ctx context.Context, input CreateConversationInput) (ConversationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ConversationView{}, err
	}
	channel := strings.TrimSpace(input.Channel)
	if channel == "" {
		channel = "web"
	}
	if channel != "web" && channel != "mobile" {
		return ConversationView{}, apperr.Validation(apperr.FieldError{Field: "channel", Code: "INVALID_CHANNEL", Message: "通道仅支持 web 或 mobile。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return ConversationView{}, apperr.Internal
	}
	record := Conversation{
		TenantID:          actor.TenantID,
		ID:                id,
		OwnerMembershipID: actor.MembershipID,
		ChannelCode:       channel,
		Status:            "active",
	}
	// Stamp the retention deadline so the retention job can purge the
	// conversation: without it, sensitive message content is kept forever.
	if s.conversationRetention > 0 {
		deadline := s.now().UTC().Add(s.conversationRetention)
		record.RetentionUntil = &deadline
	}
	if title := strings.TrimSpace(input.Title); title != "" {
		ciphertext, cipherErr := s.cipher.EncryptString(title)
		if cipherErr != nil {
			return ConversationView{}, apperr.Internal
		}
		record.TitleCiphertext = ciphertext
	}
	if err := s.store.CreateConversation(nil, record); err != nil {
		return ConversationView{}, apperr.From(err)
	}
	return conversationView(record, s.cipher), nil
}

func conversationView(record Conversation, cipher *secrets.Cipher) ConversationView {
	view := ConversationView{
		ConversationID: ids.Encode(ids.Conversation, record.ID),
		Channel:        record.ChannelCode,
		Status:         record.Status,
		LastMessageAt:  record.LastMessageAt,
		CreatedAt:      record.CreatedAt,
	}
	if len(record.TitleCiphertext) > 0 {
		if title, err := cipher.DecryptString(record.TitleCiphertext); err == nil {
			view.Title = &title
		}
	}
	return view
}

// ListConversations lists the caller's conversations.
func (s *Service) ListConversations(ctx context.Context) ([]ConversationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Conversations(ctx, actor.TenantID, actor.MembershipID, 50)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]ConversationView, 0, len(records))
	for _, record := range records {
		result = append(result, conversationView(record, s.cipher))
	}
	return result, nil
}

// ConversationMessages lists the messages of one owned conversation.
func (s *Service) ConversationMessages(ctx context.Context, conversationID uint64) ([]MessageView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	conversation, err := s.store.ConversationByID(ctx, actor.TenantID, conversationID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if conversation.OwnerMembershipID != actor.MembershipID {
		return nil, apperr.NotFound
	}
	records, err := s.store.Messages(ctx, actor.TenantID, conversationID, 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]MessageView, 0, len(records))
	for _, record := range records {
		content, decryptErr := s.cipher.DecryptString(record.ContentCiphertext)
		if decryptErr != nil {
			content = ""
		}
		view := MessageView{
			MessageID: ids.Encode(ids.Message, record.ID),
			Role:      record.MessageRole,
			Content:   content,
			CreatedAt: record.CreatedAt,
		}
		if len(record.MetadataJSON) > 0 {
			view.Metadata = json.RawMessage(record.MetadataJSON)
		}
		result = append(result, view)
	}
	return result, nil
}

// ---------------------------------------------------------------- views

// CitationView is one evidence reference attached to a run.
type CitationView struct {
	CitationID      string `json:"citationId"`
	DocumentID      string `json:"documentId"`
	DocumentTitle   string `json:"documentTitle"`
	DocumentVersion uint32 `json:"documentVersion"`
	Snippet         string `json:"snippet"`
}

// RunView is the API projection of one run.
type RunView struct {
	RunID               string            `json:"runId"`
	ConversationID      string            `json:"conversationId"`
	Status              string            `json:"status"`
	TaskType            string            `json:"taskType"`
	ResultText          *string           `json:"resultText,omitempty"`
	Citations           []CitationView    `json:"citations"`
	PendingConfirmation *ConfirmationView `json:"pendingConfirmation,omitempty"`
	ErrorCode           *string           `json:"errorCode,omitempty"`
	AllowedActions      []string          `json:"allowedActions"`
	// Agents 描述本次运行中各领域 Agent 的分工(多 Agent 协作)。
	Agents       []AgentTaskView `json:"agents"`
	Collaborated bool            `json:"collaborated"`
	CreatedAt    time.Time       `json:"createdAt"`
	CompletedAt  *time.Time      `json:"completedAt,omitempty"`
}

// ConfirmationView is the safe summary of a pending confirmation.
type ConfirmationView struct {
	RequestID         string    `json:"requestId"`
	ToolCode          string    `json:"toolCode"`
	ToolName          string    `json:"toolName"`
	RiskLevel         string    `json:"riskLevel"`
	Summary           string    `json:"summary"`
	ExpiresAt         time.Time `json:"expiresAt"`
	ConfirmationToken string    `json:"confirmationToken,omitempty"`
}

// runView projects a run, decrypting the safe result summary only.
func (s *Service) runView(ctx context.Context, run Run) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	view := RunView{
		RunID:          ids.Encode(ids.Run, run.ID),
		ConversationID: ids.Encode(ids.Conversation, run.ConversationID),
		Status:         run.Status,
		TaskType:       run.TaskType,
		Citations:      []CitationView{},
		AllowedActions: []string{},
		CreatedAt:      run.CreatedAt,
		CompletedAt:    run.CompletedAt,
		ErrorCode:      run.ErrorCode,
		Agents:         []AgentTaskView{},
	}
	// 多 Agent 协作分工记录在 run.routing 事件中,读取最近一条用于展示。
	if events, eventErr := s.store.RunEvents(ctx, actor.TenantID, run.ID, 0, 100); eventErr == nil {
		for _, event := range events {
			if event.EventType != "run.routing" {
				continue
			}
			var payload struct {
				Agents       []AgentTaskView `json:"agents"`
				Collaborated bool            `json:"collaborated"`
			}
			plain, decryptErr := s.cipher.Decrypt(event.PayloadCiphertext)
			if decryptErr != nil {
				continue
			}
			if json.Unmarshal(plain, &payload) != nil {
				continue
			}
			if len(payload.Agents) > 0 {
				view.Agents = payload.Agents
				view.Collaborated = payload.Collaborated
			}
		}
	}
	switch run.Status {
	case RunQueued, RunRunning, RunAwaitingApproval:
		view.AllowedActions = append(view.AllowedActions, "cancel")
	case RunAwaitingConfirmation:
		view.AllowedActions = append(view.AllowedActions, "cancel", "decide-confirmation")
	}
	if len(run.ResultSummaryCiphertext) > 0 {
		if summary, decryptErr := s.cipher.DecryptString(run.ResultSummaryCiphertext); decryptErr == nil {
			var payload struct {
				Text      string         `json:"text"`
				Citations []CitationView `json:"citations"`
			}
			if json.Unmarshal([]byte(summary), &payload) == nil {
				if payload.Text != "" {
					view.ResultText = &payload.Text
				}
				if len(payload.Citations) > 0 {
					view.Citations = payload.Citations
				}
			}
		}
	}
	if run.Status == RunAwaitingConfirmation {
		approval, invocation, found, pendingErr := s.store.PendingApprovalByRun(ctx, actor.TenantID, run.ID)
		if pendingErr != nil {
			return RunView{}, apperr.From(pendingErr)
		}
		if found {
			summary := ""
			if len(invocation.ArgumentsCiphertext) > 0 {
				if arguments, decryptErr := s.cipher.DecryptString(invocation.ArgumentsCiphertext); decryptErr == nil {
					summary = arguments
				}
			}
			tool, toolErr := s.store.ToolByID(ctx, actor.TenantID, invocation.ToolID)
			if toolErr != nil {
				return RunView{}, apperr.From(toolErr)
			}
			view.PendingConfirmation = &ConfirmationView{
				RequestID: ids.Encode(ids.Approval, approval.ID),
				ToolCode:  tool.ToolCode,
				ToolName:  toolDisplayName(tool.ToolCode),
				RiskLevel: invocation.RiskLevel,
				Summary:   summary,
				ExpiresAt: approval.ExpiresAt,
			}
		}
	}
	return view, nil
}

func toolDisplayName(toolCode string) string {
	if spec, ok := specByCode(toolCode); ok {
		return spec.DisplayName
	}
	return toolCode
}

// ToolInvocationView is the governance projection of one tool invocation. Tool
// arguments and result summaries stay encrypted and are never returned here.
type ToolInvocationView struct {
	InvocationID       string     `json:"invocationId"`
	ToolCode           string     `json:"toolCode"`
	PermissionCode     string     `json:"permissionCode"`
	PermissionDecision string     `json:"permissionDecision"`
	RiskLevel          string     `json:"riskLevel"`
	Status             string     `json:"status"`
	BusinessRefType    *string    `json:"businessRefType,omitempty"`
	BusinessRefID      *string    `json:"businessRefId,omitempty"`
	ErrorCode          *string    `json:"errorCode,omitempty"`
	StartedAt          *time.Time `json:"startedAt,omitempty"`
	CompletedAt        *time.Time `json:"completedAt,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
}

// ListToolInvocations returns recent tool invocations for AI governance review.
// The records were written for auditing but had no read API, so which tool ran
// with which authorization decision could not be inspected.
func (s *Service) ListToolInvocations(ctx context.Context, status string, limit int) ([]ToolInvocationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.ToolInvocations(ctx, actor.TenantID, strings.TrimSpace(status), limit)
	if err != nil {
		return nil, apperr.From(err)
	}
	toolCodes := make(map[uint64]string, len(records))
	for _, record := range records {
		toolCodes[record.ToolID] = ""
	}
	if len(toolCodes) > 0 {
		ids := make([]uint64, 0, len(toolCodes))
		for toolID := range toolCodes {
			ids = append(ids, toolID)
		}
		var tools []Tool
		if err := s.store.DB().WithContext(ctx).Where("tenant_id = ? AND id IN ?", actor.TenantID, ids).Find(&tools).Error; err != nil {
			// 工具编码查询失败时仍返回调用记录(编码显示为原始标识),但必须留下日志。
			s.log.Warn("could not resolve tool codes for invocations", "count", len(ids), "error", err)
		} else {
			for _, tool := range tools {
				toolCodes[tool.ID] = tool.ToolCode
			}
		}
	}
	views := make([]ToolInvocationView, 0, len(records))
	for _, record := range records {
		view := ToolInvocationView{
			InvocationID:       ids.Encode(ids.ToolInvocation, record.ID),
			ToolCode:           toolCodes[record.ToolID],
			PermissionCode:     record.PermissionCode,
			PermissionDecision: record.PermissionDecision,
			RiskLevel:          record.RiskLevel,
			Status:             record.Status,
			BusinessRefType:    record.BusinessRefType,
			ErrorCode:          record.ErrorCode,
			StartedAt:          record.StartedAt,
			CompletedAt:        record.CompletedAt,
			CreatedAt:          record.CreatedAt,
		}
		if record.BusinessRefID != nil {
			refID := ids.Encode(ids.Reference, *record.BusinessRefID)
			view.BusinessRefID = &refID
		}
		views = append(views, view)
	}
	return views, nil
}

// firstNonEmpty returns raw when non-empty, else fallback.
func firstNonEmpty(raw, fallback string) string {
	if strings.TrimSpace(raw) != "" {
		return raw
	}
	return fallback
}
