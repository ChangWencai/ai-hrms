package recruitment

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------- offers

// ListOffers returns recent offers for one application without private terms.
func (s *Service) ListOffers(ctx context.Context, applicationID uint64) ([]OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID); err != nil {
		return nil, apperr.From(err)
	}
	records, err := s.store.OffersByApplication(ctx, actor.TenantID, applicationID)
	if err != nil {
		return nil, apperr.From(err)
	}
	items := make([]OfferView, 0, len(records))
	for _, record := range records {
		items = append(items, offerView(record))
	}
	return items, nil
}

// CreateOfferInput creates an offer draft.
type CreateOfferInput struct {
	Compensation string
	Currency     string
	ExpiresAt    string
}

// CreateOffer creates a draft offer for the application.
func (s *Service) CreateOffer(ctx context.Context, applicationID uint64, input CreateOfferInput) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	application, err := s.store.ApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	if application.Status != ApplicationActive || application.StageCode != StageOffer {
		return OfferView{}, apperr.InvalidState.WithDetail("只有进入 Offer 阶段的申请可以创建 Offer。")
	}
	if existing, lookupErr := s.store.OfferByApplication(ctx, nil, actor.TenantID, applicationID); lookupErr == nil {
		return offerView(existing), nil
	}
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" {
		currency = "CNY"
	}
	var compensationCipher []byte
	if trimmed := strings.TrimSpace(input.Compensation); trimmed != "" {
		compensationCipher, err = s.cipher.EncryptString(trimmed)
		if err != nil {
			return OfferView{}, apperr.Internal
		}
	}
	var expiresAt *time.Time
	if trimmed := strings.TrimSpace(input.ExpiresAt); trimmed != "" {
		parsed, parseErr := time.Parse(time.RFC3339, trimmed)
		if parseErr != nil {
			parsed, parseErr = time.Parse("2006-01-02", trimmed)
		}
		if parseErr != nil {
			return OfferView{}, apperr.Validation(apperr.FieldError{Field: "expiresAt", Code: "INVALID_TIMESTAMP", Message: "有效期必须为 RFC3339 或 YYYY-MM-DD 格式。"})
		}
		parsed = parsed.UTC()
		expiresAt = &parsed
	}
	now := s.now().UTC()
	offerID, err := s.newID()
	if err != nil {
		return OfferView{}, err
	}
	record := Offer{
		TenantID:               actor.TenantID,
		ID:                     offerID,
		ApplicationID:          applicationID,
		OfferNo:                fmt.Sprintf("OFFER-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(offerID, 36))),
		Status:                 OfferDraft,
		CompensationCiphertext: compensationCipher,
		CurrencyCode:           currency,
		ExpiresAt:              expiresAt,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateOffer(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "recruitment.offer.create", "offer", offerID)
	})
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	return offerView(record), nil
}

// SubmitOffer links a draft to Workflow without committing either side alone.
func (s *Service) SubmitOffer(ctx context.Context, offerID uint64) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	record, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	if record.WorkflowInstanceID != nil {
		return offerView(record), nil // Submission is one-shot for an immutable offer.
	}
	if record.Status != OfferDraft {
		return OfferView{}, apperr.InvalidState.WithDetail("只有草稿状态的 Offer 可以提交审批。")
	}
	if s.workflow == nil {
		return OfferView{}, apperr.DependencyUnavailable
	}
	err = s.workflow.StartOfferApproval(ctx, workflow.StartRequest{
		TenantID: actor.TenantID, SubjectType: workflow.SubjectOffer, SubjectID: offerID, RequesterMembershipID: actor.MembershipID,
	}, func(tx *gorm.DB, instance workflow.Instance) error {
		if err := transitionActiveOffer(tx, actor.TenantID, record, OfferDraft, map[string]any{
			"status": OfferPendingApproval, "workflow_instance_id": instance.ID,
		}); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, "recruitment.offer.submit", "offer", offerID)
	})
	if err != nil && !apperr.Is(err, "RESOURCE_VERSION_CONFLICT") {
		return OfferView{}, apperr.From(err)
	}
	updated, readErr := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if readErr != nil {
		return OfferView{}, apperr.From(readErr)
	}
	if err != nil && updated.WorkflowInstanceID == nil {
		return OfferView{}, err
	}
	return offerView(updated), nil
}

