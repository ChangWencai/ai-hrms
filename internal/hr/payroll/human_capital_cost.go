package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"math/bits"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/authz"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
)

const CostCaliber = "统计已审批且已发布的工资单应发金额；同一用工关系同月取批次号最大的已发布记录，归入核算期末的主部门。按月、部门和币种分组，少于 3 名员工的分组不计入跨月合计。未匹配主部门的工资单及单位承担的社保公积金不计入。"

// CostDirectory returns scoped historical department assignments. Payroll
// uses these only inside the aggregate and never exposes employment rows.
type CostDirectory interface {
	PayrollCostDepartments(context.Context, []uint64, time.Time) (map[uint64]employee.CostDepartment, error)
}

// HumanCapitalCostReader is the domain-owned read interface for analytics and AI.
// It rechecks both permissions on each query, including calls outside HTTP.
type HumanCapitalCostReader struct {
	payroll    *Service
	directory  CostDirectory
	authorizer authz.Authorizer
}

func NewHumanCapitalCostReader(service *Service, directory CostDirectory, authorizer authz.Authorizer) (*HumanCapitalCostReader, error) {
	if service == nil || directory == nil || authorizer == nil {
		return nil, apperr.Internal.WithDetail("人力成本查询依赖未配置。")
	}
	return &HumanCapitalCostReader{payroll: service, directory: directory, authorizer: authorizer}, nil
}

type DepartmentCost struct {
	DepartmentID string `json:"departmentId"`
	Currency     string `json:"currency"`
	Gross        string `json:"gross"`
}

type HumanCapitalCostReport struct {
	From        string                  `json:"from"`
	To          string                  `json:"to"`
	Caliber     string                  `json:"caliber"`
	Departments []DepartmentCost        `json:"departments"`
	Monthly     []MonthlyDepartmentCost `json:"monthly"`
}

type MonthlyDepartmentCost struct {
	Month        string `json:"month"`
	DepartmentID string `json:"departmentId"`
	Currency     string `json:"currency"`
	Gross        string `json:"gross"`
}

