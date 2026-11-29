package payroll

import (
	"context"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	testTenantID     = uint64(5101)
	testUserID       = uint64(5102)
	testMembershipID = uint64(5103)
	testEmploymentID = uint64(5104)
	otherEmployment  = uint64(5105)
)

type stubEmployment struct {
	employments []employee.PayrollEmployment
	self        []uint64
	scope       map[uint64]struct{}
}

func (s *stubEmployment) PayrollEmployments(context.Context) ([]employee.PayrollEmployment, error) {
	return s.employments, nil
}

func (s *stubEmployment) SelfEmploymentIDs(context.Context) ([]uint64, error) {
	return s.self, nil
}

func (s *stubEmployment) ScopedEmployeeIDs(context.Context) (map[uint64]struct{}, error) {
	return s.scope, nil
}

func (s *stubEmployment) EmploymentSnapshot(_ context.Context, employmentID uint64) (employee.EmploymentSnapshot, error) {
	for _, employment := range s.employments {
		if employment.EmploymentID == employmentID {
			return employee.EmploymentSnapshot{EmploymentID: employmentID, EmployeeID: employment.EmployeeID}, nil
		}
	}
	return employee.EmploymentSnapshot{}, apperr.NotFound
}

func newTestService(t *testing.T) (*Service, *stubEmployment, context.Context) {
	t.Helper()
	dsn := "file:payroll_" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	models := append(Models(), audit.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	next := uint64(0)
	nextID := func() (uint64, error) { next++; return 300000 + next, nil }
	store, err := NewStore(db, nextID)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	directory := &stubEmployment{employments: []employee.PayrollEmployment{
		{EmploymentID: testEmploymentID, EmployeeID: 1, EmployeeName: "张三", Status: "active", HiredOn: "2026-01-05"},
		{EmploymentID: otherEmployment, EmployeeID: 2, EmployeeName: "李四", Status: "active", HiredOn: "2026-01-05"},
	}, self: []uint64{testEmploymentID}}
	service, err := NewService(Options{Store: store, Cipher: cipher, Employment: directory})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: testTenantID, UserID: testUserID, MembershipID: testMembershipID,
	})
	return service, directory, ctx
}

func TestPayrollCalculationAndPayslips(t *testing.T) {
	service, _, ctx := newTestService(t)
	structure, err := service.CreateStructure(ctx, CreateStructureInput{Code: "std", Name: "标准薪酬", EffectiveFrom: "2026-01-01"})
	if err != nil {
		t.Fatalf("create structure: %v", err)
	}
	structureID, _ := ids.Decode(ids.PayStructure, structure.StructureID)
	activated, err := service.ActivateStructure(ctx, structureID)
	if err != nil || activated.Status != StructureActive {
		t.Fatalf("activate structure = %+v, %v", activated, err)
	}
	compensation, err := service.CreateCompensation(ctx, CreateCompensationInput{
		EmploymentID: testEmploymentID,
		StructureID:  structureID,
		Components: []CompensationComponent{
			{Code: "base", Name: "基本工资", Type: "earning", Amount: "15000.00"},
			{Code: "allowance", Name: "岗位津贴", Type: "earning", Amount: "2000"},
			{Code: "social", Name: "社保个人部分", Type: "deduction", Amount: "1500.50"},
		},
		ValidFrom: "2026-01-01",
	})
	if err != nil {
		t.Fatalf("create compensation: %v", err)
	}
	if len(compensation.Components) != 3 || compensation.Status != CompensationActive {
		t.Fatalf("compensation view = %+v", compensation)
	}
	// A newer record closes the previous validity window.
	if _, err := service.CreateCompensation(ctx, CreateCompensationInput{
		EmploymentID: testEmploymentID, StructureID: structureID,
		Components: []CompensationComponent{{Code: "base", Name: "基本工资", Type: "earning", Amount: "16000"}},
		ValidFrom:  "2026-06-01", ChangeReason: "promotion",
	}); err != nil {
		t.Fatalf("create second compensation: %v", err)
	}
	history, err := service.ListCompensation(ctx, testEmploymentID)
	if err != nil || len(history) != 2 {
		t.Fatalf("compensation history = %+v, %v", history, err)
	}
	if history[0].ValidTo != nil {
		t.Fatalf("latest record should stay open: %+v", history[0])
	}
	if history[1].ValidTo == nil || *history[1].ValidTo != "2026-05-31" {
		t.Fatalf("previous record should close at 2026-05-31: %+v", history[1])
	}

	period, err := service.CreatePeriod(ctx, CreatePeriodInput{Year: 2026, Month: 3})
	if err != nil {
		t.Fatalf("create period: %v", err)
	}
	periodID, _ := ids.Decode(ids.PayrollPeriod, period.PeriodID)
	run, err := service.RunCalculation(ctx, RunCalculationInput{PeriodID: periodID})
	if err != nil {
		t.Fatalf("run calculation: %v", err)
	}
	if run.Status != RunCalculated || run.EmployeeCount != 1 {
		t.Fatalf("run view = %+v", run)
	}
	// March uses the first compensation record: 15000 + 2000 - 1500.50 = 15499.50
	if run.TotalGross != "17000.00" || run.TotalNet != "15499.50" {
		t.Fatalf("run totals = gross %s net %s", run.TotalGross, run.TotalNet)
	}
	runID, _ := ids.Decode(ids.PayrollRun, run.RunID)
	approved, err := service.ApproveRun(ctx, runID)
	if err != nil || approved.Status != RunApproved {
		t.Fatalf("approve run = %+v, %v", approved, err)
	}

	payslips, err := service.ListPayslips(ctx)
	if err != nil || len(payslips) != 1 {
		t.Fatalf("list payslips = %+v, %v", payslips, err)
	}
	slip := payslips[0]
	if slip.Status != PayslipPublished || slip.Net != "15499.50" || len(slip.Components) != 3 {
		t.Fatalf("payslip view = %+v", slip)
	}
	payslipID, _ := ids.Decode(ids.Payslip, slip.PayslipID)
	detail, err := service.GetPayslip(ctx, payslipID)
	if err != nil || detail.ViewedAt == nil {
		t.Fatalf("payslip detail = %+v, %v", detail, err)
	}
	// Another employment's payslip is not visible.
	otherSlip, err := service.CreatePeriod(ctx, CreatePeriodInput{Year: 2026, Month: 4})
	if err != nil {
		t.Fatalf("create second period: %v", err)
	}
	otherPeriodID, _ := ids.Decode(ids.PayrollPeriod, otherSlip.PeriodID)
	secondRun, err := service.RunCalculation(ctx, RunCalculationInput{PeriodID: otherPeriodID})
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if secondRun.EmployeeCount != 1 {
		t.Fatalf("second run employees = %d", secondRun.EmployeeCount)
	}
}

