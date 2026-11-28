// Package permission defines the platform permission catalog and the default
// role templates. Codes are stable identifiers; role templates only describe
// default working scopes and never replace server-side authorization.
package permission

// Code is a stable permission identifier.
type Code string

// Permission codes used by the MVP surface.
const (
	TenantSettingsRead  Code = "tenant.settings.read"
	TenantSettingsWrite Code = "tenant.settings.write"
	TenantMemberRead    Code = "tenant.member.read"
	TenantMemberWrite   Code = "tenant.member.write"
	TenantRoleRead      Code = "tenant.role.read"
	TenantRoleWrite     Code = "tenant.role.write"
	TenantAuditRead     Code = "tenant.audit.read"
	TenantAIConfigRead  Code = "tenant.ai_config.read"
	TenantAIConfigWrite Code = "tenant.ai_config.write"

	PlatformTenantRead   Code = "platform.tenant.read"
	PlatformTenantManage Code = "platform.tenant.manage"
	PlatformUsageRead    Code = "platform.usage.read"
	// SaaS 套餐与订阅(PRD 2.3 商业目标)。
	PlatformPlanRead           Code = "platform.plan.read"
	PlatformPlanManage         Code = "platform.plan.manage"
	PlatformSubscriptionManage Code = "platform.subscription.manage"
	TenantSubscriptionRead     Code = "tenant.subscription.read"
	TenantSubscriptionWrite    Code = "tenant.subscription.write"
	// SaaS 账单(PRD 5.1 一级菜单「SaaS 管理:租户、套餐、订阅、账单、用量」)。
	PlatformInvoiceRead   Code = "platform.invoice.read"
	PlatformInvoiceManage Code = "platform.invoice.manage"
	TenantInvoiceRead     Code = "tenant.invoice.read"
	// 外部系统集成(PRD P2 外部系统集成):出站 Webhook 订阅。
	IntegrationWebhookRead  Code = "integration.webhook.read"
	IntegrationWebhookWrite Code = "integration.webhook.write"

	OrgLegalEntityRead  Code = "org.legal_entity.read"
	OrgLegalEntityWrite Code = "org.legal_entity.write"
	OrgDepartmentRead   Code = "org.department.read"
	OrgDepartmentWrite  Code = "org.department.write"
	OrgPositionRead     Code = "org.position.read"
	OrgPositionWrite    Code = "org.position.write"
	OrgJobLevelRead     Code = "org.job_level.read"
	OrgJobLevelWrite    Code = "org.job_level.write"

	EmployeeProfileRead      Code = "employee.profile.read"
	EmployeeProfileWrite     Code = "employee.profile.write"
	EmployeeSelfRead         Code = "employee.self.read"
	EmployeePhoneRead        Code = "employee.phone.read"
	EmployeeSensitiveRead    Code = "employee.sensitive.read"
	EmployeeDocumentRead     Code = "employee.document.read"
	EmployeeDocumentWrite    Code = "employee.document.write"
	EmployeeLifecycleRead    Code = "employee.lifecycle.read"
	EmployeeLifecycleManage  Code = "employee.lifecycle.manage"
	EmployeeLifecycleApprove Code = "employee.lifecycle.approve"
	EmployeeContractRead     Code = "employee.contract.read"
	EmployeeContractWrite    Code = "employee.contract.write"

	RecruitmentRequisitionRead  Code = "recruitment.requisition.read"
	RecruitmentRequisitionWrite Code = "recruitment.requisition.write"
	RecruitmentCandidateRead    Code = "recruitment.candidate.read"
	RecruitmentCandidateWrite   Code = "recruitment.candidate.write"

	AttendancePolicyRead        Code = "attendance.policy.read"
	AttendancePolicyWrite       Code = "attendance.policy.write"
	AttendanceRecordRead        Code = "attendance.record.read"
	AttendanceRecordReadSelf    Code = "attendance.record.read_self"
	AttendanceLeaveTypeRead     Code = "attendance.leave_type.read"
	AttendanceLeaveTypeWrite    Code = "attendance.leave_type.write"
	AttendanceLeaveRead         Code = "attendance.leave.read"
	AttendanceLeaveReadSelf     Code = "attendance.leave.read_self"
	AttendanceLeaveCreate       Code = "attendance.leave.create_self"
	AttendanceLeaveApprove      Code = "attendance.leave.approve"
	AttendanceBalanceManage     Code = "attendance.leave.balance.manage"
	AttendanceOvertimeRead      Code = "attendance.overtime.read"
	AttendanceOvertimeCreate    Code = "attendance.overtime.create_self"
	AttendanceOvertimeApprove   Code = "attendance.overtime.approve"
	AttendanceTripRead          Code = "attendance.trip.read"
	AttendanceTripCreate        Code = "attendance.trip.create_self"
	AttendanceTripApprove       Code = "attendance.trip.approve"
	AttendanceAdjustmentRead    Code = "attendance.adjustment.read"
	AttendanceAdjustmentCreate  Code = "attendance.adjustment.create_self"
	AttendanceAdjustmentApprove Code = "attendance.adjustment.approve"
	AttendanceShiftRead         Code = "attendance.shift.read"
	AttendanceShiftWrite        Code = "attendance.shift.write"
	AttendanceScheduleRead      Code = "attendance.schedule.read"
	AttendanceScheduleWrite     Code = "attendance.schedule.write"
	AttendancePunchCreate       Code = "attendance.punch.create_self"

	WorkflowTemplateRead  Code = "workflow.template.read"
	WorkflowTemplateWrite Code = "workflow.template.write"
	WorkflowInstanceRead  Code = "workflow.instance.read"
	WorkflowTaskRead      Code = "workflow.task.read"
	WorkflowTaskAct       Code = "workflow.task.act"
	WorkflowStartRecover  Code = "workflow.start.recover"

	KnowledgeBaseRead      Code = "knowledge.base.read"
	KnowledgeBaseWrite     Code = "knowledge.base.write"
	KnowledgeDocumentRead  Code = "knowledge.document.read"
	KnowledgeDocumentWrite Code = "knowledge.document.write"

	AIUse              Code = "ai.use"
	AIAuditRead        Code = "ai.audit.read"
	AIEvaluationManage Code = "ai.evaluation.manage"
	AIMemorySelf       Code = "ai.memory.manage"

	AnalyticsMetricRead Code = "analytics.metric.read"
	// AnalyticsRiskRead 允许查看主动风险提醒(只读,聚合数据)。
	AnalyticsRiskRead Code = "analytics.risk.read"

	PayrollRecordRead  Code = "payroll.record.read"
	PayrollPayslipSelf Code = "payroll.payslip.read_self"
	PayrollManage      Code = "payroll.manage"

	PerformanceReviewRead  Code = "performance.review.read"
	PerformanceReviewWrite Code = "performance.review.write"
	TrainingCourseRead     Code = "training.course.read"
	TrainingCourseWrite    Code = "training.course.write"

	NotificationRead Code = "notification.read"
)

