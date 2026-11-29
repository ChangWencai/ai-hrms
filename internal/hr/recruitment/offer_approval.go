package recruitment

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/inbox"
	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/workflow"
	"gorm.io/gorm"
)

const offerApprovalConsumer = "recruitment.offer_approval"

func (s *Service) subscribeOfferApproval(ctx context.Context, broker messaging.Broker, boxes *inbox.Store) error {
	for _, eventType := range []string{workflow.EventInstanceCompleted, workflow.EventInstanceRejected, workflow.EventInstanceCancelled} {
		durable := offerApprovalConsumer + "." + eventType
		if err := broker.Subscribe(ctx, messaging.SubjectForType(eventType), durable, durable,
			func(ctx context.Context, message messaging.Message) error {
				return s.handleOfferApproval(ctx, boxes, message)
			}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) handleOfferApproval(ctx context.Context, boxes *inbox.Store, message messaging.Message) error {
	envelope := message.Envelope
	var decision, target string
	switch envelope.Type {
	case workflow.EventInstanceCompleted:
		decision, target = workflow.InstanceCompleted, OfferApproved
	case workflow.EventInstanceRejected:
		decision, target = workflow.InstanceRejected, OfferRejected
	case workflow.EventInstanceCancelled:
		decision, target = workflow.InstanceCancelled, OfferCancelled
	default:
		return nil
	}
	var payload struct {
		SubjectType string `json:"subjectType"`
		SubjectID   string `json:"subjectId"`
		InstanceID  string `json:"workflowInstanceId"`
	}
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return err
	}
	if payload.SubjectType != workflow.SubjectOffer {
		return nil
	}
	if envelope.Source != messaging.SourceForType(envelope.Type) || envelope.TenantID == 0 || envelope.EventID.IsZero() || boxes == nil || s.workflow == nil {
		return errors.New("invalid offer approval delivery or configuration")
	}
	offerID, err := ids.Decode(ids.Reference, payload.SubjectID)
	if err != nil {
		return err
	}
	instanceID, err := ids.Decode(ids.WorkflowInst, payload.InstanceID)
	if err != nil {
		return err
	}
	// The event is a notification, not authorization: verify the committed decision.
	instance, err := s.workflow.OfferApproval(ctx, envelope.TenantID, instanceID)
	if apperr.Is(err, "RESOURCE_NOT_FOUND") {
		return nil
	}
	if err != nil {
		return err
	}
	if instance.SubjectID != offerID || instance.Status != decision {
		return nil
	}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, err := boxes.Process(ctx, tx, offerApprovalConsumer, envelope, func(tx *gorm.DB) error {
			return tx.Model(&Offer{}).Where("tenant_id = ? AND id = ? AND workflow_instance_id = ? AND status = ?",
				envelope.TenantID, offerID, instanceID, OfferPendingApproval).Update("status", target).Error
		})
		return err
	})
}
