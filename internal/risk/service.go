// Package risk 实现主动风险提醒:从既有领域数据中聚合出带依据的风险项。
//
// 设计约束(来源:产品需求「AI 主动发现异常」):
//   - 每个风险项必须给出证据(具体数字)与不确定性说明,不能只给结论;
//   - 统计相关性不得表述为对个人的确定判断,因此措辞统一指向"记录/分布";
//   - 只读聚合,不修改任何领域数据,处置由负责人确认。
package risk

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/tenant"
)

// Risk codes reported by the scanner.
const (
	RiskDepartmentExitRate = "department_exit_rate"
	RiskAttendanceAnomaly  = "attendance_anomaly"
)

// Severity levels, highest first.
const (
	SeverityHigh   = "high"
	SeverityMedium = "medium"
	SeverityLow    = "low"
)

// WorkforceSource is the employee aggregate surface.
type WorkforceSource interface {
	WorkforceStats(ctx context.Context, from, to time.Time) (employee.WorkforceStats, error)
}

// AttendanceSource supplies tenant-wide daily results.
type AttendanceSource interface {
	ListExceptionResults(ctx context.Context, fromDate, toDate string) ([]attendance.DailyResultView, error)
}

// Directory resolves department labels.
type Directory interface {
	DepartmentName(ctx context.Context, tenantID, departmentID uint64) (string, bool)
}

// Evidence is one supporting datum behind a risk item.
type Evidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Item is one risk reminder.
type Item struct {
	RiskID      string     `json:"riskId"`
	Code        string     `json:"code"`
	Severity    string     `json:"severity"`
	Title       string     `json:"title"`
	SubjectType string     `json:"subjectType"`
	SubjectID   string     `json:"subjectId,omitempty"`
	SubjectName string     `json:"subjectName,omitempty"`
	Evidence    []Evidence `json:"evidence"`
	Suggestion  string     `json:"suggestion"`
	Uncertainty string     `json:"uncertainty"`
}

// ScanResult is the response of one scan.
type ScanResult struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Items []Item `json:"items"`
	Notes string `json:"notes"`
}

// Options configures the scan thresholds.
type Options struct {
	Workforce  WorkforceSource
	Attendance AttendanceSource
	Directory  Directory
	Now        func() time.Time
	// 离职率阈值(百分比):达到 high 记高,达到 medium 记中。
	ExitRateHigh   float64
	ExitRateMedium float64
	// 最小部门规模,样本太小不提示,避免把个别离职放大成"部门异常"。
	MinDepartmentHeadcount int
	// 考勤异常天数阈值。
	AttendanceDaysMedium int
	AttendanceDaysHigh   int
}

// Service aggregates risk items from domain data.
type Service struct {
	options Options
}

// NewService validates and builds the scanner.
func NewService(options Options) (*Service, error) {
	if options.Workforce == nil {
		return nil, apperr.Internal.WithDetail("risk workforce source required")
	}
	if options.Attendance == nil {
		return nil, apperr.Internal.WithDetail("risk attendance source required")
	}
	if options.Directory == nil {
		return nil, apperr.Internal.WithDetail("risk directory required")
	}
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	if options.ExitRateHigh <= 0 {
		options.ExitRateHigh = 20
	}
	if options.ExitRateMedium <= 0 {
		options.ExitRateMedium = 10
	}
	if options.MinDepartmentHeadcount <= 0 {
		options.MinDepartmentHeadcount = 5
	}
	if options.AttendanceDaysMedium <= 0 {
		options.AttendanceDaysMedium = 3
	}
	if options.AttendanceDaysHigh <= 0 {
		options.AttendanceDaysHigh = 5
	}
	return &Service{options: options}, nil
}

// ScanInput selects the observation window.
type ScanInput struct {
	From string
	To   string
}

// Scan computes the current risk reminders.
func (s *Service) Scan(ctx context.Context, input ScanInput) (ScanResult, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return ScanResult{}, apperr.From(err)
	}
	now := s.options.Now().UTC()
	to := truncateDate(now)
	if trimmed := strings.TrimSpace(input.To); trimmed != "" {
		parsed, parseErr := time.Parse("2006-01-02", trimmed)
		if parseErr != nil {
			return ScanResult{}, apperr.Validation(apperr.FieldError{Field: "to", Code: "INVALID_DATE", Message: "结束日期需为 YYYY-MM-DD。"})
		}
		to = parsed
	}
	from := to.AddDate(0, 0, -29)
	if trimmed := strings.TrimSpace(input.From); trimmed != "" {
		parsed, parseErr := time.Parse("2006-01-02", trimmed)
		if parseErr != nil {
			return ScanResult{}, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_DATE", Message: "开始日期需为 YYYY-MM-DD。"})
		}
		from = parsed
	}
	if from.After(to) {
		return ScanResult{}, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_PERIOD", Message: "开始日期不能晚于结束日期。"})
	}

	stats, err := s.options.Workforce.WorkforceStats(ctx, from, to.AddDate(0, 0, 1))
	if err != nil {
		return ScanResult{}, apperr.From(err)
	}
	items := make([]Item, 0, 8)
	items = append(items, s.departmentExitRisks(ctx, actor.TenantID, stats, from, to)...)

	results, err := s.options.Attendance.ListExceptionResults(ctx, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return ScanResult{}, apperr.From(err)
	}
	items = append(items, s.attendanceRisks(results, from, to)...)

	sort.SliceStable(items, func(i, j int) bool {
		if severityRank(items[i].Severity) != severityRank(items[j].Severity) {
			return severityRank(items[i].Severity) < severityRank(items[j].Severity)
		}
		return items[i].Title < items[j].Title
	})
	notes := "风险项只覆盖有数据支撑的两类信号;统计结果用于提示排查方向,不构成对个人的绩效或能力结论。"
	if len(items) == 0 {
		notes = "观察窗口内未发现达到阈值的风险信号。" + notes
	}
	return ScanResult{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Items: items, Notes: notes}, nil
}

