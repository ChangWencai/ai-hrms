package payroll

import (
	"context"
	"encoding/json"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/performance"
	"example.com/aihr/hrms/internal/platform/apperr"
)

const fixedCompensationCalculator = "fixed-compensation-v2"

// AttendanceInputReader retrieves a minimal monthly payroll input from its owner.
type AttendanceInputReader interface {
	PayrollMonthlyInputs(context.Context, int, int, []uint64) (map[uint64]attendance.PayrollMonthlyInput, error)
}

// PerformanceInputReader retrieves the finalized grade, not review notes.
type PerformanceInputReader interface {
	PayrollReviewGrades(context.Context, []uint64, int, time.Month) (map[uint64]performance.PayrollReviewGrade, error)
}

// SetPerformanceInputReader attaches the later-constructed performance domain.
func (s *Service) SetPerformanceInputReader(reader PerformanceInputReader) {
	s.performance = reader
}

type calculationSnapshot struct {
	CalculatorVersion string          `json:"calculatorVersion"`
	RuleSetID         uint64          `json:"ruleSetId"`
	RuleSetCode       string          `json:"ruleSetCode"`
	RuleSetVersion    uint32          `json:"ruleSetVersion"`
	Rules             json.RawMessage `json:"rules"`
	Year              uint16          `json:"year"`
	Month             uint8           `json:"month"`
}

type calculationEmployeeSnapshot struct {
	EmploymentID   uint64                          `json:"employmentId"`
	EmployeeName   string                          `json:"employeeName"`
	Employment     string                          `json:"employmentStatus"`
	HiredOn        string                          `json:"hiredOn"`
	TerminatedOn   string                          `json:"terminatedOn,omitempty"`
	CompensationID uint64                          `json:"compensationId"`
	PayStructureID uint64                          `json:"payStructureId"`
	Currency       string                          `json:"currency"`
	ValidFrom      string                          `json:"validFrom"`
	ValidTo        string                          `json:"validTo,omitempty"`
	Components     []CompensationComponent         `json:"components"`
	Attendance     *attendance.PayrollMonthlyInput `json:"attendance"`
	Performance    *performance.PayrollReviewGrade `json:"performance"`
}

func (s *Service) sealCalculationSnapshot(snapshot any) ([]byte, error) {
	plain, err := json.Marshal(snapshot)
	if err != nil {
		return nil, apperr.Internal
	}
	sealed, err := s.cipher.Encrypt(plain)
	if err != nil {
		return nil, apperr.Internal
	}
	return sealed, nil
}
