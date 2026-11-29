// Package analytics exposes the fixed HR metric catalog and scope-checked
// aggregate queries. It owns no tables: every number is computed by the domain
// that owns the data, and the analytics layer only composes and authorizes it.
package analytics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/ai"
	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/hr/recruitment"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// Metric codes exposed by the P0 catalog.
const (
	MetricHeadcount    = "workforce.headcount"
	MetricNewHires     = "workforce.new_hires"
	MetricExits        = "workforce.exits"
	MetricLeaveDays    = "attendance.leave_days"
	MetricPendingLeave = "attendance.pending_leave"
	// MetricAITokens reports model token consumption, required by PRD SAAS-004.
	MetricAITokens = "ai.tokens"
	// PRD 5.1 数据分析细分:人力成本、招聘漏斗、考勤异常。
	MetricPayrollCost           = "payroll.cost"
	MetricDepartmentPayrollCost = "payroll.cost_by_department"
	MetricRecruitmentPipeline   = "recruitment.pipeline"
	MetricAttendanceExceptions  = "attendance.exceptions"
)

// MetricDefinition describes one metric and how it is computed.
type MetricDefinition struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Dimension   string `json:"dimension"`
	Source      string `json:"source"`
	Permission  string `json:"permission"`
}

// Catalog is the fixed P0 metric catalog.
var Catalog = []MetricDefinition{
	{Code: MetricHeadcount, Name: "在职人数", Description: "当前在职员工数，按部门拆分", Unit: "人", Dimension: "department", Source: "employments, job_assignments", Permission: "analytics.metric.read"},
	{Code: MetricNewHires, Name: "入职人数", Description: "期间内入职人数，按月拆分", Unit: "人", Dimension: "month", Source: "employments", Permission: "analytics.metric.read"},
	{Code: MetricExits, Name: "离职人数", Description: "期间内离职人数，按月拆分", Unit: "人", Dimension: "month", Source: "employments", Permission: "analytics.metric.read"},
	{Code: MetricLeaveDays, Name: "请假时长", Description: "期间内请假折算天数，按假期类型拆分", Unit: "天", Dimension: "leave_type", Source: "leave_applications", Permission: "analytics.metric.read"},
	{Code: MetricPendingLeave, Name: "待审批请假", Description: "期间内仍待审批的请假申请数", Unit: "件", Dimension: "none", Source: "leave_applications", Permission: "analytics.metric.read"},
	{Code: MetricAITokens, Name: "AI Token 用量", Description: "期间内模型调用消耗的输入与输出 Token，按日拆分", Unit: "Token", Dimension: "day", Source: "ai_usage_records", Permission: "analytics.metric.read"},
	{Code: MetricPayrollCost, Name: "人力成本", Description: "期间内已发布工资单的应发合计，按月拆分", Unit: "元", Dimension: "month", Source: "payslips", Permission: "analytics.metric.read"},
	{Code: MetricDepartmentPayrollCost, Name: "部门人力成本", Description: "期间内已发布工资单的应发合计，按部门与币种拆分", Unit: "各币种", Dimension: "department", Source: "payslips, job_assignments", Permission: "analytics.metric.read"},
	{Code: MetricRecruitmentPipeline, Name: "招聘漏斗", Description: "进行中的招聘需求、申请、面试与 Offer 数量", Unit: "件", Dimension: "stage", Source: "requisitions, applications, interviews, offers", Permission: "analytics.metric.read"},
	{Code: MetricAttendanceExceptions, Name: "考勤异常", Description: "期间内迟到、早退、缺勤的日结果条数", Unit: "次", Dimension: "none", Source: "attendance_daily_results", Permission: "analytics.metric.read"},
}

// WorkforceSource is the employee aggregate surface.
type WorkforceSource interface {
	WorkforceStats(ctx context.Context, from, to time.Time) (employee.WorkforceStats, error)
}