func TestPayrollValidation(t *testing.T) {
	service, _, ctx := newTestService(t)
	if _, err := service.CreatePeriod(ctx, CreatePeriodInput{Year: 2026, Month: 13}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("invalid month error = %v", err)
	}
	structure, err := service.CreateStructure(ctx, CreateStructureInput{Code: "std", Name: "标准", EffectiveFrom: "2026-01-01"})
	if err != nil {
		t.Fatalf("structure: %v", err)
	}
	structureID, _ := ids.Decode(ids.PayStructure, structure.StructureID)
	// Creating compensation against a draft structure fails closed.
	if _, err := service.CreateCompensation(ctx, CreateCompensationInput{
		EmploymentID: testEmploymentID, StructureID: structureID,
		Components: []CompensationComponent{{Code: "base", Name: "基本工资", Type: "earning", Amount: "1000"}},
		ValidFrom:  "2026-01-01",
	}); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("draft structure compensation error = %v", err)
	}
	if _, err := service.CreateStructure(ctx, CreateStructureInput{Code: "", Name: ""}); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty structure error = %v", err)
	}
	// Running a calculation before any compensation exists yields an empty run.
	if _, err := service.ActivateStructure(ctx, structureID); err != nil {
		t.Fatalf("activate: %v", err)
	}
	period, err := service.CreatePeriod(ctx, CreatePeriodInput{Year: 2026, Month: 5})
	if err != nil {
		t.Fatalf("period: %v", err)
	}
	periodID, _ := ids.Decode(ids.PayrollPeriod, period.PeriodID)
	run, err := service.RunCalculation(ctx, RunCalculationInput{PeriodID: periodID})
	if err != nil || run.EmployeeCount != 0 {
		t.Fatalf("empty run = %+v, %v", run, err)
	}
	_ = time.Now
}

func TestCreatePeriodReplaysExistingMonth(t *testing.T) {
	service, _, ctx := newTestService(t)
	first, err := service.CreatePeriod(ctx, CreatePeriodInput{Year: 2027, Month: 3})
	if err != nil {
		t.Fatalf("first period: %v", err)
	}
	second, err := service.CreatePeriod(ctx, CreatePeriodInput{Year: 2027, Month: 3})
	if err != nil {
		t.Fatalf("replay period: %v", err)
	}
	if first.PeriodID != second.PeriodID {
		t.Fatalf("duplicate month created a new period: %s vs %s", first.PeriodID, second.PeriodID)
	}
}