// departmentExitRisks flags departments whose exit ratio is above threshold.
func (s *Service) departmentExitRisks(ctx context.Context, tenantID uint64, stats employee.WorkforceStats, from, to time.Time) []Item {
	if len(stats.ExitsByDepartment) == 0 {
		return nil
	}
	items := make([]Item, 0, len(stats.HeadcountByDepartment))
	for departmentID, headcount := range stats.HeadcountByDepartment {
		if headcount < s.options.MinDepartmentHeadcount {
			continue
		}
		// 只统计该部门自己的离职人数;未分配到部门的离职不进部门口径。
		departmentExits := stats.ExitsByDepartment[departmentID]
		if departmentExits == 0 {
			continue
		}
		rate := float64(departmentExits) / float64(headcount) * 100
		severity := ""
		switch {
		case rate >= s.options.ExitRateHigh:
			severity = SeverityHigh
		case rate >= s.options.ExitRateMedium:
			severity = SeverityMedium
		default:
			continue
		}
		name, _ := s.options.Directory.DepartmentName(ctx, tenantID, departmentID)
		items = append(items, Item{
			RiskID:      fmt.Sprintf("%s:%d", RiskDepartmentExitRate, departmentID),
			Code:        RiskDepartmentExitRate,
			Severity:    severity,
			Title:       fmt.Sprintf("%s 观察期内离职人数相对在编偏高", displayName(name)),
			SubjectType: "department",
			SubjectID:   fmt.Sprintf("%d", departmentID),
			SubjectName: displayName(name),
			Evidence: []Evidence{
				{Label: "观察期", Value: from.Format("2006-01-02") + " 至 " + to.Format("2006-01-02")},
				{Label: "部门在编", Value: fmt.Sprintf("%d 人", headcount)},
				{Label: "观察期离职", Value: fmt.Sprintf("%d 人", departmentExits)},
				{Label: "离职占比", Value: fmt.Sprintf("%.1f%%", rate)},
			},
			Suggestion:  "先核对离职与在编口径是否统计到部门,再结合岗位分布判断是否需要补充招聘或调整编制。",
			Uncertainty: "统计只反映人数比例,不区分主动与被动离职,也不代表该部门管理质量有问题;小样本时比例波动很大。",
		})
	}
	return items
}

// attendanceRisks flags employments with repeated attendance exceptions.
func (s *Service) attendanceRisks(results []attendance.DailyResultView, from, to time.Time) []Item {
	type tally struct {
		days, late, absent, early int
	}
	byEmployment := map[string]*tally{}
	for _, result := range results {
		if result.Status != "late" && result.Status != "absent" && result.Status != "early_leave" {
			continue
		}
		entry, ok := byEmployment[result.EmploymentID]
		if !ok {
			entry = &tally{}
			byEmployment[result.EmploymentID] = entry
		}
		entry.days++
		if result.LateMinutes > 0 {
			entry.late++
		}
		if result.AbsenceMinutes > 0 {
			entry.absent++
		}
		if result.EarlyLeaveMinutes > 0 {
			entry.early++
		}
	}
	items := make([]Item, 0, len(byEmployment))
	for employmentID, entry := range byEmployment {
		severity := ""
		switch {
		case entry.days >= s.options.AttendanceDaysHigh:
			severity = SeverityHigh
		case entry.days >= s.options.AttendanceDaysMedium:
			severity = SeverityMedium
		default:
			continue
		}
		items = append(items, Item{
			RiskID:      fmt.Sprintf("%s:%s", RiskAttendanceAnomaly, employmentID),
			Code:        RiskAttendanceAnomaly,
			Severity:    severity,
			Title:       "该员工在观察期内多次出现考勤异常记录",
			SubjectType: "employment",
			SubjectID:   employmentID,
			Evidence: []Evidence{
				{Label: "观察期", Value: from.Format("2006-01-02") + " 至 " + to.Format("2006-01-02")},
				{Label: "异常天数", Value: fmt.Sprintf("%d 天", entry.days)},
				{Label: "迟到次数", Value: fmt.Sprintf("%d 次", entry.late)},
				{Label: "早退次数", Value: fmt.Sprintf("%d 次", entry.early)},
				{Label: "缺勤次数", Value: fmt.Sprintf("%d 次", entry.absent)},
			},
			Suggestion:  "先与本人确认是否存在漏打卡、外勤或排班变更,必要时补办补卡或调整排班。",
			Uncertainty: "异常记录可能来自漏打卡或排班未同步,不等同于出勤态度问题;需人工核实后再处理。",
		})
	}
	return items
}

func displayName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "未命名部门"
	}
	return name
}

func severityRank(severity string) int {
	switch severity {
	case SeverityHigh:
		return 0
	case SeverityMedium:
		return 1
	default:
		return 2
	}
}

func truncateDate(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