// Definition describes one catalog entry published by the platform.
type Definition struct {
	Code         Code
	Resource     string
	Action       string
	Description  string
	TenantManage bool
}

// Catalog is the platform permission catalog. Ordering is stable.
var Catalog = []Definition{
	{TenantSettingsRead, "tenant.settings", "read", "读取企业设置", true},
	{TenantSettingsWrite, "tenant.settings", "write", "维护企业设置", true},
	{TenantMemberRead, "tenant.member", "read", "查看企业成员", true},
	{TenantMemberWrite, "tenant.member", "write", "邀请、停用成员并分配角色", true},
	{TenantRoleRead, "tenant.role", "read", "查看角色与数据范围", true},
	{TenantRoleWrite, "tenant.role", "write", "维护角色、权限与数据范围", true},
	{TenantAuditRead, "tenant.audit", "read", "查询脱敏审计摘要", true},
	{TenantAIConfigRead, "tenant.ai_config", "read", "查看 AI 配置", true},
	{TenantAIConfigWrite, "tenant.ai_config", "write", "维护 AI 模型配置与开关", true},
	{PlatformTenantRead, "platform.tenant", "read", "查看租户状态", false},
	{PlatformTenantManage, "platform.tenant", "manage", "管理租户生命周期", false},
	{PlatformUsageRead, "platform.usage", "read", "查看平台用量", false},
	{PlatformPlanRead, "platform.plan", "read", "查看套餐目录", true},
	{PlatformPlanManage, "platform.plan", "manage", "维护套餐", true},
	{PlatformSubscriptionManage, "platform.subscription", "manage", "管理租户订阅", true},
	{TenantSubscriptionRead, "tenant.subscription", "read", "查看企业订阅", true},
	{TenantSubscriptionWrite, "tenant.subscription", "write", "配置企业订阅与续费", true},
	{PlatformInvoiceRead, "platform.invoice", "read", "查看 SaaS 账单", true},
	{PlatformInvoiceManage, "platform.invoice", "manage", "生成与维护 SaaS 账单", true},
	{TenantInvoiceRead, "tenant.invoice", "read", "查看企业账单", true},
	{IntegrationWebhookRead, "integration.webhook", "read", "查看外部集成订阅", true},
	{IntegrationWebhookWrite, "integration.webhook", "write", "配置外部集成订阅", true},
	{OrgLegalEntityRead, "org.legal_entity", "read", "查看法人主体", true},
	{OrgLegalEntityWrite, "org.legal_entity", "write", "维护法人主体", true},
	{OrgDepartmentRead, "org.department", "read", "查看组织部门", true},
	{OrgDepartmentWrite, "org.department", "write", "维护组织部门", true},
	{OrgPositionRead, "org.position", "read", "查看岗位目录", true},
	{OrgPositionWrite, "org.position", "write", "维护岗位目录", true},
	{OrgJobLevelRead, "org.job_level", "read", "查看职级目录", true},
	{OrgJobLevelWrite, "org.job_level", "write", "维护职级目录", true},
	{EmployeeProfileRead, "employee.profile", "read", "查看员工档案", true},
	{EmployeeProfileWrite, "employee.profile", "write", "维护员工档案", true},
	{EmployeeSelfRead, "employee.self", "read", "查看本人档案", false},
	{EmployeePhoneRead, "employee.phone", "read", "查看员工联系电话", true},
	{EmployeeSensitiveRead, "employee.sensitive", "read", "查看加密敏感档案字段", true},
	{EmployeeDocumentRead, "employee.document", "read", "查看员工合同与附件", true},
	{EmployeeDocumentWrite, "employee.document", "write", "签发与管理员工证明材料", true},
	{EmployeeLifecycleRead, "employee.lifecycle", "read", "查看入转离办理", true},
	{EmployeeLifecycleManage, "employee.lifecycle", "manage", "办理员工入转离", true},
	{EmployeeLifecycleApprove, "employee.lifecycle", "approve", "审批员工入转离", true},
	{EmployeeContractRead, "employee.contract", "read", "查看合同", true},
	{EmployeeContractWrite, "employee.contract", "write", "维护合同", true},
	{RecruitmentRequisitionRead, "recruitment.requisition", "read", "查看招聘需求", true},
	{RecruitmentRequisitionWrite, "recruitment.requisition", "write", "维护招聘需求", true},
	{RecruitmentCandidateRead, "recruitment.candidate", "read", "查看候选人", true},
	{RecruitmentCandidateWrite, "recruitment.candidate", "write", "维护候选人", true},
	{AttendancePolicyRead, "attendance.policy", "read", "查看考勤规则", true},
	{AttendancePolicyWrite, "attendance.policy", "write", "维护考勤规则", true},
	{AttendanceRecordRead, "attendance.record", "read", "查看考勤记录", true},
	{AttendanceRecordReadSelf, "attendance.record", "read_self", "查看本人考勤结果", false},
	{AttendanceLeaveTypeRead, "attendance.leave_type", "read", "查看假期类型", true},
	{AttendanceLeaveTypeWrite, "attendance.leave_type", "write", "维护假期类型", true},
	{AttendanceLeaveRead, "attendance.leave", "read", "查看授权范围请假", true},
	{AttendanceLeaveReadSelf, "attendance.leave", "read_self", "查看本人假期余额与申请", false},
	{AttendanceLeaveCreate, "attendance.leave", "create_self", "预览和提交本人请假", false},
	{AttendanceLeaveApprove, "attendance.leave", "approve", "处理受派请假审批", true},
	{AttendanceBalanceManage, "attendance.leave.balance", "manage", "授予或调整假期额度", true},
	{AttendanceOvertimeRead, "attendance.overtime", "read", "查看加班申请", true},
	{AttendanceOvertimeCreate, "attendance.overtime", "create_self", "提交本人加班申请", false},
	{AttendanceOvertimeApprove, "attendance.overtime", "approve", "审批加班申请", true},
	{AttendanceTripRead, "attendance.trip", "read", "查看出差申请", true},
	{AttendanceTripCreate, "attendance.trip", "create_self", "提交本人出差申请", false},
	{AttendanceTripApprove, "attendance.trip", "approve", "审批出差申请", true},
	{AttendanceAdjustmentRead, "attendance.adjustment", "read", "查看补卡申请", true},
	{AttendanceAdjustmentCreate, "attendance.adjustment", "create_self", "提交本人补卡申请", false},
	{AttendanceAdjustmentApprove, "attendance.adjustment", "approve", "审批补卡申请", true},
	{AttendanceShiftRead, "attendance.shift", "read", "查看班次", true},
	{AttendanceShiftWrite, "attendance.shift", "write", "维护班次", true},
	{AttendanceScheduleRead, "attendance.schedule", "read", "查看排班", true},
	{AttendanceScheduleWrite, "attendance.schedule", "write", "维护排班", true},
	{AttendancePunchCreate, "attendance.punch", "create_self", "本人打卡", false},
	{WorkflowTemplateRead, "workflow.template", "read", "查看流程模板", true},
	{WorkflowTemplateWrite, "workflow.template", "write", "维护流程模板", true},
	{WorkflowInstanceRead, "workflow.instance", "read", "查看流程实例", true},
	{WorkflowTaskRead, "workflow.task", "read", "查看待办任务", true},
	{WorkflowTaskAct, "workflow.task", "act", "处理待办任务（同意、驳回）", true},
	{WorkflowStartRecover, "workflow.start", "recover", "重试流程启动", true},
	{KnowledgeBaseRead, "knowledge.base", "read", "查看知识库", true},
	{KnowledgeBaseWrite, "knowledge.base", "write", "维护知识库", true},
	{KnowledgeDocumentRead, "knowledge.document", "read", "检索并阅读授权知识文档", true},
	{KnowledgeDocumentWrite, "knowledge.document", "write", "上传、发布和撤权知识文档", true},
	{AIUse, "ai", "use", "使用 AI 工作台", true},
	{AIAuditRead, "ai.audit", "read", "查看 AI 运行审计", true},
	{AIEvaluationManage, "ai.evaluation", "manage", "运行与登记 AI 评测", true},
	{AIMemorySelf, "ai.memory", "manage", "管理本人偏好记忆", false},
	{AnalyticsMetricRead, "analytics.metric", "read", "查询授权指标", true},
	{AnalyticsRiskRead, "analytics.risk", "read", "查看主动风险提醒", true},
	{PayrollRecordRead, "payroll.record", "read", "查看薪酬档案与核算", true},
	{PayrollPayslipSelf, "payroll.payslip", "read_self", "查看本人工资单", false},
	{PayrollManage, "payroll", "manage", "维护薪酬与核算", true},
	{PerformanceReviewRead, "performance.review", "read", "查看绩效评价", true},
	{PerformanceReviewWrite, "performance.review", "write", "维护绩效评价", true},
	{TrainingCourseRead, "training.course", "read", "查看培训课程", true},
	{TrainingCourseWrite, "training.course", "write", "维护培训课程", true},
	{NotificationRead, "notification", "read", "查看本人通知", false},
}

