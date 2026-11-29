package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// CreateCompensationInput assigns compensation to an employment.
type CreateCompensationInput struct {
	EmploymentID uint64
	StructureID  uint64
	Components   []CompensationComponent
	Currency     string
	ValidFrom    string
	ChangeReason string
}

// CreateCompensation creates a dated compensation record, closing the previous
// open record from the new validity start.
func (s *Service) CreateCompensation(ctx context.Context, input CreateCompensationInput) (CompensationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CompensationView{}, err
	}
	if err := s.requireEmploymentScope(ctx, input.EmploymentID); err != nil {
		return CompensationView{}, err
	}
	if len(input.Components) == 0 {
		return CompensationView{}, apperr.Validation(apperr.FieldError{Field: "components", Code: "REQUIRED", Message: "薪酬构成不能为空。"})
	}
	validFrom, err := parseOptionalDate(input.ValidFrom)
	if err != nil || validFrom == nil {
		return CompensationView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" {
		currency = "CNY"
	}
	components := make([]CompensationComponent, 0, len(input.Components))
	for _, component := range input.Components {
		code := strings.TrimSpace(component.Code)
		name := strings.TrimSpace(component.Name)
		componentType := strings.ToLower(strings.TrimSpace(component.Type))
		if code == "" || name == "" {
			return CompensationView{}, apperr.Validation(apperr.FieldError{Field: "components", Code: "INVALID_COMPONENT", Message: "薪酬构成需要代码与名称。"})
		}
		if componentType != "earning" && componentType != "deduction" {
			return CompensationView{}, apperr.Validation(apperr.FieldError{Field: "components", Code: "INVALID_COMPONENT_TYPE", Message: "薪酬构成类型仅支持 earning 或 deduction。"})
		}
		if _, parseErr := centsFromDecimal(component.Amount); parseErr != nil {
			return CompensationView{}, apperr.Validation(apperr.FieldError{Field: "components", Code: "INVALID_AMOUNT", Message: "薪酬金额必须为数字：" + component.Name})
		}
		components = append(components, CompensationComponent{Code: code, Name: name, Type: componentType, Amount: strings.TrimSpace(component.Amount)})
	}
	if input.StructureID == 0 {
		return CompensationView{}, apperr.Validation(apperr.FieldError{Field: "structureId", Code: "REQUIRED", Message: "必须指定薪酬结构。"})
	}
	structure, err := s.store.StructureByID(ctx, actor.TenantID, input.StructureID)
	if err != nil {
		return CompensationView{}, apperr.From(err)
	}
	if structure.Status != StructureActive {
		return CompensationView{}, apperr.InvalidState.WithDetail("薪酬结构未启用，不能用于薪酬档案。")
	}
	payload, err := json.Marshal(map[string]any{"components": components})
	if err != nil {
		return CompensationView{}, apperr.Internal
	}
	sealed, err := s.cipher.Encrypt(payload)
	if err != nil {
		return CompensationView{}, apperr.Internal
	}
	id, err := s.store.NewID()
	if err != nil {
		return CompensationView{}, apperr.Internal
	}
	changeReason := strings.TrimSpace(input.ChangeReason)
	var reasonPtr *string
	if changeReason != "" {
		reasonPtr = &changeReason
	}
	approvedAt := s.now().UTC()
	approvedBy := actor.MembershipID
	dayBefore := validFrom.AddDate(0, 0, -1)
	record := CompensationRecord{
		TenantID: actor.TenantID, ID: id, EmploymentID: input.EmploymentID, PayStructureID: structure.ID,
		CompensationCiphertext: sealed, CurrencyCode: currency, ValidFrom: *validFrom, Status: CompensationActive,
		ChangeReasonCode: reasonPtr, ApprovedByMembershipID: &approvedBy, ApprovedAt: &approvedAt,
		EncryptionKeyVersion: "v1",
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if closeErr := s.store.ClosePreviousCompensation(tx, actor.TenantID, input.EmploymentID, *validFrom, dayBefore); closeErr != nil {
			return closeErr
		}
		if createErr := s.store.CreateCompensation(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "payroll.compensation.create", "compensation_record", id)
	})
	if err != nil {
		return CompensationView{}, apperr.From(err)
	}
	return s.compensationView(record)
}

