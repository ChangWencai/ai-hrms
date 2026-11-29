package attendance

import (
	"context"
	"errors"

	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

const (
	leaveSubmitOperation      = "attendance.leave.submit"
	adjustmentSubmitOperation = "attendance.adjustment.submit"
	aiOperationSuffix         = ".ai"
)

// AI submissions use a separate namespace: a client-provided HTTP key cannot
// create a receipt that the AI runner will mistake for its own committed write.
func submissionOperation(actor tenant.Context, operation string) string {
	if actor.AIRunID != 0 && actor.AIToolInvocationID != 0 {
		return operation + aiOperationSuffix
	}
	return operation
}

func (s *Service) completeSubmission(ctx context.Context, tx *gorm.DB, tenantID, recordID uint64, operation, subjectType string, subjectID uint64) error {
	if operation == leaveSubmitOperation+aiOperationSuffix || operation == adjustmentSubmitOperation+aiOperationSuffix {
		return s.idempotency.CompleteDurable(ctx, tx, tenantID, recordID, 201, subjectType, subjectID)
	}
	return s.idempotency.Complete(ctx, tx, tenantID, recordID, 201, subjectType, subjectID)
}

// CommittedAISubmission is an internal read-only lookup for the runner. The
// receipt and the business request commit together; a missing receipt never
// authorizes a new submission. No employee data or request contents are read.
func (s *Service) CommittedAISubmission(ctx context.Context, tenantID, membershipID uint64, subjectType, key string) (uint64, error) {
	var operation string
	switch subjectType {
	case SubjectLeaveApplication:
		operation = leaveSubmitOperation
	case SubjectAttendanceAdjustment:
		operation = adjustmentSubmitOperation
	default:
		return 0, errors.New("unsupported AI attendance submission subject")
	}
	if tenantID == 0 || membershipID == 0 || key == "" {
		return 0, errors.New("incomplete AI attendance receipt lookup")
	}
	var receipt struct{ ResponseRefID uint64 }
	err := s.store.DB().WithContext(ctx).Model(&idempotency.Record{}).Select("response_ref_id").
		Where("tenant_id = ? AND actor_membership_id = ? AND operation_code = ? AND idempotency_key = ?", tenantID, membershipID, operation+aiOperationSuffix, key).
		Where("status = ? AND response_status = ? AND response_ref_type = ? AND response_ref_id > 0", "completed", 201, subjectType).
		Take(&receipt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	return receipt.ResponseRefID, err
}