// LeaveSource is the attendance aggregate surface.
type LeaveSource interface {
	LeaveStats(ctx context.Context, from, to time.Time) (attendance.LeaveStats, error)
}

// AIUsageSource aggregates model token consumption for the AI metric.
type AIUsageSource interface {
	UsageStats(ctx context.Context, from, to time.Time) (ai.UsageStats, error)
}

// PayrollSource aggregates payroll amounts for the cost metric.
type PayrollSource interface {
	PayrollCost(ctx context.Context, from, to time.Time) (payroll.CostStats, error)
}

type DepartmentPayrollCostSource interface {
	HumanCapitalCost(ctx context.Context, fromMonth, toMonth string) (payroll.HumanCapitalCostReport, error)
}

// RecruitmentSource aggregates the hiring funnel.
type RecruitmentSource interface {
	RecruitmentPipeline(ctx context.Context) (recruitment.PipelineStats, error)
}

// AttendanceSource aggregates attendance exceptions.
type AttendanceSource interface {
	AttendanceExceptionCount(ctx context.Context, from, to time.Time) (int, error)
}

// OrgDirectory resolves dimension labels.
type OrgDirectory interface {
	DepartmentName(ctx context.Context, tenantID, departmentID uint64) (string, bool)
}

// Options configures the analytics service.
type Options struct {
	Workforce             WorkforceSource
	Leave                 LeaveSource
	AIUsage               AIUsageSource
	Org                   OrgDirectory
	Payroll               PayrollSource
	Recruitment           RecruitmentSource
	Attendance            AttendanceSource
	DepartmentPayrollCost DepartmentPayrollCostSource
	Log                   *slog.Logger
}

// Service implements the metric catalog and aggregate queries.
type Service struct {
	workforce             WorkforceSource
	leave                 LeaveSource
	aiUsage               AIUsageSource
	org                   OrgDirectory
	payroll               PayrollSource
	recruitment           RecruitmentSource
	attendanceStats       AttendanceSource
	departmentPayrollCost DepartmentPayrollCostSource
	log                   *slog.Logger
}

// NewService builds the analytics service.
func NewService(options Options) (*Service, error) {
	if options.Workforce == nil || options.Leave == nil {
		return nil, errors.New("analytics requires the workforce and leave aggregate surfaces")
	}
	logger := options.Log
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		workforce: options.Workforce, leave: options.Leave, aiUsage: options.AIUsage, org: options.Org,
		payroll: options.Payroll, recruitment: options.Recruitment, attendanceStats: options.Attendance,
		departmentPayrollCost: options.DepartmentPayrollCost,
		log:                   logger,
	}, nil
}

// SetDepartmentPayrollCostSource wires the payroll-owned, permission-checked
// department aggregate after payroll services are initialized.
func (s *Service) SetDepartmentPayrollCostSource(source DepartmentPayrollCostSource) {
	s.departmentPayrollCost = source
}

// Catalog returns the fixed metric catalog.
func (s *Service) Catalog(ctx context.Context) ([]MetricDefinition, error) {
	if _, err := tenant.FromContext(ctx); err != nil {
		return nil, err
	}
	definitions := make([]MetricDefinition, len(Catalog))
	copy(definitions, Catalog)
	return definitions, nil
}

// QueryInput is one analytics query.
type QueryInput struct {
	Metrics  []string
	FromDate string
	ToDate   string
}

// Point is one series point.
type Point struct {
	Dimension      string `json:"dimension"`
	DimensionLabel string `json:"dimensionLabel"`
	Value          string `json:"value"`
	Unit           string `json:"unit"`
}

// MetricResult is the computed series of one metric.
type MetricResult struct {
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Unit           string  `json:"unit"`
	Dimension      string  `json:"dimension"`
	Total          string  `json:"total"`
	Points         []Point `json:"points"`
	CalculatedFrom string  `json:"calculatedFrom"`
	Caliber        string  `json:"caliber"`
}

