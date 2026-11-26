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
	return []ToolSpec{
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
			Code: ToolLeavePreview, DisplayName: "请假预览", Description: "计算请假天数与余额，不创建申请",
			PermissionCode: "attendance.leave.create_self", RiskLevel: RiskL2,
			InputSchema: map[string]any{"leaveTypeCode": "string", "startAt": "string", "endAt": "string"},
		},
		{
			Code: ToolLeaveSubmit, DisplayName: "提交请假申请", Description: "创建请假申请并预占额度，须用户确认后执行",
			PermissionCode: "attendance.leave.create_self", RiskLevel: RiskL3,
			InputSchema: map[string]any{"leaveTypeCode": "string", "startAt": "string", "endAt": "string", "reason": "string"},
		},
	}
}

// ToolCall is one planned tool invocation.
type ToolCall struct {
	Code      string
	Arguments map[string]any
}

// PlanRequest is the model input for one run step.
type PlanRequest struct {
	Query    string
	Evidence []string
	Memories []string
	Tools    []ToolSpec
	History  []string
}

// PlanResponse is the model plan for the run.
type PlanResponse struct {
	ToolCalls []ToolCall
	Notes     string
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
