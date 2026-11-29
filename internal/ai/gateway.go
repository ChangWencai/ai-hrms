package ai

import (
	"context"
	"strings"
)

// ToolSpec describes one registered tool for planning and permission checks.
type ToolSpec struct {
	Code           string
	DisplayName    string
	Description    string
	PermissionCode string
	RiskLevel      string
	InputSchema    map[string]any
}

// builtinTools is the P0 tool directory published for every tenant.
func builtinTools() []ToolSpec {
	specs := []ToolSpec{
		{
			Code: ToolKnowledgeSearch, DisplayName: "检索企业制度", Description: "在企业知识库中检索与问题相关的制度片段",
			PermissionCode: "knowledge.document.read", RiskLevel: RiskL1,
			InputSchema: map[string]any{"query": "string", "topK": "integer"},
		},
		{
			Code: ToolLeaveBalance, DisplayName: "查询本人假期余额", Description: "读取本人假期账户的可用余额",
			PermissionCode: "attendance.leave.read_self", RiskLevel: RiskL1,
			InputSchema: map[string]any{"leaveTypeCode": "string"},
		},
		{
			Code: ToolAttendanceRecords, DisplayName: "查询本人考勤", Description: "读取本人近期的打卡记录与出勤情况",
			PermissionCode: "attendance.leave.read_self", RiskLevel: RiskL1,
			InputSchema: map[string]any{"from": "string", "to": "string"},
		},
		{
			Code: ToolAttendanceExceptions, DisplayName: "分析考勤异常", Description: "汇总本人近期的迟到、早退与缺勤记录",
			PermissionCode: "attendance.leave.read_self", RiskLevel: RiskL1,
			InputSchema: map[string]any{"from": "string", "to": "string"},
		},
		{
			Code: ToolLeavePreview, DisplayName: "请假预览", Description: "计算请假天数与余额，不创建申请",
			PermissionCode: "attendance.leave.create_self", RiskLevel: RiskL2,
			InputSchema: map[string]any{"leaveTypeCode": "string", "startAt": "string", "endAt": "string"},
		},
		{
			Code: ToolPayslipSelf, DisplayName: "查询本人工资单", Description: "读取本人已发布的工资单与明细",
			PermissionCode: "payroll.payslip.read_self", RiskLevel: RiskL1,
			InputSchema: map[string]any{"limit": "integer"},
		},
		{
			Code: ToolPayrollAnomaly, DisplayName: "工资异常检测", Description: "检查本人工资单的异常项，如负数、缺失构成或与上月大幅偏离",
			PermissionCode: "payroll.payslip.read_self", RiskLevel: RiskL2,
			InputSchema: map[string]any{},
		},
		{
			Code: ToolPayrollDiff, DisplayName: "工资差异分析", Description: "对比最近两期工资单，说明应发与实发变化的构成原因",
			PermissionCode: "payroll.payslip.read_self", RiskLevel: RiskL2,
			InputSchema: map[string]any{},
		},
		{
			Code: ToolPayrollCost, DisplayName: "部门人力成本统计", Description: "按部门与币种统计授权范围内已发布工资单的应发金额；月份使用 YYYY-MM",
			PermissionCode: "payroll.record.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"fromMonth": "string", "toMonth": "string"},
		},
		{
			Code: ToolPayrollExplain, DisplayName: "工资核算解释", Description: "解释最近一期工资单各构成项如何汇总为应发与实发",
			PermissionCode: "payroll.payslip.read_self", RiskLevel: RiskL2,
			InputSchema: map[string]any{},
		},
		{
			Code: ToolPerformanceSelf, DisplayName: "查询本人绩效", Description: "读取本人绩效评价与等级",
			PermissionCode: "performance.review.read", RiskLevel: RiskL1,
			InputSchema: map[string]any{"cycleId": "string"},
		},
		{
			// PERF-006:只读取评价并生成草稿,不写入业务数据。
			Code: ToolPerformanceGoalDraft, DisplayName: "生成绩效目标草稿", Description: "依据评价模板维度生成目标草稿，需人工修改后使用",
			PermissionCode: "performance.review.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"reviewId": "string"},
		},
		{
			Code: ToolPerformanceSelfOrganize, DisplayName: "整理自评内容", Description: "汇总本人已填评分与目标结果，整理成自评草稿",
			PermissionCode: "performance.review.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"reviewId": "string"},
		},
		{
			Code: ToolPerformanceFeedback, DisplayName: "总结绩效反馈", Description: "汇总评价等级与目标达成情况，生成反馈要点",
			PermissionCode: "performance.review.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"reviewId": "string"},
		},
		{
			Code: ToolPerformanceOutline, DisplayName: "生成面谈提纲", Description: "结合目标达成与评价内容生成绩效面谈提纲",
			PermissionCode: "performance.review.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"reviewId": "string"},
		},
		{
			Code: ToolTrainingSelf, DisplayName: "查询本人培训", Description: "读取本人培训报名与完成情况",
			PermissionCode: "training.course.read", RiskLevel: RiskL1,
			InputSchema: map[string]any{},
		},
		{
			// TRAIN-005:推荐只基于在架课程与本人已完成记录,不编造课程。
			Code: ToolTrainingRecommend, DisplayName: "推荐培训课程", Description: "结合本人已完成培训与在架课程给出推荐",
			PermissionCode: "training.course.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"keyword": "string", "limit": "number"},
		},
		{
			Code: ToolTrainingSummary, DisplayName: "总结培训内容", Description: "汇总本人培训课程内容、学习时长与考试结果",
			PermissionCode: "training.course.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{},
		},
		{
			// REC-006:只读取面试与岗位信息生成问题草稿,不写入面试记录。
			Code: ToolInterviewQuestions, DisplayName: "生成面试问题", Description: "依据岗位要求与面试轮次生成结构化面试问题草稿",
			PermissionCode: "recruitment.candidate.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"interviewId": "string"},
		},
		{
			Code: ToolInterviewSummary, DisplayName: "整理面试记录", Description: "汇总已有面试反馈，整理成面试记录草稿",
			PermissionCode: "recruitment.candidate.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"interviewId": "string"},
		},
		{
			// REC-005:只读候选人与岗位数据做匹配分析,不产生录用决定。
			Code: ToolCandidateMatch, DisplayName: "人岗匹配分析", Description: "对比候选人简历解析结果与岗位要求，给出技能与经验匹配情况及证据",
			PermissionCode: "recruitment.candidate.read", RiskLevel: RiskL2,
			InputSchema: map[string]any{"candidateId": "string", "requisitionId": "string"},
		},
		{
			Code: ToolLeaveSubmit, DisplayName: "提交请假申请", Description: "创建请假申请并预占额度，须用户确认后执行",
			PermissionCode: "attendance.leave.create_self", RiskLevel: RiskL3,
			InputSchema: map[string]any{"leaveTypeCode": "string", "startAt": "string", "endAt": "string", "reason": "string"},
		},
		{
			// 补卡属于写操作且会影响考勤结算,与请假提交同为 L3:必须人工确认。
			Code: ToolAdjustmentSubmit, DisplayName: "提交补卡申请", Description: "为漏打卡创建补卡申请，须用户确认后执行",
			PermissionCode: "attendance.adjustment.create_self", RiskLevel: RiskL3,
			InputSchema: map[string]any{"punchType": "string", "punchAt": "string", "reason": "string"},
		},
	}
	for i := range specs {
		specs[i].InputSchema = objectInputSchema(specs[i].InputSchema, requireToolFields(specs[i].Code)...)
	}
	return specs
}