// QueryResult is the response of one analytics query.
type QueryResult struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	Results []MetricResult `json:"results"`
}

// Query computes the requested metrics for the period.
func (s *Service) Query(ctx context.Context, input QueryInput) (QueryResult, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return QueryResult{}, err
	}
	if len(input.Metrics) == 0 {
		return QueryResult{}, apperr.Validation(apperr.FieldError{Field: "metrics", Code: "REQUIRED", Message: "至少选择一个指标。"})
	}
	if len(input.Metrics) > 10 {
		return QueryResult{}, apperr.Validation(apperr.FieldError{Field: "metrics", Code: "TOO_MANY", Message: "单次最多查询 10 个指标。"})
	}
	from, err := parseDate(input.FromDate, time.Now().UTC().AddDate(0, -3, 0))
	if err != nil {
		return QueryResult{}, apperr.Validation(apperr.FieldError{Field: "fromDate", Code: "INVALID_DATE", Message: "开始日期格式应为 YYYY-MM-DD。"})
	}
	to, err := parseDate(input.ToDate, time.Now().UTC())
	if err != nil {
		return QueryResult{}, apperr.Validation(apperr.FieldError{Field: "toDate", Code: "INVALID_DATE", Message: "结束日期格式应为 YYYY-MM-DD。"})
	}
	if to.Before(from) {
		return QueryResult{}, apperr.Validation(apperr.FieldError{Field: "toDate", Code: "INVALID_RANGE", Message: "结束日期不能早于开始日期。"})
	}
	result := QueryResult{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Results: []MetricResult{}}
	selected := make([]MetricDefinition, 0, len(input.Metrics))
	for _, code := range input.Metrics {
		definition, ok := definitionByCode(strings.TrimSpace(code))
		if !ok {
			return QueryResult{}, apperr.Validation(apperr.FieldError{Field: "metrics", Code: "UNKNOWN_METRIC", Message: "存在未定义的指标：" + code})
		}
		selected = append(selected, definition)
	}
	workforce, workforceErr := s.workforce.WorkforceStats(ctx, from, to)
	if workforceErr != nil {
		return QueryResult{}, apperr.From(workforceErr)
	}
	leave, leaveErr := s.leave.LeaveStats(ctx, from, to)
	if leaveErr != nil {
		return QueryResult{}, apperr.From(leaveErr)
	}
	var usage ai.UsageStats
	if metricSelected(selected, MetricAITokens) && s.aiUsage != nil {
		aggregated, usageErr := s.aiUsage.UsageStats(ctx, from, to)
		if usageErr != nil {
			return QueryResult{}, apperr.From(usageErr)
		}
		usage = aggregated
	}
	var departmentCosts *payroll.HumanCapitalCostReport
	if metricSelected(selected, MetricDepartmentPayrollCost) && s.departmentPayrollCost != nil {
		report, reportErr := s.departmentPayrollCost.HumanCapitalCost(ctx, from.Format("2006-01"), to.Format("2006-01"))
		if reportErr != nil {
			return QueryResult{}, apperr.From(reportErr)
		}
		departmentCosts = &report
	}
	for _, definition := range selected {
		result.Results = append(result.Results, s.compute(ctx, actor.TenantID, definition, workforce, leave, usage, departmentCosts, from, to))
	}
	return result, nil
}

