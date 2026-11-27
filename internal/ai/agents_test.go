package ai

import (
	"testing"
)

// TestRouteAgentsAttributesToolsToDomains 验证工具按领域归属到对应 Agent,
// HR Master 始终作为编排方参与。
func TestRouteAgentsAttributesToolsToDomains(t *testing.T) {
	tasks := routeAgents([]ToolCall{
		{Code: ToolLeaveBalance},
		{Code: ToolAttendanceExceptions},
		{Code: ToolPayslipSelf},
	})
	if len(tasks) < 2 {
		t.Fatalf("tasks = %+v", tasks)
	}
	if tasks[0].AgentCode != AgentHRMaster {
		t.Fatalf("first task must be orchestrator, got %s", tasks[0].AgentCode)
	}
	owners := map[string][]string{}
	for _, task := range tasks {
		owners[task.AgentCode] = task.Tools
	}
	if len(owners[AgentAttendance]) != 2 {
		t.Fatalf("attendance tools = %v", owners[AgentAttendance])
	}
	if len(owners[AgentPayroll]) != 1 {
		t.Fatalf("payroll tools = %v", owners[AgentPayroll])
	}
	// 跨两个领域执行时视为协作运行。
	if codes := CollaborativeAgentCodes(tasks); len(codes) != 2 {
		t.Fatalf("collaborative agents = %v", codes)
	}
}

// TestRouteAgentsSingleDomainIsNotCollaboration 验证单领域请求不标记为协作。
func TestRouteAgentsSingleDomainIsNotCollaboration(t *testing.T) {
	tasks := routeAgents([]ToolCall{{Code: ToolPerformanceSelf}})
	if codes := CollaborativeAgentCodes(tasks); len(codes) != 1 {
		t.Fatalf("collaborative agents = %v", codes)
	}
	found := false
	for _, task := range tasks {
		if task.AgentCode == AgentPerformance && len(task.Tools) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestOwnerAgentForToolFallsBackToEmployeeService 验证未归属领域的工具
// (如通用知识检索)由员工服务 Agent 承接,不会没有归属。
func TestOwnerAgentForToolFallsBackToEmployeeService(t *testing.T) {
	if owner := ownerAgentForTool(ToolKnowledgeSearch); owner != AgentEmployeeService {
		t.Fatalf("owner = %s", owner)
	}
	if owner := ownerAgentForTool(ToolTrainingRecommend); owner != AgentTraining {
		t.Fatalf("owner = %s", owner)
	}
}

// TestDomainAgentsCoverAllToolPrefixes 验证每个注册 Agent 的编码可解析,
// 且拓扑包含 PRD 要求的七个 Agent。
func TestDomainAgentsCoverAllToolPrefixes(t *testing.T) {
	agents := DomainAgents()
	if len(agents) != 7 {
		t.Fatalf("agents = %d, want 7", len(agents))
	}
	for _, agent := range agents {
		if _, ok := agentByCode(agent.Code); !ok {
			t.Fatalf("agent %s not resolvable", agent.Code)
		}
		if agent.Name == "" || agent.Scope == "" {
			t.Fatalf("agent %+v missing name or scope", agent)
		}
	}
}
