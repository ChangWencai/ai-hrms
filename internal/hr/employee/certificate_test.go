package employee

import (
	"context"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
)

// stubCertificateIdentity links the caller to an employee so self-service
// certificate requests can resolve an employment.
type stubCertificateIdentity struct {
	stubIdentity
	employeeID uint64
}

func (s stubCertificateIdentity) SelfEmployeeID(ctx context.Context) (uint64, bool) {
	return s.employeeID, s.employeeID != 0
}

// TestCertificateRequestLifecycle covers ESS-004: an employee requests a proof of
// employment, HR issues it with a number and validity window, and a rejected
// request carries the reason back to the employee.
func TestCertificateRequestLifecycle(t *testing.T) {
	service, ctx := newTestService(t)
	employmentID, employeeID := createCertificateEmployment(t, service, ctx)
	service.identity = stubCertificateIdentity{employeeID: employeeID}

	request, err := service.RequestCertificate(ctx, RequestCertificateInput{
		EmploymentID: employmentID, CertificateType: "employment_proof", Purpose: "签证办理",
	})
	if err != nil {
		t.Fatalf("request certificate: %v", err)
	}
	if request.Status != CertificateSubmitted {
		t.Fatalf("status = %s", request.Status)
	}
	if request.Purpose != "签证办理" {
		t.Fatalf("purpose = %q", request.Purpose)
	}

	requestID, err := ids.Decode(ids.CertificateRequest, request.RequestID)
	if err != nil {
		t.Fatalf("decode request id: %v", err)
	}
	issued, err := service.IssueCertificate(ctx, requestID, IssueCertificateInput{
		ValidFrom: "2026-01-01", ValidTo: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("issue certificate: %v", err)
	}
	if issued.Status != CertificateIssued || issued.IssuedNo == nil || *issued.IssuedNo == "" {
		t.Fatalf("issued = %+v", issued)
	}
	if issued.ValidFrom == nil || *issued.ValidFrom != "2026-01-01" || issued.ValidTo == nil || *issued.ValidTo != "2026-12-31" {
		t.Fatalf("validity = %v - %v", issued.ValidFrom, issued.ValidTo)
	}
	// Issuing twice is idempotent and keeps the original number.
	again, err := service.IssueCertificate(ctx, requestID, IssueCertificateInput{})
	if err != nil {
		t.Fatalf("issue again: %v", err)
	}
	if again.IssuedNo == nil || *again.IssuedNo != *issued.IssuedNo {
		t.Fatalf("re-issue changed the number: %v vs %v", again.IssuedNo, issued.IssuedNo)
	}

	// A second request can be rejected with a reason.
	second, err := service.RequestCertificate(ctx, RequestCertificateInput{
		EmploymentID: employmentID, CertificateType: "salary_proof",
	})
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	secondID, _ := ids.Decode(ids.CertificateRequest, second.RequestID)
	if _, err := service.RejectCertificate(ctx, secondID, ""); !apperr.Is(err, "VALIDATION_FAILED") {
		t.Fatalf("empty reason error = %v", err)
	}
	rejected, err := service.RejectCertificate(ctx, secondID, "用途说明不完整")
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected.Status != CertificateRejected || rejected.RejectedReason != "用途说明不完整" {
		t.Fatalf("rejected = %+v", rejected)
	}
	// An issued request cannot be rejected afterwards.
	if _, err := service.RejectCertificate(ctx, requestID, "晚到的驳回"); !apperr.Is(err, "INVALID_STATE_TRANSITION") {
		t.Fatalf("reject issued error = %v", err)
	}

	listed, err := service.ListCertificates(ctx, "", false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed = %d, want 2", len(listed))
	}
	issuedOnly, err := service.ListCertificates(ctx, CertificateIssued, false)
	if err != nil {
		t.Fatalf("list issued: %v", err)
	}
	if len(issuedOnly) != 1 {
		t.Fatalf("issued listed = %d, want 1", len(issuedOnly))
	}
}

// createCertificateEmployment creates an employment for the stub employee.
func createCertificateEmployment(t *testing.T, service *Service, ctx context.Context) (uint64, uint64) {
	t.Helper()
	employee, err := service.CreateEmployee(ctx, CreateEmployeeInput{DisplayName: "证明员工"})
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	employeeID, err := ids.Decode(ids.Employee, employee.EmployeeID)
	if err != nil {
		t.Fatalf("decode employee: %v", err)
	}
	employment, err := service.CreateEmployment(ctx, CreateEmploymentInput{
		EmployeeID: employeeID, LegalEntityID: testLegalEntity, DepartmentID: testDepartment,
		EmploymentType: "full_time", HiredOn: "2026-01-05",
	})
	if err != nil {
		t.Fatalf("create employment: %v", err)
	}
	employmentID, err := ids.Decode(ids.Employment, employment.EmploymentID)
	if err != nil {
		t.Fatalf("decode employment: %v", err)
	}
	return employmentID, employeeID
}

var _ = time.Now