func (s *Service) compute(ctx context.Context, tenantID uint64, definition MetricDefinition, workforce employee.WorkforceStats, leave attendance.LeaveStats, usage ai.UsageStats, departmentCosts *payroll.HumanCapitalCostReport, from, to time.Time) MetricResult {
	result := MetricResult{
		Code: definition.Code, Name: definition.Name, Unit: definition.Unit,
		Dimension: definition.Dimension, Points: []Point{},
		CalculatedFrom: "企业实时业务数据", Caliber: definition.Source,
	}
	switch definition.Code {
	case MetricHeadcount:
		total := 0
		departmentIDs := make([]uint64, 0, len(workforce.HeadcountByDepartment))
		for departmentID := range workforce.HeadcountByDepartment {
			departmentIDs = append(departmentIDs, departmentID)
		}
		sort.Slice(departmentIDs, func(i, j int) bool { return departmentIDs[i] < departmentIDs[j] })
		for _, departmentID := range departmentIDs {
			count := workforce.HeadcountByDepartment[departmentID]
			total += count
			label := "未分配部门"
			if s.org != nil {
				if name, ok := s.org.DepartmentName(ctx, tenantID, departmentID); ok {
					label = name
				}
			}
			result.Points = append(result.Points, Point{
				Dimension: dimensionKey("department", departmentID), DimensionLabel: label,
				Value: formatCount(count), Unit: definition.Unit,
			})
		}
		result.Total = formatCount(total)
	case MetricNewHires:
		result.Points, result.Total = monthPoints(workforce.HiresByMonth, definition.Unit)
	case MetricExits:
		result.Points, result.Total = monthPoints(workforce.ExitsByMonth, definition.Unit)
	case MetricLeaveDays:
		codes := make([]string, 0, len(leave.MinutesByLeaveType))
		for code := range leave.MinutesByLeaveType {
			codes = append(codes, code)
		}
		sort.Strings(codes)
		for _, code := range codes {
			label := leave.LeaveTypeNames[code]
			if label == "" {
				label = code
			}
			days := formatMinutesAsDays(leave.MinutesByLeaveType[code])
			result.Points = append(result.Points, Point{
				Dimension: "leave_type:" + code, DimensionLabel: label, Value: days, Unit: definition.Unit,
			})
		}
		result.Total = leave.TotalDays
	case MetricAITokens:
		for _, day := range usage.Daily {
			result.Points = append(result.Points, Point{
				Dimension: "day:" + day.Date, DimensionLabel: day.Date,
				Value: formatCount(int(day.InputTokens + day.OutputTokens)), Unit: definition.Unit,
			})
		}
		result.Total = formatCount(int(usage.InputTokens + usage.OutputTokens))
	case MetricPendingLeave:
		result.Total = formatCount(int(leave.PendingCount))
		result.Points = append(result.Points, Point{
			Dimension: "status:pending", DimensionLabel: "待审批", Value: formatCount(int(leave.PendingCount)), Unit: definition.Unit,
		})
	case MetricPayrollCost:
		if s.payroll == nil {
			result.Total = "0"
			result.CalculatedFrom = "未接入薪酬数据"
			return result
		}
		stats, statsErr := s.payroll.PayrollCost(ctx, from, to)
		if statsErr != nil {
			result.Total = "0"
			result.CalculatedFrom = "薪酬数据暂不可用"
			return result
		}
		result.Total = formatCents(stats.GrossCents)
		months := make([]string, 0, len(stats.ByMonthGrossCents))
		for month := range stats.ByMonthGrossCents {
			months = append(months, month)
		}
		sort.Strings(months)
		for _, month := range months {
			result.Points = append(result.Points, Point{Dimension: "month:" + month, DimensionLabel: month, Value: formatCents(stats.ByMonthGrossCents[month]), Unit: definition.Unit})
		}
		result.Caliber = fmt.Sprintf("已发布工资单 %d 份，按应发合计统计；不含单位承担的社保公积金", stats.PayslipCount)
	case MetricDepartmentPayrollCost:
		if departmentCosts == nil {
			result.Total = "0"
			result.CalculatedFrom = "未接入薪酬数据"
			return result
		}
		result.Total = "按部门与币种分组"
		result.CalculatedFrom = "薪酬领域人力成本聚合"
		result.Caliber = departmentCosts.Caliber
		for _, department := range departmentCosts.Departments {
			label := department.DepartmentID
			if departmentID, decodeErr := ids.Decode(ids.Department, department.DepartmentID); decodeErr == nil && s.org != nil {
				if name, ok := s.org.DepartmentName(ctx, tenantID, departmentID); ok {
					label = name
				}
			}
			result.Points = append(result.Points, Point{
				Dimension:      department.DepartmentID + ":" + department.Currency,
				DimensionLabel: label + " · " + department.Currency,
				Value:          department.Gross,
				Unit:           department.Currency,
			})
		}
	case MetricRecruitmentPipeline:
		if s.recruitment == nil {
			result.Total = "0"
			result.CalculatedFrom = "未接入招聘数据"
			return result
		}
		pipeline, pipelineErr := s.recruitment.RecruitmentPipeline(ctx)
		if pipelineErr != nil {
			result.Total = "0"
			result.CalculatedFrom = "招聘数据暂不可用"
			return result
		}
		result.Points = []Point{
			{Dimension: "stage:open", DimensionLabel: "招聘中需求", Value: formatCount(pipeline.OpenRequisitions), Unit: definition.Unit},
			{Dimension: "stage:applied", DimensionLabel: "申请", Value: formatCount(pipeline.Applications), Unit: definition.Unit},
			{Dimension: "stage:interview", DimensionLabel: "面试", Value: formatCount(pipeline.Interviews), Unit: definition.Unit},
			{Dimension: "stage:offer", DimensionLabel: "Offer", Value: formatCount(pipeline.Offers), Unit: definition.Unit},
		}
		result.Total = formatCount(pipeline.Applications)
		result.Caliber = "当前时点的漏斗快照，非区间累计"
	case MetricAttendanceExceptions:
		if s.attendanceStats == nil {
			result.Total = "0"
			result.CalculatedFrom = "未接入考勤数据"
			return result
		}
		count, countErr := s.attendanceStats.AttendanceExceptionCount(ctx, from, to)
		if countErr != nil {
			result.Total = "0"
			result.CalculatedFrom = "考勤数据暂不可用"
			return result
		}
		result.Total = formatCount(count)
		result.Caliber = "迟到、早退、缺勤的日结果条数之和"
	}
	return result
}