// IssueOffer sends a workflow-approved offer.
func (s *Service) IssueOffer(ctx context.Context, offerID uint64) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	record, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	if record.Status == OfferIssued {
		return offerView(record), nil
	}
	if record.Status != OfferApproved || record.WorkflowInstanceID == nil {
		return OfferView{}, apperr.InvalidState.WithDetail("只有审批通过的 Offer 可以发放。")
	}
	now := s.now().UTC()
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if updateErr := transitionActiveOffer(tx, actor.TenantID, record, OfferApproved, map[string]any{
			"status": OfferIssued, "issued_at": now,
		}); updateErr != nil {
			return updateErr
		}
		return s.recordAudit(ctx, tx, "recruitment.offer.issue", "offer", offerID)
	})
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	updated, err := s.store.OfferByID(ctx, actor.TenantID, offerID)
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	return offerView(updated), nil
}

// RespondOfferInput records the candidate's decision.
type RespondOfferInput struct {
	Accepted bool
}

// RespondOffer accepts or declines an issued offer.
func (s *Service) RespondOffer(ctx context.Context, offerID uint64, input RespondOfferInput) (OfferView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return OfferView{}, err
	}
	targetStatus := OfferDeclined
	applicationStage, applicationStatus := StageRejected, ApplicationRejected
	if input.Accepted {
		targetStatus = OfferAccepted
		applicationStage, applicationStatus = StageHired, ApplicationHired
	}
	var record Offer
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		record, err = s.store.OfferByIDTx(tx, actor.TenantID, offerID)
		if err != nil {
			return err
		}
		if record.Status == targetStatus {
			return nil
		}
		if record.Status != OfferIssued {
			return apperr.InvalidState.WithDetail("只有已发放的 Offer 可以登记候选人答复。")
		}
		now := s.now().UTC()
		if err := transitionOffer(tx, actor.TenantID, offerID, OfferIssued, map[string]any{
			"status": targetStatus, "responded_at": now,
		}); err != nil {
			return err
		}
		result := tx.Model(&Application{}).Where("tenant_id = ? AND id = ? AND stage_code = ? AND status = ?",
			actor.TenantID, record.ApplicationID, StageOffer, ApplicationActive).
			Updates(map[string]any{"stage_code": applicationStage, "status": applicationStatus})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return apperr.InvalidState.WithDetail("只有仍在 Offer 阶段的申请可以登记候选人答复。")
		}
		if input.Accepted {
			if _, err := s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
				AggregateType: "offer", AggregateID: offerID, AggregateVersion: 1,
				Type: EventOfferAccepted, OccurredAt: now,
				Data: offerAcceptedPayload{OfferID: ids.Encode(ids.Offer, offerID), RecordedByMembershipID: ids.Encode(ids.Membership, actor.MembershipID)},
			}); err != nil {
				return err
			}
		}
		record.Status, record.RespondedAt = targetStatus, &now
		return s.recordAudit(ctx, tx, "recruitment.offer.respond", "offer", offerID)
	})
	if err != nil {
		return OfferView{}, apperr.From(err)
	}
	return offerView(record), nil
}

// transitionOffer ensures a stale action cannot overwrite another decision.
func transitionOffer(tx *gorm.DB, tenantID, offerID uint64, from string, updates map[string]any) error {
	result := tx.Model(&Offer{}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, offerID, from).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return apperr.VersionConflict
	}
	return nil
}

// transitionActiveOffer keeps submission and issue from racing an application close.
func transitionActiveOffer(tx *gorm.DB, tenantID uint64, offer Offer, from string, updates map[string]any) error {
	active := tx.Model(&Application{}).Select("1").Where("tenant_id = ? AND id = ? AND stage_code = ? AND status = ?",
		tenantID, offer.ApplicationID, StageOffer, ApplicationActive)
	return transitionOffer(tx.Where("EXISTS (?)", active), tenantID, offer.ID, from, updates)
}

func offerView(record Offer) OfferView {
	view := OfferView{
		OfferID:        ids.Encode(ids.Offer, record.ID),
		OfferNo:        record.OfferNo,
		ApplicationID:  ids.Encode(ids.Application, record.ApplicationID),
		Status:         record.Status,
		Currency:       record.CurrencyCode,
		IssuedAt:       record.IssuedAt,
		ExpiresAt:      record.ExpiresAt,
		RespondedAt:    record.RespondedAt,
		AllowedActions: []string{},
		CreatedAt:      record.CreatedAt,
	}
	if record.WorkflowInstanceID != nil {
		view.WorkflowInstanceID = ids.Encode(ids.WorkflowInst, *record.WorkflowInstanceID)
	}
	switch record.Status {
	case OfferDraft:
		view.AllowedActions = append(view.AllowedActions, "submit")
	case OfferApproved:
		view.AllowedActions = append(view.AllowedActions, "issue")
	case OfferIssued:
		view.AllowedActions = append(view.AllowedActions, "respond")
	}
	return view
}