var byCode = func() map[Code]Definition {
	result := make(map[Code]Definition, len(Catalog))
	for _, definition := range Catalog {
		result[definition.Code] = definition
	}
	return result
}()

// Lookup returns the catalog definition for a code.
func Lookup(code Code) (Definition, bool) {
	definition, ok := byCode[code]
	return definition, ok
}

// Codes returns every catalog code in catalog order.
func Codes() []Code {
	result := make([]Code, 0, len(Catalog))
	for _, definition := range Catalog {
		result = append(result, definition.Code)
	}
	return result
}

// TenantManageableCodes lists permission codes a tenant administrator may grant.
func TenantManageableCodes() []Code {
	result := make([]Code, 0, len(Catalog))
	for _, definition := range Catalog {
		if definition.TenantManage {
			result = append(result, definition.Code)
		}
	}
	return result
}

// DataScope describes the row-level range granted to a role.
type DataScope string

// String renders the scope value.
func (d DataScope) String() string { return string(d) }

const (
	ScopeSelf         DataScope = "self"
	ScopeDepartment   DataScope = "department"
	ScopeOrganization DataScope = "organization"
	ScopeTenant       DataScope = "tenant"
)

// RoleTemplate defines a default tenant role.
type RoleTemplate struct {
	Code        string
	Name        string
	Description string
	Permissions []Code
	DataScopes  map[string]DataScope
}

