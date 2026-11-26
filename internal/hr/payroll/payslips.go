package payroll

import (
	"context"
	"sort"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// ListPayslips returns the caller's payslips across employments.
func (s *Service) ListPayslips(ctx context.Context) ([]PayslipView, error) {
	employmentIDs, err := s.employment.SelfEmploymentIDs(ctx)
	if err != nil {
		return nil, apperr.From(err)
	}
	if len(employmentIDs) == 0 {
		return []PayslipView{}, nil
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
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

// GetPayslip returns one payslip when it belongs to the caller.
func (s *Service) GetPayslip(ctx context.Context, payslipID uint64) (PayslipView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PayslipView{}, err
	}
	slip, err := s.store.PayslipByID(ctx, actor.TenantID, payslipID)
	if err != nil {
		return PayslipView{}, apperr.From(err)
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
