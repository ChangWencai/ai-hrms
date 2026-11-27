package employee

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// Certificate request status values.
const (
	CertificateSubmitted = "submitted"
	CertificateIssued    = "issued"
	CertificateRejected  = "rejected"
)

// CertificateRequest is one employment certificate request (for example a proof
// of employment). Sensitive free-text fields are encrypted at rest.
type CertificateRequest struct {
	TenantID                 uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                       uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID             uint64     `gorm:"column:employment_id;not null"`
	CertificateType          string     `gorm:"column:certificate_type;size:48;not null"`
	PurposeCiphertext        []byte     `gorm:"column:purpose_ciphertext;type:varbinary(2048)"`
	Status                   string     `gorm:"column:status;size:24;not null;default:submitted"`
	IssuedNo                 *string    `gorm:"column:issued_no;size:64"`
	IssuedAt                 *time.Time `gorm:"column:issued_at"`
	IssuedByMembershipID     *uint64    `gorm:"column:issued_by_membership_id"`
	ValidFrom                *time.Time `gorm:"column:valid_from;type:date"`
	ValidTo                  *time.Time `gorm:"column:valid_to;type:date"`
	RejectedReasonCiphertext []byte     `gorm:"column:rejected_reason_ciphertext;type:varbinary(2048)"`
	CreatedAt                time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt                time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (CertificateRequest) TableName() string { return "certificate_requests" }

// CertificateRequestView is the API projection of a certificate request.
type CertificateRequestView struct {
	RequestID       string     `json:"requestId"`
	EmploymentID    string     `json:"employmentId"`
	CertificateType string     `json:"certificateType"`
	Purpose         string     `json:"purpose,omitempty"`
	Status          string     `json:"status"`
	IssuedNo        *string    `json:"issuedNo,omitempty"`
	IssuedAt        *time.Time `json:"issuedAt,omitempty"`
	ValidFrom       *string    `json:"validFrom,omitempty"`
	ValidTo         *string    `json:"validTo,omitempty"`
	RejectedReason  string     `json:"rejectedReason,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// RequestCertificateInput submits a certificate request for one employment.
type RequestCertificateInput struct {
	EmploymentID    uint64
	CertificateType string
	Purpose         string
}

// RequestCertificate creates a certificate request for the caller's employment
// (or a given employment when an operator submits on behalf of an employee).
func (s *Service) RequestCertificate(ctx context.Context, input RequestCertificateInput) (CertificateRequestView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CertificateRequestView{}, err
	}
	certificateType := strings.TrimSpace(input.CertificateType)
	if certificateType == "" || len(certificateType) > 48 {
		return CertificateRequestView{}, apperr.Validation(apperr.FieldError{Field: "certificateType", Code: "INVALID_TYPE", Message: "证明类型不能为空且不超过 48 个字符。"})
	}
	employmentID := input.EmploymentID
	if employmentID == 0 {
		self, selfErr := s.selfEmploymentID(ctx)
		if selfErr != nil {
			return CertificateRequestView{}, selfErr
		}
		employmentID = self
	}
	id, err := s.store.NewID()
	if err != nil {
		return CertificateRequestView{}, apperr.Internal
	}
	record := CertificateRequest{
		TenantID: actor.TenantID, ID: id, EmploymentID: employmentID,
		CertificateType: certificateType, Status: CertificateSubmitted,
	}
	if purpose := strings.TrimSpace(input.Purpose); purpose != "" {
		ciphertext, cipherErr := s.cipher.EncryptString(purpose)
		if cipherErr != nil {
			return CertificateRequestView{}, apperr.Internal
		}
		record.PurposeCiphertext = ciphertext
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateCertificateRequest(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "employee.certificate.request", "certificate_request", id)
	})
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	return s.certificateRequestView(record), nil
}

// ListCertificates lists certificate requests. Operators holding
// employee.document.read see every request; employees only see their own.
func (s *Service) ListCertificates(ctx context.Context, status string, allVisible bool) ([]CertificateRequestView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	var employmentIDs []uint64
	if allVisible {
		scope, scopeErr := s.scopedEmploymentIDs(ctx)
		if scopeErr != nil {
			return nil, scopeErr
		}
		employmentIDs = scope
	} else {
		self, selfErr := s.selfEmploymentID(ctx)
		if selfErr != nil {
			return nil, selfErr
		}
		employmentIDs = []uint64{self}
	}
	records, err := s.store.CertificateRequests(ctx, actor.TenantID, employmentIDs, strings.TrimSpace(status), 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]CertificateRequestView, 0, len(records))
	for _, record := range records {
		views = append(views, s.certificateRequestView(record))
	}
	return views, nil
}

// IssueCertificateInput issues an approved certificate.
type IssueCertificateInput struct {
	ValidFrom string
	ValidTo   string
}

// IssueCertificate marks a request issued with a generated certificate number.
func (s *Service) IssueCertificate(ctx context.Context, requestID uint64, input IssueCertificateInput) (CertificateRequestView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CertificateRequestView{}, err
	}
	record, err := s.store.CertificateRequestByID(ctx, actor.TenantID, requestID)
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	if record.Status == CertificateIssued {
		return s.certificateRequestView(record), nil
	}
	if record.Status != CertificateSubmitted {
		return CertificateRequestView{}, apperr.InvalidState.WithDetail("只有已提交的证明申请可以开具。")
	}
	now := s.now().UTC()
	issuedNo := fmt.Sprintf("CERT-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(record.ID, 36)))
	var validFrom, validTo *time.Time
	if trimmed := strings.TrimSpace(input.ValidFrom); trimmed != "" {
		parsed, parseErr := parseDate(trimmed)
		if parseErr != nil {
			return CertificateRequestView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
		}
		validFrom = &parsed
	}
	if trimmed := strings.TrimSpace(input.ValidTo); trimmed != "" {
		parsed, parseErr := parseDate(trimmed)
		if parseErr != nil {
			return CertificateRequestView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_DATE", Message: "失效日期格式应为 YYYY-MM-DD。"})
		}
		if validFrom != nil && !parsed.After(*validFrom) {
			return CertificateRequestView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_PERIOD", Message: "失效日期必须晚于生效日期。"})
		}
		validTo = &parsed
	}
	membershipID := actor.MembershipID
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateCertificateRequest(tx, actor.TenantID, requestID, map[string]any{
			"status": CertificateIssued, "issued_no": issuedNo, "issued_at": now,
			"issued_by_membership_id": membershipID, "valid_from": validFrom, "valid_to": validTo,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "employee.certificate.issue", "certificate_request", requestID)
	})
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	updated, err := s.store.CertificateRequestByID(ctx, actor.TenantID, requestID)
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	return s.certificateRequestView(updated), nil
}

// RejectCertificate rejects a submitted request with an encrypted reason.
func (s *Service) RejectCertificate(ctx context.Context, requestID uint64, reason string) (CertificateRequestView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return CertificateRequestView{}, err
	}
	record, err := s.store.CertificateRequestByID(ctx, actor.TenantID, requestID)
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	if record.Status != CertificateSubmitted {
		return CertificateRequestView{}, apperr.InvalidState.WithDetail("只有已提交的证明申请可以驳回。")
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" || len(trimmed) > 500 {
		return CertificateRequestView{}, apperr.Validation(apperr.FieldError{Field: "reason", Code: "INVALID_REASON", Message: "驳回原因不能为空且不超过 500 个字符。"})
	}
	ciphertext, cipherErr := s.cipher.EncryptString(trimmed)
	if cipherErr != nil {
		return CertificateRequestView{}, apperr.Internal
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := s.store.UpdateCertificateRequest(tx, actor.TenantID, requestID, map[string]any{
			"status": CertificateRejected, "rejected_reason_ciphertext": ciphertext,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "employee.certificate.reject", "certificate_request", requestID)
	})
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	updated, err := s.store.CertificateRequestByID(ctx, actor.TenantID, requestID)
	if err != nil {
		return CertificateRequestView{}, apperr.From(err)
	}
	return s.certificateRequestView(updated), nil
}

// scopedEmploymentIDs returns the employments the caller may operate on. It uses
// the same employee data scope as the directory so HR only sees its own range.
func (s *Service) scopedEmploymentIDs(ctx context.Context) ([]uint64, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	employeeIDs, scopeErr := s.scopedEmployeeIDs(ctx, actor)
	if scopeErr != nil {
		return nil, scopeErr
	}
	if employeeIDs == nil {
		// Tenant or organization scope: every employment in the tenant.
		return s.store.EmploymentIDsByTenant(ctx, actor.TenantID, 500)
	}
	ids := make([]uint64, 0, len(employeeIDs))
	for employeeID := range employeeIDs {
		ids = append(ids, employeeID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	employments, empErr := s.store.EmploymentsByEmployeeIDs(ctx, actor.TenantID, ids)
	if empErr != nil {
		return nil, apperr.From(empErr)
	}
	result := make([]uint64, 0, len(employments))
	for _, employment := range employments {
		result = append(result, employment.ID)
	}
	return result, nil
}

func (s *Service) certificateRequestView(record CertificateRequest) CertificateRequestView {
	view := CertificateRequestView{
		RequestID:       ids.Encode(ids.CertificateRequest, record.ID),
		EmploymentID:    ids.Encode(ids.Employment, record.EmploymentID),
		CertificateType: record.CertificateType, Status: record.Status,
		IssuedNo: record.IssuedNo, IssuedAt: record.IssuedAt, CreatedAt: record.CreatedAt,
	}
	if len(record.PurposeCiphertext) > 0 {
		if purpose, decryptErr := s.cipher.DecryptString(record.PurposeCiphertext); decryptErr == nil {
			view.Purpose = purpose
		}
	}
	if len(record.RejectedReasonCiphertext) > 0 {
		if reason, decryptErr := s.cipher.DecryptString(record.RejectedReasonCiphertext); decryptErr == nil {
			view.RejectedReason = reason
		}
	}
	if record.ValidFrom != nil {
		formatted := record.ValidFrom.Format("2006-01-02")
		view.ValidFrom = &formatted
	}
	if record.ValidTo != nil {
		formatted := record.ValidTo.Format("2006-01-02")
		view.ValidTo = &formatted
	}
	return view
}

// selfEmploymentID resolves the caller's own employment from the linked employee.
func (s *Service) selfEmploymentID(ctx context.Context) (uint64, error) {
	employeeID, ok := s.identity.SelfEmployeeID(ctx)
	if !ok {
		return 0, apperr.PermissionDenied.WithDetail("当前成员未关联员工档案。")
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return 0, err
	}
	employments, err := s.store.EmploymentsForEmployee(ctx, actor.TenantID, employeeID)
	if err != nil {
		return 0, apperr.From(err)
	}
	for _, employment := range employments {
		if employment.Status == EmploymentActive || employment.Status == EmploymentProbation {
			return employment.ID, nil
		}
	}
	if len(employments) > 0 {
		return employments[0].ID, nil
	}
	return 0, apperr.New(409, "NO_ELIGIBLE_EMPLOYMENT", "No eligible employment", "当前没有可用的用工关系。")
}