// DataScopeResourceEmployee is the default data-scoped resource code.
const DataScopeResourceEmployee = "employee"

// RoleTemplates are created for every tenant on registration.
var RoleTemplates = []RoleTemplate{
	{
		Code: "owner", Name: "企业所有者", Description: "租户所有者，拥有全部租户管理能力",
		Permissions: TenantManageableCodes(),
		DataScopes:  map[string]DataScope{DataScopeResourceEmployee: ScopeTenant},
	},
	{
		Code: "tenant_admin", Name: "企业管理员", Description: "负责企业日常配置与成员管理",
		Permissions: []Code{
			TenantSettingsRead, TenantSettingsWrite, TenantMemberRead, TenantMemberWrite,
			TenantRoleRead, TenantRoleWrite, TenantAuditRead, TenantAIConfigRead, TenantAIConfigWrite,
			OrgLegalEntityRead, OrgLegalEntityWrite, OrgDepartmentRead, OrgDepartmentWrite,
			OrgPositionRead, OrgPositionWrite, OrgJobLevelRead, OrgJobLevelWrite,
			EmployeeProfileRead, EmployeeLifecycleRead, EmployeeLifecycleManage, EmployeeLifecycleApprove,
			AttendancePolicyRead, AttendancePolicyWrite, AttendanceLeaveTypeRead, AttendanceLeaveTypeWrite,
			AttendanceLeaveRead, AttendanceRecordRead,
			AttendanceOvertimeRead, AttendanceOvertimeApprove, AttendanceTripRead, AttendanceTripApprove,
			AttendanceAdjustmentRead, AttendanceAdjustmentApprove,
			AttendanceShiftRead, AttendanceShiftWrite, AttendanceScheduleRead, AttendanceScheduleWrite,
			WorkflowTemplateRead, WorkflowTemplateWrite, WorkflowInstanceRead, WorkflowTaskRead, WorkflowTaskAct,
			KnowledgeBaseRead, KnowledgeBaseWrite, KnowledgeDocumentRead, KnowledgeDocumentWrite,
			AIUse, AIAuditRead, AIEvaluationManage, AnalyticsMetricRead, NotificationRead,
		},
		DataScopes: map[string]DataScope{DataScopeResourceEmployee: ScopeTenant},
	},
	{
		Code: "hr_admin", Name: "HR 管理员", Description: "负责员工、组织、假勤与知识库业务",
		Permissions: []Code{
			TenantSettingsRead, TenantMemberRead, TenantAuditRead,
			OrgLegalEntityRead, OrgDepartmentRead, OrgDepartmentWrite, OrgPositionRead, OrgPositionWrite,
			OrgJobLevelRead, OrgJobLevelWrite,
			EmployeeProfileRead, EmployeeProfileWrite, EmployeePhoneRead, EmployeeSensitiveRead,
			EmployeeDocumentRead, EmployeeDocumentWrite, EmployeeLifecycleRead, EmployeeLifecycleManage,
			EmployeeContractRead, EmployeeContractWrite,
			RecruitmentRequisitionRead, RecruitmentRequisitionWrite, RecruitmentCandidateRead, RecruitmentCandidateWrite,
			AttendancePolicyRead, AttendanceRecordRead, AttendanceLeaveTypeRead, AttendanceLeaveTypeWrite,
			AttendanceLeaveRead, AttendanceLeaveApprove, AttendanceBalanceManage,
			AttendanceOvertimeRead, AttendanceOvertimeApprove, AttendanceTripRead, AttendanceTripApprove,
			AttendanceAdjustmentRead, AttendanceAdjustmentApprove,
			AttendanceShiftRead, AttendanceShiftWrite, AttendanceScheduleRead, AttendanceScheduleWrite,
			WorkflowTemplateRead, WorkflowInstanceRead, WorkflowTaskRead, WorkflowTaskAct, WorkflowStartRecover,
			KnowledgeBaseRead, KnowledgeBaseWrite, KnowledgeDocumentRead, KnowledgeDocumentWrite,
			AIUse, AIAuditRead, AIEvaluationManage, AnalyticsMetricRead, NotificationRead,
		},
		DataScopes: map[string]DataScope{DataScopeResourceEmployee: ScopeTenant},
	},
	{
		Code: "hr_specialist", Name: "HR 专员", Description: "按授权范围办理具体 HR 业务",
		Permissions: []Code{
			OrgDepartmentRead, OrgPositionRead,
			EmployeeProfileRead, EmployeeLifecycleRead, EmployeeLifecycleManage, EmployeeDocumentRead, EmployeeDocumentWrite,
			AttendanceRecordRead, AttendanceLeaveRead, AttendanceLeaveApprove,
			AttendanceOvertimeRead, AttendanceOvertimeApprove, AttendanceTripRead, AttendanceTripApprove,
			AttendanceAdjustmentRead, AttendanceAdjustmentApprove,
			AttendanceShiftRead, AttendanceScheduleRead, AttendanceScheduleWrite,
			WorkflowInstanceRead, WorkflowTaskRead, WorkflowTaskAct,
			KnowledgeDocumentRead, AIUse, NotificationRead,
		},
		DataScopes: map[string]DataScope{DataScopeResourceEmployee: ScopeDepartment},
	},
	{
		Code: "manager", Name: "部门经理", Description: "管理授权团队并处理受派审批",
		Permissions: []Code{
			OrgDepartmentRead, EmployeeProfileRead, EmployeePhoneRead,
			AttendanceRecordRead, AttendanceLeaveRead, AttendanceLeaveApprove,
			WorkflowInstanceRead, WorkflowTaskRead, WorkflowTaskAct, KnowledgeDocumentRead,
			AnalyticsMetricRead, AIUse, NotificationRead,
		},
		DataScopes: map[string]DataScope{DataScopeResourceEmployee: ScopeDepartment},
	},
	{
		Code: "employee", Name: "普通员工", Description: "本人档案、假勤与自助服务",
		Permissions: []Code{
			EmployeeSelfRead, AttendanceLeaveReadSelf, AttendanceLeaveCreate, AttendanceLeaveRead,
			AttendanceOvertimeCreate, AttendanceOvertimeRead, AttendanceTripCreate, AttendanceTripRead,
			AttendanceAdjustmentCreate, AttendanceAdjustmentRead, AttendanceRecordRead,
			AttendanceRecordReadSelf, AttendancePunchCreate,
			PayrollPayslipSelf, KnowledgeDocumentRead, WorkflowTaskRead, WorkflowTaskAct, AIMemorySelf, AIUse, NotificationRead,
		},
		DataScopes: map[string]DataScope{DataScopeResourceEmployee: ScopeSelf},
	},
}

// TemplateByCode returns a role template by stable code.
func TemplateByCode(code string) (RoleTemplate, bool) {
	for _, template := range RoleTemplates {
		if template.Code == code {
			return template, true
		}
	}
	return RoleTemplate{}, false
}

// ReconciliationGrants lists permissions that an existing tenant role receives
// when it already holds the source permission. Role templates only apply when a
// tenant is created, so a newly introduced catalog code must be backfilled for
// tenants that already exist; otherwise a stricter requirement would break
// approvals for every existing customer.
var ReconciliationGrants = []struct {
	Source  Code
	Granted Code
}{
	{Source: WorkflowTaskRead, Granted: WorkflowTaskAct},
	{Source: EmployeeDocumentRead, Granted: EmployeeDocumentWrite},
	{Source: AIAuditRead, Granted: AIEvaluationManage},
}