// ListCompensation lists compensation records of one employment.
func (s *Service) ListCompensation(ctx context.Context, employmentID uint64) ([]CompensationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.requireEmploymentScope(ctx, employmentID); err != nil {
		return nil, err
	}
	records, err := s.store.CompensationForEmployment(ctx, actor.TenantID, employmentID)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]CompensationView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.compensationView(record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

func (s *Service) compensationView(record CompensationRecord) (CompensationView, error) {
	payload, err := s.cipher.Decrypt(record.CompensationCiphertext)
	if err != nil {
		return CompensationView{}, apperr.Internal
	}
	var decoded struct {
		Components []CompensationComponent `json:"components"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return CompensationView{}, apperr.Internal
	}
	view := CompensationView{
		CompensationID: ids.Encode(ids.Compensation, record.ID),
		EmploymentID:   ids.Encode(ids.Employment, record.EmploymentID),
		StructureID:    ids.Encode(ids.PayStructure, record.PayStructureID),
		Components:     decoded.Components,
		Currency:       record.CurrencyCode,
		ValidFrom:      record.ValidFrom.Format("2006-01-02"),
		Status:         record.Status,
		CreatedAt:      record.CreatedAt,
	}
	if record.ValidTo != nil {
		formatted := record.ValidTo.Format("2006-01-02")
		view.ValidTo = &formatted
	}
	return view, nil
}

// CreatePeriodInput opens a payroll month.
type CreatePeriodInput struct {
	Year  int
	Month int
}

// CreatePeriod opens a payroll period for a month.
func (s *Service) CreatePeriod(ctx context.Context, input CreatePeriodInput) (PeriodView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PeriodView{}, err
	}
	if input.Year < 2000 || input.Year > 2100 || input.Month < 1 || input.Month > 12 {
		return PeriodView{}, apperr.Validation(apperr.FieldError{Field: "month", Code: "INVALID_PERIOD", Message: "薪酬月需要合法的年份与月份。"})
	}
	if existing, found, lookupErr := s.store.PeriodByMonth(ctx, actor.TenantID, input.Year, input.Month); lookupErr != nil {
		return PeriodView{}, apperr.From(lookupErr)
	} else if found {
		return s.periodView(ctx, existing)
	}
	start := time.Date(input.Year, time.Month(input.Month), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, -1)
	id, err := s.store.NewID()
	if err != nil {
		return PeriodView{}, apperr.Internal
	}
	var replayed *Period
	record := Period{TenantID: actor.TenantID, ID: id, YearNo: uint16(input.Year), MonthNo: uint8(input.Month),
		PeriodStart: start, PeriodEnd: end, Status: PeriodOpen}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreatePeriod(tx, record); createErr != nil {
			if store.IsDuplicate(createErr) {
				// A concurrent request opened the same month first; return that period
				// instead of surfacing a unique-constraint error.
				existing, found, lookupErr := s.store.PeriodByMonth(ctx, actor.TenantID, input.Year, input.Month)
				if lookupErr != nil {
					return lookupErr
				}
				if !found {
					return createErr
				}
				replayed = &existing
				return nil
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "payroll.period.create", "payroll_period", id)
	})
	if err != nil {
		return PeriodView{}, apperr.From(err)
	}
	if replayed != nil {
		return s.periodView(ctx, *replayed)
	}
	return s.periodView(ctx, record)
}

// ListPeriods lists payroll periods.
func (s *Service) ListPeriods(ctx context.Context) ([]PeriodView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.Periods(ctx, actor.TenantID)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]PeriodView, 0, len(records))
	for _, record := range records {
		view, viewErr := s.periodView(ctx, record)
		if viewErr != nil {
			return nil, viewErr
		}
		result = append(result, view)
	}
	return result, nil
}

func (s *Service) periodView(ctx context.Context, record Period) (PeriodView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return PeriodView{}, err
	}
	view := PeriodView{
		PeriodID:    ids.Encode(ids.PayrollPeriod, record.ID),
		Year:        record.YearNo,
		Month:       record.MonthNo,
		PeriodStart: record.PeriodStart.Format("2006-01-02"),
		PeriodEnd:   record.PeriodEnd.Format("2006-01-02"),
		Status:      record.Status,
		CreatedAt:   record.CreatedAt,
	}
	if record.PayDate != nil {
		formatted := record.PayDate.Format("2006-01-02")
		view.PayDate = &formatted
	}
	runs, runErr := s.store.RunsByPeriod(ctx, actor.TenantID, record.ID)
	if runErr == nil && len(runs) > 0 {
		encoded := ids.Encode(ids.PayrollRun, runs[0].ID)
		view.LatestRunID = &encoded
	}
	return view, nil
}

// RunCalculationInput starts a calculation for a period.
type RunCalculationInput struct {
	PeriodID uint64
}

// RunCalculation calculates payroll for every employment with an active
// compensation record valid inside the period, then generates payslips.
func (s *Service) RunCalculation(ctx context.Context, input RunCalculationInput) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	period, err := s.store.PeriodByID(ctx, actor.TenantID, input.PeriodID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if period.Status != PeriodOpen {
		return RunView{}, apperr.InvalidState.WithDetail("该薪酬月已关闭，无法重新核算。")
	}
	employments, err := s.employment.PayrollEmployments(ctx)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	compensations, err := s.store.ActiveCompensation(ctx, actor.TenantID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	// Pick the record valid inside the period: valid_from <= period_end and the
	// validity window not ending before period_start, preferring the latest start.
	compensationByEmployment := map[uint64]CompensationRecord{}
	for _, record := range compensations {
		if record.ValidFrom.After(period.PeriodEnd) {
			continue
		}
		if record.ValidTo != nil && record.ValidTo.Before(period.PeriodStart) {
			continue
		}
		if current, ok := compensationByEmployment[record.EmploymentID]; ok {
			if record.ValidFrom.After(current.ValidFrom) {
				compensationByEmployment[record.EmploymentID] = record
			}
			continue
		}
		compensationByEmployment[record.EmploymentID] = record
	}
	eligible := make([]uint64, 0, len(employments))
	for _, employment := range employments {
		if _, hasCompensation := compensationByEmployment[employment.EmploymentID]; hasCompensation && employmentEligible(employment, period) {
			eligible = append(eligible, employment.EmploymentID)
		}
	}
	var attendanceByEmployment map[uint64]attendance.PayrollMonthlyInput
	if s.attendance != nil && len(eligible) > 0 {
		attendanceByEmployment, err = s.attendance.PayrollMonthlyInputs(ctx, int(period.YearNo), int(period.MonthNo), eligible)
		if err != nil {
			return RunView{}, apperr.From(err)
		}
	}
	var performanceByEmployment map[uint64]performance.PayrollReviewGrade
	if s.performance != nil && len(eligible) > 0 {
		performanceByEmployment, err = s.performance.PayrollReviewGrades(ctx, eligible, int(period.YearNo), time.Month(period.MonthNo))
		if err != nil {
			return RunView{}, apperr.From(err)
		}
	}
	now := s.now().UTC()
	runID, err := s.store.NewID()
	if err != nil {
		return RunView{}, apperr.Internal
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ruleSet, ruleErr := s.ensureDefaultRuleSet(ctx, tx, actor.TenantID)
		if ruleErr != nil {
			return ruleErr
		}
		sealedRun, sealErr := s.sealCalculationSnapshot(calculationSnapshot{
			CalculatorVersion: fixedCompensationCalculator,
			RuleSetID:         ruleSet.ID, RuleSetCode: ruleSet.Code, RuleSetVersion: ruleSet.VersionNo,
			Rules: ruleSet.RulesJSON, Year: period.YearNo, Month: period.MonthNo,
		})
		if sealErr != nil {
			return sealErr
		}
		runNo, numberErr := s.store.NextRunNo(ctx, tx, actor.TenantID, period.ID)
		if numberErr != nil {
			return numberErr
		}
		run := Run{
			TenantID: actor.TenantID, ID: runID, PayrollPeriodID: period.ID, RunNo: runNo,
			RuleSetID: ruleSet.ID, CalculatorVersion: fixedCompensationCalculator, InputSnapshotCiphertext: sealedRun, Status: RunQueued,
			StartedAt: &now, CreatedByMembershipID: actor.MembershipID,
		}
		if createErr := s.store.CreateRun(tx, run); createErr != nil {
			if store.IsDuplicate(createErr) {
				// Another calculation took this number first (only possible when the row
				// lock is unavailable, e.g. outside MySQL); retry with a fresh number.
				return apperr.New(409, "PAYROLL_RUN_CONFLICT", "Run conflict", "薪酬核算正在被其他请求处理，请稍后重试。")
			}
			return createErr
		}
		employeeRows := make([]RunEmployee, 0, len(employments))
		employeeIDs := make([]uint64, 0, len(employments))
		resultRows := make([]ResultItem, 0, len(employments)*4)
		for _, employment := range employments {
			if !employmentEligible(employment, period) {
				continue
			}
			compensation, ok := compensationByEmployment[employment.EmploymentID]
			if !ok {
				continue
			}
			payload, decryptErr := s.cipher.Decrypt(compensation.CompensationCiphertext)
			if decryptErr != nil {
				return apperr.Internal
			}
			var decoded struct {
				Components []CompensationComponent `json:"components"`
			}
			if unmarshalErr := json.Unmarshal(payload, &decoded); unmarshalErr != nil {
				return apperr.Internal
			}
			grossCents, deductionCents, itemRows, computeErr := s.computeItems(ctx, tx, actor.TenantID, decoded.Components, compensation.CurrencyCode)
			if computeErr != nil {
				return computeErr
			}
			employeeID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			totals := map[string]any{
				"gross": decimalFromCents(grossCents), "deductions": decimalFromCents(deductionCents),
				"net": decimalFromCents(grossCents - deductionCents),
			}
			totalsJSON, _ := json.Marshal(totals)
			sealedTotals, sealErr := s.cipher.Encrypt(totalsJSON)
			if sealErr != nil {
				return apperr.Internal
			}
			inputSnapshot := calculationEmployeeSnapshot{
				EmploymentID: employment.EmploymentID, EmployeeName: employment.EmployeeName, Employment: employment.Status,
				HiredOn: employment.HiredOn, TerminatedOn: employment.TerminatedOn,
				CompensationID: compensation.ID, PayStructureID: compensation.PayStructureID, Currency: compensation.CurrencyCode,
				ValidFrom: compensation.ValidFrom.Format("2006-01-02"), Components: decoded.Components,
			}
			if compensation.ValidTo != nil {
				inputSnapshot.ValidTo = compensation.ValidTo.Format("2006-01-02")
			}
			if captured, found := attendanceByEmployment[employment.EmploymentID]; found {
				inputSnapshot.Attendance = &captured
			}
			if captured, found := performanceByEmployment[employment.EmploymentID]; found {
				inputSnapshot.Performance = &captured
			}
			sealedInput, sealInputErr := s.sealCalculationSnapshot(inputSnapshot)
			if sealInputErr != nil {
				return sealInputErr
			}
			employeeRows = append(employeeRows, RunEmployee{
				TenantID: actor.TenantID, ID: employeeID, PayrollRunID: runID, EmploymentID: employment.EmploymentID,
				InputSnapshotCiphertext: sealedInput, ResultTotalsCiphertext: sealedTotals,
				CurrencyCode: compensation.CurrencyCode, Status: "calculated", CalculatedAt: &now,
			})
			employeeIDs = append(employeeIDs, employeeID)
			for _, row := range itemRows {
				row.PayrollRunEmployeeID = employeeID
				resultRows = append(resultRows, row)
			}
		}
		if createErr := s.store.CreateRunEmployees(tx, employeeRows); createErr != nil {
			return createErr
		}
		if createErr := s.store.CreateResultItems(tx, resultRows); createErr != nil {
			return createErr
		}
		payslips := make([]Payslip, 0, len(employeeIDs))
		for _, employeeID := range employeeIDs {
			slipID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			payslips = append(payslips, Payslip{
				TenantID: actor.TenantID, ID: slipID, PayrollRunEmployeeID: employeeID,
				Status: PayslipGenerated, GeneratedAt: now,
			})
		}
		if createErr := s.store.CreatePayslips(tx, payslips); createErr != nil {
			return createErr
		}
		if updateErr := s.store.UpdateRun(tx, actor.TenantID, runID, map[string]any{
			"status": RunCalculated, "completed_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "payroll.run.calculate", "payroll_run", runID)
	})
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	return s.GetRun(ctx, runID)
}

// computeItems expands compensation components into encrypted result items.
func (s *Service) computeItems(ctx context.Context, tx *gorm.DB, tenantID uint64, components []CompensationComponent, currency string) (int64, int64, []ResultItem, error) {
	var grossCents, deductionCents int64
	rows := make([]ResultItem, 0, len(components))
	for _, component := range components {
		amountCents, err := centsFromDecimal(component.Amount)
		if err != nil {
			return 0, 0, nil, apperr.From(err)
		}
		if component.Type == "deduction" {
			deductionCents += amountCents
		} else {
			grossCents += amountCents
		}
		sealed, sealErr := s.cipher.EncryptString(decimalFromCents(amountCents))
		if sealErr != nil {
			return 0, 0, nil, apperr.Internal
		}
		itemID, err := s.store.NewID()
		if err != nil {
			return 0, 0, nil, apperr.Internal
		}
		rows = append(rows, ResultItem{
			TenantID: tenantID, ID: itemID, ComponentCode: component.Code, ComponentName: component.Name,
			ComponentType: component.Type, AmountCiphertext: sealed, CurrencyCode: currency,
		})
	}
	return grossCents, deductionCents, rows, nil
}

func employmentEligible(employment employee.PayrollEmployment, period Period) bool {
	if employment.HiredOn == "" {
		return false
	}
	if employment.HiredOn > period.PeriodEnd.Format("2006-01-02") {
		return false
	}
	if employment.TerminatedOn != "" && employment.TerminatedOn < period.PeriodStart.Format("2006-01-02") {
		return false
	}
	switch employment.Status {
	case "active", "probation", "leaving":
		return true
	default:
		return false
	}
}

// GetRun loads one run with its calculated employees.
func (s *Service) GetRun(ctx context.Context, runID uint64) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	run, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	runEmployees, err := s.store.RunEmployees(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	employments, err := s.employment.PayrollEmployments(ctx)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	nameByEmployment := map[uint64]string{}
	for _, employment := range employments {
		nameByEmployment[employment.EmploymentID] = employment.EmployeeName
	}
	view := RunView{
		RunID:          ids.Encode(ids.PayrollRun, run.ID),
		PeriodID:       ids.Encode(ids.PayrollPeriod, run.PayrollPeriodID),
		RunNo:          run.RunNo,
		Status:         run.Status,
		Currency:       "CNY",
		AllowedActions: []string{},
		Employees:      []RunEmployeeView{},
		CompletedAt:    run.CompletedAt,
		CreatedAt:      run.CreatedAt,
	}
	if run.Status == RunCalculated {
		view.AllowedActions = append(view.AllowedActions, "approve")
	}
	var totalGross, totalNet int64
	for _, employee := range runEmployees {
		gross, deductions, net := s.totalsOf(employee)
		grossCents, _ := centsFromDecimal(gross)
		netCents, _ := centsFromDecimal(net)
		totalGross += grossCents
		totalNet += netCents
		employeeView := RunEmployeeView{
			EmploymentID: ids.Encode(ids.Employment, employee.EmploymentID),
			EmployeeName: nameByEmployment[employee.EmploymentID],
			Status:       employee.Status,
			Gross:        gross,
			Deductions:   deductions,
			Net:          net,
			Currency:     employee.CurrencyCode,
		}
		if slip, found, slipErr := s.store.PayslipByRunEmployee(ctx, actor.TenantID, employee.ID); slipErr == nil && found {
			encoded := ids.Encode(ids.Payslip, slip.ID)
			employeeView.PayslipID = &encoded
		}
		view.Employees = append(view.Employees, employeeView)
	}
	view.EmployeeCount = len(view.Employees)
	view.TotalGross = decimalFromCents(totalGross)
	view.TotalNet = decimalFromCents(totalNet)
	return view, nil
}

func (s *Service) totalsOf(employee RunEmployee) (string, string, string) {
	if len(employee.ResultTotalsCiphertext) == 0 {
		return "0.00", "0.00", "0.00"
	}
	payload, err := s.cipher.Decrypt(employee.ResultTotalsCiphertext)
	if err != nil {
		return "0.00", "0.00", "0.00"
	}
	var totals struct {
		Gross      string `json:"gross"`
		Deductions string `json:"deductions"`
		Net        string `json:"net"`
	}
	if json.Unmarshal(payload, &totals) != nil {
		return "0.00", "0.00", "0.00"
	}
	return totals.Gross, totals.Deductions, totals.Net
}

// ApproveRun approves a calculated run and publishes its payslips.
func (s *Service) ApproveRun(ctx context.Context, runID uint64) (RunView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RunView{}, err
	}
	run, err := s.store.RunByID(ctx, actor.TenantID, runID)
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	if run.Status == RunApproved {
		return s.GetRun(ctx, runID)
	}
	if run.Status != RunCalculated {
		return RunView{}, apperr.InvalidState.WithDetail("只有已核算的薪酬批次可以审批。")
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		runEmployees, listErr := s.store.RunEmployeesTx(ctx, tx, actor.TenantID, runID)
		if listErr != nil {
			return listErr
		}
		idsToPublish := make([]uint64, 0, len(runEmployees))
		for _, employee := range runEmployees {
			idsToPublish = append(idsToPublish, employee.ID)
		}
		if publishErr := s.store.PublishPayslips(tx, actor.TenantID, idsToPublish, now); publishErr != nil {
			return publishErr
		}
		if updateErr := s.store.UpdateRun(tx, actor.TenantID, runID, map[string]any{
			"status": RunApproved, "approved_by_membership_id": actor.MembershipID, "approved_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "payroll.run.approve", "payroll_run", runID)
	})
	if err != nil {
		return RunView{}, apperr.From(err)
	}
	return s.GetRun(ctx, runID)
}

var _ = fmt.Sprintf
var _ = sort.Strings
