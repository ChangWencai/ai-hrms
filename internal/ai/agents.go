package ai

import "strings"

// 领域 Agent 编码。PRD 7.2 定义 HR Master Agent 负责意图澄清与路由,
// 其余领域 Agent 各自负责本领域的工具调用。
const (
	AgentHRMaster        = "hr_master"
	AgentEmployee        = "employee_agent"
	AgentAttendance      = "attendance_agent"
	AgentEmployeeService = "employee_service_agent"
	AgentPayroll         = "payroll_agent"
	AgentPerformance     = "performance_agent"
	AgentTraining        = "training_agent"
)

// DomainAgent describes one collaborating agent and the tools it owns.
type DomainAgent struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Scope string `json:"scope"`
	// ToolPrefixes lists tool code prefixes owned by this agent. An empty list
	// means the agent only orchestrates and never executes a tool itself.
	ToolPrefixes []string `json:"-"`
}

// domainAgents is the fixed collaboration topology.
var domainAgents = []DomainAgent{
	{Code: AgentHRMaster, Name: "HR 主控 Agent", Scope: "意图澄清、跨领域拆分与结果汇总"},
	{Code: AgentEmployee, Name: "员工 Agent", Scope: "员工档案与入转离流程", ToolPrefixes: []string{"employee."}},
	{Code: AgentAttendance, Name: "考勤 Agent", Scope: "假期余额、考勤记录与请假申请", ToolPrefixes: []string{"attendance."}},
	{Code: AgentEmployeeService, Name: "员工服务 Agent", Scope: "制度咨询与本人自助", ToolPrefixes: []string{"knowledge.", "notification."}},
	{Code: AgentPayroll, Name: "薪酬 Agent", Scope: "工资单与薪酬查询", ToolPrefixes: []string{"payroll."}},
	{Code: AgentPerformance, Name: "绩效 Agent", Scope: "绩效评价与目标面谈", ToolPrefixes: []string{"performance."}},
	{Code: AgentTraining, Name: "培训 Agent", Scope: "培训报名、课程推荐与总结", ToolPrefixes: []string{"training."}},
}

// DomainAgents returns the collaboration topology.
func DomainAgents() []DomainAgent {
	result := make([]DomainAgent, len(domainAgents))
	copy(result, domainAgents)
	return result
}

// agentByCode resolves one agent definition.
func agentByCode(code string) (DomainAgent, bool) {
	for _, agent := range domainAgents {
		if agent.Code == code {
			return agent, true
		}
	}
	return DomainAgent{}, false
}

// AgentTaskView is one collaborating agent's share of a run.
type AgentTaskView struct {
	AgentCode string   `json:"agentCode"`
	AgentName string   `json:"agentName"`
	Scope     string   `json:"scope,omitempty"`
	Tools     []string `json:"tools"`
}

// routeAgents attributes planned tool calls to the domain agents that own them.
//
// HR Master Agent always participates as the orchestrator; when the plan spans
// more than one domain, the returned slice describes the collaboration
// explicitly so the run stays auditable.
func routeAgents(calls []ToolCall) []AgentTaskView {
	owned := map[string][]string{}
	order := make([]string, 0, 4)
	for _, call := range calls {
		agentCode := ownerAgentForTool(call.Code)
		if _, seen := owned[agentCode]; !seen {
			order = append(order, agentCode)
		}
		owned[agentCode] = append(owned[agentCode], call.Code)
	}
	tasks := make([]AgentTaskView, 0, len(order)+1)
	master, _ := agentByCode(AgentHRMaster)
	tasks = append(tasks, AgentTaskView{AgentCode: master.Code, AgentName: master.Name, Scope: master.Scope, Tools: []string{}})
	for _, agentCode := range order {
		agent, ok := agentByCode(agentCode)
		if !ok {
			continue
		}
		tasks = append(tasks, AgentTaskView{
			AgentCode: agent.Code, AgentName: agent.Name, Scope: agent.Scope, Tools: owned[agentCode],
		})
	}
	return tasks
}

// ownerAgentForTool resolves which domain agent owns a tool code.
func ownerAgentForTool(toolCode string) string {
	for _, agent := range domainAgents {
		for _, prefix := range agent.ToolPrefixes {
			if strings.HasPrefix(toolCode, prefix) {
				return agent.Code
			}
		}
	}
	// 未归属具体领域的工具(如通用查询)由员工服务 Agent 承接。
	return AgentEmployeeService
}

// CollaborativeAgentCodes lists the agents that actually execute a tool in this run.
func CollaborativeAgentCodes(tasks []AgentTaskView) []string {
	codes := make([]string, 0, len(tasks))
	for _, task := range tasks {
		if len(task.Tools) == 0 {
			continue
		}
		codes = append(codes, task.AgentCode)
	}
	return codes
}