func monthPoints(counts map[string]int, unit string) ([]Point, string) {
	months := make([]string, 0, len(counts))
	for month := range counts {
		months = append(months, month)
	}
	sort.Strings(months)
	points := make([]Point, 0, len(months))
	total := 0
	for _, month := range months {
		total += counts[month]
		points = append(points, Point{Dimension: "month:" + month, DimensionLabel: month, Value: formatCount(counts[month]), Unit: unit})
	}
	return points, formatCount(total)
}

func dimensionKey(kind string, id uint64) string {
	return kind + ":" + formatUint(id)
}

func definitionByCode(code string) (MetricDefinition, bool) {
	for _, definition := range Catalog {
		if definition.Code == code {
			return definition, true
		}
	}
	return MetricDefinition{}, false
}

func parseDate(value string, fallback time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Date(fallback.Year(), fallback.Month(), fallback.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

// metricSelected reports whether one of the requested definitions is present.
func metricSelected(definitions []MetricDefinition, code string) bool {
	for _, definition := range definitions {
		if definition.Code == code {
			return true
		}
	}
	return false
}

// SetMetricSources wires the optional metric sources used by the payroll cost,
// recruitment pipeline and attendance exception metrics. They are injected
// after construction because those domains are initialised later.
func (s *Service) SetMetricSources(payrollSource PayrollSource, recruitmentSource RecruitmentSource, attendanceSource AttendanceSource) {
	s.payroll = payrollSource
	s.recruitment = recruitmentSource
	s.attendanceStats = attendanceSource
}

// formatCents renders integer cents as a decimal amount string.
func formatCents(value uint64) string {
	return fmt.Sprintf("%d.%02d", value/100, value%100)
}
