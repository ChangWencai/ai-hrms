package payroll

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// ListPayslips returns the caller's payslips across employments.
func (s *Service) ListPayslips(ctx context.Context) ([]PayslipView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	employmentIDs, err := s.employment.SelfEmploymentIDs(ctx)
	if err != nil {
		return nil, apperr.From(err)
	}
	if len(employmentIDs) == 0 {
		return []PayslipView{}, nil
	}
	payslips, employees, err := s.store.PayslipsByEmployments(ctx, actor.TenantID, employmentIDs)
	if err != nil {
		return nil, apperr.From(err)
	}
	employeeByID := map[uint64]RunEmployee{}
	for _, employee := range employees {
		employeeByID[employee.ID] = employee
	}
	result := make([]PayslipView, 0, len(payslips))
	for _, slip := range payslips {
		employee, ok := employeeByID[slip.PayrollRunEmployeeID]
		if !ok {
			continue
		}
		view, viewErr := s.payslipView(ctx, slip, employee)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].GeneratedAt.After(result[j].GeneratedAt) })
	return result, nil
}

// GetPayslip returns a published payslip when it belongs to the caller.
func (s *Service) GetPayslip(ctx context.Context, payslipID uint64) (PayslipView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PayslipView{}, err
	}
	slip, err := s.store.PayslipByID(ctx, actor.TenantID, payslipID)
	if err != nil {
		return PayslipView{}, apperr.From(err)
	}
	if slip.Status != PayslipPublished {
		return PayslipView{}, apperr.NotFound
	}
	employee, err := s.store.RunEmployeeByID(ctx, actor.TenantID, slip.PayrollRunEmployeeID)
	if err != nil {
		return PayslipView{}, apperr.From(err)
	}
	selfIDs, err := s.employment.SelfEmploymentIDs(ctx)
	if err != nil {
		return PayslipView{}, apperr.From(err)
	}
	owner := false
	for _, employmentID := range selfIDs {
		if employmentID == employee.EmploymentID {
			owner = true
			break
		}
	}
	if !owner {
		return PayslipView{}, apperr.NotFound
	}
	now := s.now().UTC()
	if slip.ViewedAt == nil {
		if err := s.store.MarkPayslipViewed(nil, actor.TenantID, slip.ID, now); err != nil {
			s.log.Warn("could not record payslip view", "payslipId", slip.ID, "error", err.Error())
		} else {
			slip.ViewedAt = &now
		}
	}
	return s.payslipView(ctx, slip, employee)
}

// payslipView decrypts the calculation totals and component items.
func (s *Service) payslipView(ctx context.Context, slip Payslip, employee RunEmployee) (PayslipView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PayslipView{}, err
	}
	items, err := s.store.ResultItemsByEmployees(ctx, actor.TenantID, []uint64{employee.ID})
	if err != nil {
		return PayslipView{}, apperr.From(err)
	}
	components := make([]CompensationComponent, 0, len(items[employee.ID]))
	for _, item := range items[employee.ID] {
		amount, decryptErr := s.cipher.DecryptString(item.AmountCiphertext)
		if decryptErr != nil {
			continue
		}
		components = append(components, CompensationComponent{
			Code: item.ComponentCode, Name: item.ComponentName, Type: item.ComponentType, Amount: amount,
		})
	}
	gross, deductions, net := s.totalsOf(employee)
	view := PayslipView{
		PayslipID:    ids.Encode(ids.Payslip, slip.ID),
		EmploymentID: ids.Encode(ids.Employment, employee.EmploymentID),
		Status:       slip.Status,
		Components:   components,
		Gross:        gross,
		Deductions:   deductions,
		Net:          net,
		Currency:     employee.CurrencyCode,
		GeneratedAt:  slip.GeneratedAt,
		PublishedAt:  slip.PublishedAt,
		ViewedAt:     slip.ViewedAt,
	}
	return view, nil
}

var _ = strings.TrimSpace
var _ = time.Now
var _ = gorm.ErrRecordNotFound

// CostStats aggregates payroll amounts for a period.
type CostStats struct {
	GrossCents        uint64
	DeductionCents    uint64
	NetCents          uint64
	PayslipCount      int
	ByMonthGrossCents map[string]uint64
}

// PayrollCost sums published payslips inside the period.
func (s *Service) PayrollCost(ctx context.Context, from, to time.Time) (CostStats, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CostStats{}, err
	}
	_ = actor
	slips, err := s.ListPayslips(ctx)
	if err != nil {
		return CostStats{}, err
	}
	stats := CostStats{ByMonthGrossCents: map[string]uint64{}}
	for _, slip := range slips {
		if slip.Status != PayslipPublished {
			continue
		}
		monthStart := time.Date(int(slip.Year), time.Month(slip.Month), 1, 0, 0, 0, 0, time.UTC)
		if monthStart.Before(time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)) {
			continue
		}
		if monthStart.After(to) {
			continue
		}
		gross := cents(slip.Gross)
		stats.GrossCents += gross
		stats.DeductionCents += cents(slip.Deductions)
		stats.NetCents += cents(slip.Net)
		stats.PayslipCount++
		stats.ByMonthGrossCents[monthStart.Format("2006-01")] += gross
	}
	return stats, nil
}

// cents parses a decimal amount string into integer cents.
func cents(value string) uint64 {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0
	}
	parts := strings.SplitN(trimmed, ".", 2)
	whole, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return 0
	}
	result := whole * 100
	if len(parts) == 2 {
		fraction := parts[1]
		for len(fraction) < 2 {
			fraction += "0"
		}
		fraction = fraction[:2]
		fractionValue, fractionErr := strconv.ParseUint(fraction, 10, 64)
		if fractionErr == nil {
			result += fractionValue
		}
	}
	return result
}
