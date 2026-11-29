package recruitment

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"gorm.io/gorm"
)

const (
	// EventOfferAccepted requests onboarding for a durably accepted offer.
	EventOfferAccepted = "com.aihr.recruitment.offer.accepted.v1"
	// OfferOnboardingConsumerCode identifies the Inbox and broker consumer.
	OfferOnboardingConsumerCode = "recruitment.offer_onboarding"
)

type offerAcceptedPayload struct {
	OfferID                string `json:"offerId"`
	RecordedByMembershipID string `json:"recordedByMembershipId"`
}

// SubscribeOfferEvents registers offer approval and onboarding consumers.
func (s *Service) SubscribeOfferEvents(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	if broker == nil || boxes == nil || s.provisioner == nil {
		return errors.New("offer onboarding requires a broker, inbox and replay-safe hire provisioner")
	}
	if s.workflow != nil {
		if err := s.subscribeOfferApproval(ctx, broker, boxes); err != nil {
			return err
		}
	}
	return broker.Subscribe(ctx, messaging.SubjectForType(EventOfferAccepted), OfferOnboardingConsumerCode, OfferOnboardingConsumerCode,
		func(ctx context.Context, message messaging.Message) error {
			return s.HandleOfferAccepted(ctx, boxes, message)
		})
}

// HandleOfferAccepted provisions onboarding and records the candidate link.
// Employee commits in its own domain transaction. It reuses the same draft on
// retry if the link transaction or the broker acknowledgement fails later.
func (s *Service) HandleOfferAccepted(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	envelope := message.Envelope
	if envelope.Type != EventOfferAccepted {
		return nil
	}
	if envelope.Source != messaging.SourceForType(EventOfferAccepted) || envelope.TenantID == 0 || envelope.EventID.IsZero() {
		return errors.New("invalid offer acceptance envelope")
	}
	if boxes == nil || s.provisioner == nil {
		return errors.New("offer onboarding requires an inbox and replay-safe hire provisioner")
	}
	var payload offerAcceptedPayload
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return errors.New("invalid offer acceptance payload")
	}
	offerID, err := ids.Decode(ids.Offer, payload.OfferID)
	if err != nil {
		return err
	}
	membershipID, err := ids.Decode(ids.Membership, payload.RecordedByMembershipID)
	if err != nil {
		return err
	}
	candidateID, result, err := s.provisionAcceptedOffer(ctx, envelope.TenantID, offerID, membershipID)
	if err != nil {
		return err
	}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, err := boxes.Process(ctx, tx, OfferOnboardingConsumerCode, envelope, func(tx *gorm.DB) error {
			if result.EmployeeID == 0 { // A previous delivery has already linked the candidate.
				return nil
			}
			return linkHireConversion(tx, envelope.TenantID, candidateID, result)
		})
		return err
	})
}

func (s *Service) provisionAcceptedOffer(ctx context.Context, tenantID, offerID, membershipID uint64) (uint64, employee.HireOnboardingResult, error) {
	var empty employee.HireOnboardingResult
	offer, err := s.store.OfferByID(ctx, tenantID, offerID)
	if err != nil {
		return 0, empty, err
	}
	if offer.Status != OfferAccepted || offer.RespondedAt == nil {
		return 0, empty, apperr.InvalidState.WithDetail("只有已接受的 Offer 可以创建入职办理。")
	}
	application, err := s.store.ApplicationByID(ctx, tenantID, offer.ApplicationID)
	if err != nil {
		return 0, empty, err
	}
	if application.Status != ApplicationHired {
		return 0, empty, apperr.InvalidState.WithDetail("申请尚未进入录用状态。")
	}
	candidate, profile, err := s.store.CandidateByID(ctx, tenantID, application.CandidateID)
	if err != nil {
		return 0, empty, err
	}
	if candidate.ConvertedEmployeeID != nil || candidate.ConvertedEmploymentID != nil {
		if candidate.ConvertedEmployeeID == nil || candidate.ConvertedEmploymentID == nil {
			return 0, empty, errors.New("candidate has an incomplete onboarding link")
		}
		return candidate.ID, empty, nil
	}
	opening, err := s.openingByID(ctx, tenantID, application.JobOpeningID)
	if err != nil {
		return 0, empty, err
	}
	requisition, err := s.store.RequisitionByID(ctx, tenantID, opening.RequisitionID)
	if err != nil {
		return 0, empty, err
	}
	if requisition.PositionID == nil || *requisition.PositionID == 0 {
		return 0, empty, apperr.DependencyUnavailable.WithDetail("招聘需求尚未配置岗位，无法创建入职办理。")
	}
	candidateName, err := s.cipher.DecryptString(profile.FullNameCiphertext)
	if err != nil {
		return 0, empty, errors.New("could not read the candidate name for onboarding")
	}
	result, err := s.provisioner.ProvisionOnboardingFromHire(ctx, tenantID, membershipID, employee.HireOnboardingInput{
		CandidateName: candidateName,
		DepartmentID:  requisition.DepartmentID,
		PositionID:    *requisition.PositionID,
		HiredOn:       offer.RespondedAt.UTC().Format("2006-01-02"),
		SourceRef:     ids.Encode(ids.Candidate, candidate.ID),
	})
	if err != nil {
		return 0, empty, err
	}
	if result.EmployeeID == 0 || result.EmploymentID == 0 {
		return 0, empty, errors.New("employee onboarding returned incomplete references")
	}
	return candidate.ID, result, nil
}

func linkHireConversion(tx *gorm.DB, tenantID, candidateID uint64, hire employee.HireOnboardingResult) error {
	result := tx.Model(&Candidate{}).
		Where("tenant_id = ? AND id = ? AND converted_employee_id IS NULL AND converted_employment_id IS NULL", tenantID, candidateID).
		Updates(map[string]any{"status": CandidateHired, "converted_employee_id": hire.EmployeeID, "converted_employment_id": hire.EmploymentID})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	var candidate Candidate
	if err := tx.Where("tenant_id = ? AND id = ?", tenantID, candidateID).First(&candidate).Error; err != nil {
		return err
	}
	if candidate.ConvertedEmployeeID != nil && *candidate.ConvertedEmployeeID == hire.EmployeeID &&
		candidate.ConvertedEmploymentID != nil && *candidate.ConvertedEmploymentID == hire.EmploymentID {
		return nil
	}
	return apperr.VersionConflict.WithDetail("候选人已有不同的入职记录。")
}