// HumanCapitalCost returns department totals across the requested inclusive
// payroll months (YYYY-MM). It deliberately omits grand totals, payroll-row
// counts and suppressed amounts so a hidden group cannot be read by subtraction.
func (r *HumanCapitalCostReader) HumanCapitalCost(ctx context.Context, fromMonth, toMonth string) (HumanCapitalCostReport, error) {
	actor, err := r.payroll.actor(ctx)
	if err != nil {
		return HumanCapitalCostReport{}, apperr.AuthenticationRequired
	}
	for _, code := range []permission.Code{permission.AnalyticsMetricRead, permission.PayrollRecordRead} {
		if err := r.authorizer.Authorize(ctx, string(code)); err != nil {
			return HumanCapitalCostReport{}, err
		}
	}
	from, fromErr := time.Parse("2006-01", fromMonth)
	to, toErr := time.Parse("2006-01", toMonth)
	if fromErr != nil || toErr != nil || from.Year() < 1 || to.Before(from) || !to.Before(from.AddDate(1, 0, 0)) {
		return HumanCapitalCostReport{}, apperr.Validation(apperr.FieldError{Field: "period", Code: "INVALID_RANGE", Message: "请使用 YYYY-MM 指定最多连续 12 个月的统计期。"})
	}
	report := HumanCapitalCostReport{From: fromMonth, To: toMonth, Caliber: CostCaliber, Departments: []DepartmentCost{}, Monthly: []MonthlyDepartmentCost{}}
	type bucketKey struct {
		departmentID uint64
		currency     string
	}
	type bucket struct {
		employees map[uint64]struct{}
		gross     uint64
	}
	totals := map[bucketKey]uint64{}
	for month := from; !month.After(to); month = month.AddDate(0, 1, 0) {
		buckets := map[bucketKey]*bucket{}
		rows, err := r.payroll.store.publishedCostRows(ctx, actor.TenantID, month)
		if err != nil {
			return HumanCapitalCostReport{}, err
		}
		idsSeen := map[uint64]bool{}
		employmentIDs := make([]uint64, 0, len(rows))
		for _, row := range rows {
			if !idsSeen[row.EmploymentID] {
				employmentIDs = append(employmentIDs, row.EmploymentID)
				idsSeen[row.EmploymentID] = true
			}
		}
		periodEnd := month.AddDate(0, 1, -1)
		if len(rows) > 0 {
			periodEnd = rows[0].PeriodEnd
		}
		departments, err := r.directory.PayrollCostDepartments(ctx, employmentIDs, periodEnd)
		if err != nil {
			return HumanCapitalCostReport{}, err
		}
		clear(idsSeen)
		for _, row := range rows {
			if idsSeen[row.EmploymentID] {
				continue
			}
			idsSeen[row.EmploymentID] = true
			department, ok := departments[row.EmploymentID]
			if !ok {
				continue
			}
			key := bucketKey{department.DepartmentID, row.CurrencyCode}
			current := buckets[key]
			if current == nil {
				current = &bucket{employees: map[uint64]struct{}{}}
				buckets[key] = current
			}
			amount, err := r.grossCents(row.ResultTotalsCiphertext)
			if err != nil {
				return HumanCapitalCostReport{}, err
			}
			total, overflow := bits.Add64(current.gross, amount, 0)
			if overflow != 0 {
				return HumanCapitalCostReport{}, apperr.Internal
			}
			current.gross = total
			current.employees[department.EmployeeID] = struct{}{}
		}
		// Apply suppression before summing across months. A wider range
		// must not reveal a suppressed month when another range is subtracted.
		for key, value := range buckets {
			if len(value.employees) < 3 {
				continue
			}
			report.Monthly = append(report.Monthly, MonthlyDepartmentCost{
				Month: month.Format("2006-01"), DepartmentID: ids.Encode(ids.Department, key.departmentID),
				Currency: key.currency, Gross: fmt.Sprintf("%d.%02d", value.gross/100, value.gross%100),
			})
			total, overflow := bits.Add64(totals[key], value.gross, 0)
			if overflow != 0 {
				return HumanCapitalCostReport{}, apperr.Internal
			}
			totals[key] = total
		}
	}
	for key, value := range totals {
		report.Departments = append(report.Departments, DepartmentCost{
			DepartmentID: ids.Encode(ids.Department, key.departmentID),
			Currency:     key.currency,
			Gross:        fmt.Sprintf("%d.%02d", value/100, value%100),
		})
	}
	sort.Slice(report.Departments, func(i, j int) bool {
		a, b := report.Departments[i], report.Departments[j]
		if a.DepartmentID != b.DepartmentID {
			return a.DepartmentID < b.DepartmentID
		}
		return a.Currency < b.Currency
	})
	sort.Slice(report.Monthly, func(i, j int) bool {
		a, b := report.Monthly[i], report.Monthly[j]
		if a.Month != b.Month {
			return a.Month < b.Month
		}
		if a.DepartmentID != b.DepartmentID {
			return a.DepartmentID < b.DepartmentID
		}
		return a.Currency < b.Currency
	})
	return report, nil
}

type publishedCostRow struct {
	EmploymentID           uint64
	PeriodEnd              time.Time
	CurrencyCode           string
	ResultTotalsCiphertext []byte
}

func (s *Store) publishedCostRows(ctx context.Context, tenantID uint64, month time.Time) ([]publishedCostRow, error) {
	var rows []publishedCostRow
	err := s.db.WithContext(ctx).Table("payroll_run_employees AS e").
		Select("e.employment_id, e.currency_code, e.result_totals_ciphertext, p.period_end").
		Joins("JOIN payslips AS s ON s.tenant_id = e.tenant_id AND s.payroll_run_employee_id = e.id").
		Joins("JOIN payroll_runs AS r ON r.tenant_id = e.tenant_id AND r.id = e.payroll_run_id").
		Joins("JOIN payroll_periods AS p ON p.tenant_id = r.tenant_id AND p.id = r.payroll_period_id").
		Where("e.tenant_id = ? AND p.year_no = ? AND p.month_no = ? AND s.status = ? AND r.status = ?", tenantID, month.Year(), int(month.Month()), PayslipPublished, RunApproved).
		Order("r.run_no DESC, e.id DESC").Scan(&rows).Error
	if err != nil {
		return nil, apperr.Internal
	}
	return rows, nil
}

func (r *HumanCapitalCostReader) grossCents(ciphertext []byte) (uint64, error) {
	var totals struct {
		Gross string `json:"gross"`
	}
	decoded, err := r.payroll.cipher.Decrypt(ciphertext)
	if err != nil || json.Unmarshal(decoded, &totals) != nil {
		return 0, apperr.Internal
	}
	whole, fraction, ok := strings.Cut(totals.Gross, ".")
	if !ok || whole == "" || len(fraction) != 2 || strings.IndexFunc(whole+fraction, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
		return 0, apperr.Internal
	}
	amount, err := strconv.ParseUint(whole+fraction, 10, 64)
	if err != nil {
		return 0, apperr.Internal
	}
	return amount, nil
}