// ToolCall is one planned tool invocation.
type ToolCall struct {
	Code      string
	Arguments map[string]any
}

// PlanRequest is the model input for one run step.
type PlanRequest struct {
	Query         string
	ReferenceDate string
	Evidence      []string
	Memories      []string
	Tools         []ToolSpec
	History       []string
}

// PlanResponse is the model plan for the run.
type PlanResponse struct {
	ToolCalls []ToolCall
	Notes     string
	// Usage reports provider token accounting; zero when the provider (or the
	// mock planner) does not report usage.
	Usage TokenUsage
}

// TokenUsage is one model invocation's token accounting.
type TokenUsage struct {
	InputTokens  uint64
	OutputTokens uint64
}

// ModelGateway plans tool calls and answer text for a run.
type ModelGateway interface {
	Plan(ctx context.Context, request PlanRequest) (PlanResponse, error)
}

// MockGateway is a deterministic local planner used when no model provider is
// configured. It never fabricates HR facts; it only selects tools, and the
// runtime builds the answer from the tool results and knowledge evidence.
type MockGateway struct{}

// NewMockGateway builds the deterministic planner.
func NewMockGateway() *MockGateway { return &MockGateway{} }

// Plan selects tools from the question keywords.
func (g *MockGateway) Plan(_ context.Context, request PlanRequest) (PlanResponse, error) {
	query := strings.ToLower(request.Query)
	available := map[string]struct{}{}
	for _, spec := range request.Tools {
		available[spec.Code] = struct{}{}
	}
	calls := make([]ToolCall, 0, 4)
	if _, ok := available[ToolKnowledgeSearch]; ok {
		calls = append(calls, ToolCall{Code: ToolKnowledgeSearch, Arguments: map[string]any{"query": request.Query, "topK": 3}})
	}
	if wantsBalance(query) {
		if _, ok := available[ToolLeaveBalance]; ok {
			calls = append(calls, ToolCall{Code: ToolLeaveBalance, Arguments: map[string]any{"leaveTypeCode": "annual"}})
		}
	}
	if containsAny(query, "工资单", "薪资", "payslip", "到手") {
		if _, ok := available[ToolPayslipSelf]; ok {
			calls = append(calls, ToolCall{Code: ToolPayslipSelf, Arguments: map[string]any{"limit": 1}})
		}
	}
	if _, ok := available[ToolPayrollCost]; ok && containsAny(query, "人力成本", "人工成本", "labor cost", "payroll cost") {
		if arguments := mockDepartmentCostPeriod(query, request.ReferenceDate); arguments != nil {
			calls = append(calls, ToolCall{Code: ToolPayrollCost, Arguments: arguments})
		}
	}
	if containsAny(query, "绩效", "考核", "performance") {
		if _, ok := available[ToolPerformanceSelf]; ok {
			calls = append(calls, ToolCall{Code: ToolPerformanceSelf, Arguments: map[string]any{}})
		}
	}
	if containsAny(query, "培训", "课程", "training") {
		if _, ok := available[ToolTrainingSelf]; ok {
			calls = append(calls, ToolCall{Code: ToolTrainingSelf, Arguments: map[string]any{}})
		}
	}
	if startAt, endAt, ok := extractPeriod(request.Query); ok {
		if containsAny(query, "预览", "preview") {
			if _, allowed := available[ToolLeavePreview]; allowed {
				calls = append(calls, ToolCall{Code: ToolLeavePreview, Arguments: map[string]any{
					"leaveTypeCode": chooseLeaveType(query), "startAt": startAt, "endAt": endAt,
				}})
			}
		}
		if containsAny(query, "提交", "申请", "submit") && !containsAny(query, "预览", "preview") {
			if _, allowed := available[ToolLeaveSubmit]; allowed {
				calls = append(calls, ToolCall{Code: ToolLeaveSubmit, Arguments: map[string]any{
					"leaveTypeCode": chooseLeaveType(query), "startAt": startAt, "endAt": endAt,
					"reason": strings.TrimSpace(request.Query),
				}})
			}
		}
	}
	return PlanResponse{ToolCalls: calls, Notes: "deterministic-mock"}, nil
}

func wantsBalance(lowered string) bool {
	return containsAny(lowered, "余额", "balance", "年假", "剩余", "额度")
}

func chooseLeaveType(lowered string) string {
	switch {
	case strings.Contains(lowered, "病假"):
		return "sick"
	case strings.Contains(lowered, "事假"):
		return "personal"
	case strings.Contains(lowered, "婚假"):
		return "marriage"
	case strings.Contains(lowered, "产假"):
		return "maternity"
	default:
		return "annual"
	}
}

func containsAny(lowered string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(lowered, needle) {
			return true
		}
	}
	return false
}
