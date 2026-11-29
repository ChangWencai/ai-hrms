package ai

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/payroll"
	"example.com/aihr/hrms/internal/platform/apperr"
)

var explicitCostMonth = regexp.MustCompile(`\b[0-9]{4}-(?:0[1-9]|1[0-2])\b`)

func mockDepartmentCostPeriod(query, referenceDate string) map[string]any {
	if months := explicitCostMonth.FindAllString(query, 3); len(months) == 1 || len(months) == 2 {
		return map[string]any{"fromMonth": months[0], "toMonth": months[len(months)-1]}
	}
	now, err := time.Parse(time.DateOnly, referenceDate)
	if err != nil {
		return nil
	}
	switch {
	case containsAny(query, "本季度", "这个季度", "this quarter"):
		firstMonth := ((int(now.Month())-1)/3)*3 + 1
		from := time.Date(now.Year(), time.Month(firstMonth), 1, 0, 0, 0, 0, time.UTC)
		return map[string]any{"fromMonth": from.Format("2006-01"), "toMonth": from.AddDate(0, 2, 0).Format("2006-01")}
	case containsAny(query, "本月", "this month"):
		month := now.Format("2006-01")
		return map[string]any{"fromMonth": month, "toMonth": month}
	default:
		return nil
	}
}

// HumanCapitalCostReader is the payroll-owned aggregate, not a payslip reader.
type HumanCapitalCostReader interface {
	HumanCapitalCost(ctx context.Context, fromMonth, toMonth string) (payroll.HumanCapitalCostReport, error)
}

// SetHumanCapitalCostReader wires the aggregate at application startup.
func (s *Service) SetHumanCapitalCostReader(reader HumanCapitalCostReader) {
	s.humanCapitalCost = reader
}

func (s *Service) departmentCostText(ctx context.Context, arguments map[string]any) (string, error) {
	if s.humanCapitalCost == nil {
		return "", apperr.DependencyUnavailable
	}
	from, _ := arguments["fromMonth"].(string)
	to, _ := arguments["toMonth"].(string)
	report, err := s.humanCapitalCost.HumanCapitalCost(ctx, from, to)
	if err != nil {
		return "", err
	}
	var result strings.Builder
	fmt.Fprintf(&result, "部门人力成本统计（%s 至 %s）：", report.From, report.To)
	if len(report.Departments) == 0 {
		result.WriteString("\n当前授权范围内没有可展示的部门汇总。")
	}
	for _, department := range report.Departments {
		fmt.Fprintf(&result, "\n- 部门 %s：应发合计 %s %s", department.DepartmentID, department.Gross, department.Currency)
	}
	type trendKey struct {
		departmentID string
		currency     string
	}
	trends := make(map[trendKey][]payroll.MonthlyDepartmentCost)
	for _, month := range report.Monthly {
		key := trendKey{departmentID: month.DepartmentID, currency: month.Currency}
		trends[key] = append(trends[key], month)
	}
	keys := make([]trendKey, 0, len(trends))
	for key := range trends {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].departmentID != keys[j].departmentID {
			return keys[i].departmentID < keys[j].departmentID
		}
		return keys[i].currency < keys[j].currency
	})
	for _, key := range keys {
		months := trends[key]
		if len(months) < 2 {
			continue
		}
		first, firstErr := strconv.ParseFloat(months[0].Gross, 64)
		last, lastErr := strconv.ParseFloat(months[len(months)-1].Gross, 64)
		if firstErr != nil || lastErr != nil {
			continue
		}
		switch {
		case last > first:
			fmt.Fprintf(&result, "\n- 部门 %s（%s）从 %s 的 %s 增至 %s 的 %s，整体上升。",
				key.departmentID, key.currency, months[0].Month, months[0].Gross, months[len(months)-1].Month, months[len(months)-1].Gross)
		case last < first:
			fmt.Fprintf(&result, "\n- 部门 %s（%s）从 %s 的 %s 降至 %s 的 %s，整体下降。",
				key.departmentID, key.currency, months[0].Month, months[0].Gross, months[len(months)-1].Month, months[len(months)-1].Gross)
		default:
			fmt.Fprintf(&result, "\n- 部门 %s（%s）首末可见月份均为 %s，整体持平。",
				key.departmentID, key.currency, months[0].Gross)
		}
	}
	fmt.Fprintf(&result, "\n\n统计口径：%s", report.Caliber)
	return result.String(), nil
}
