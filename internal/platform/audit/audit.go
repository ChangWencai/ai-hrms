package audit

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

type Event struct {
	ActionCode           string
	ResourceType         string
	ResourceID           uint64
	Outcome              string
	SourceIP             net.IP
	BeforeDiffCiphertext []byte
	AfterDiffCiphertext  []byte
}

var ErrDenied = errors.New("operation denied")

type record struct {
	TenantID             uint64    `gorm:"column:tenant_id"`
	ID                   uint64    `gorm:"column:id"`
	ActorType            string    `gorm:"column:actor_type"`
	ActorID              uint64    `gorm:"column:actor_id"`
	ActorMembershipID    uint64    `gorm:"column:actor_membership_id"`
	ActionCode           string    `gorm:"column:action_code"`
	ResourceType         string    `gorm:"column:resource_type"`
	ResourceID           uint64    `gorm:"column:resource_id"`
	Outcome              string    `gorm:"column:outcome"`
	RequestID            string    `gorm:"column:request_id"`
	TraceID              string    `gorm:"column:trace_id"`
	SourceIP             []byte    `gorm:"column:source_ip"`
	BeforeDiffCiphertext []byte    `gorm:"column:before_diff_ciphertext"`
	AfterDiffCiphertext  []byte    `gorm:"column:after_diff_ciphertext"`
	OccurredAt           time.Time `gorm:"column:occurred_at"`
	PolicyVersion        string    `gorm:"column:policy_version"`
	AIRunID              uint64    `gorm:"column:ai_run_id"`
	AIToolInvocationID   uint64    `gorm:"column:ai_tool_invocation_id"`
}

func (record) TableName() string { return "audit_events" }

type Store struct {
	db     *gorm.DB
	nextID func() (uint64, error)
}

func NewStore(db *gorm.DB, nextID func() (uint64, error)) (*Store, error) {
	if db == nil || nextID == nil {
		return nil, errors.New("audit database and ID generator are required")
	}
	return &Store{db: db, nextID: nextID}, nil
}

// Execute commits successful business changes and their audit row together.
// A failed business operation rolls back first, then records a sanitized failure event.
func (s *Store) Execute(ctx context.Context, event Event, operation func(*gorm.DB) error) error {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	if operation == nil || event.ActionCode == "" || event.ResourceType == "" {
		return errors.New("audited operation is incomplete")
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := operation(tx); err != nil {
			return err
		}
		event.Outcome = "succeeded"
		return s.append(tx, "user", actor, event)
	})
	if err == nil {
		return nil
	}

	event.Outcome = "failed"
	if errors.Is(err, ErrDenied) {
		event.Outcome = "denied"
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	auditErr := s.db.WithContext(auditCtx).Transaction(func(tx *gorm.DB) error {
		return s.append(tx, "user", actor, event)
	})
	if auditErr != nil {
		return errors.Join(err, errors.New("failed to persist audit event"))
	}
	return err
}

func (s *Store) append(tx *gorm.DB, actorType string, actor tenant.Context, event Event) error {
	id, err := s.nextID()
	if err != nil {
		return err
	}
	if event.Outcome != "succeeded" && event.Outcome != "failed" && event.Outcome != "denied" {
		return errors.New("unsupported audit outcome")
	}
	row := record{
		TenantID:             actor.TenantID,
		ID:                   id,
		ActorType:            actorType,
		ActorID:              actor.UserID,
		ActorMembershipID:    actor.MembershipID,
		ActionCode:           event.ActionCode,
		ResourceType:         event.ResourceType,
		ResourceID:           event.ResourceID,
		Outcome:              event.Outcome,
		RequestID:            actor.RequestID,
		TraceID:              actor.TraceID,
		SourceIP:             event.SourceIP,
		BeforeDiffCiphertext: event.BeforeDiffCiphertext,
		AfterDiffCiphertext:  event.AfterDiffCiphertext,
		OccurredAt:           time.Now().UTC(),
		PolicyVersion:        actor.PolicyVersion,
		AIRunID:              actor.AIRunID,
		AIToolInvocationID:   actor.AIToolInvocationID,
	}
	return tx.Select("tenant_id", "id", "actor_type", "actor_id", "actor_membership_id", "action_code", "resource_type", "resource_id", "outcome", "request_id", "trace_id", "source_ip", "before_diff_ciphertext", "after_diff_ciphertext", "occurred_at", "policy_version", "ai_run_id", "ai_tool_invocation_id").Create(&row).Error
}

// ListFilter narrows an audit query. Nil time bounds are unbounded.
type ListFilter struct {
	From              *time.Time
	To                *time.Time
	ActorMembershipID uint64
	ActionCode        string
	Outcome           string
	Category          string
	BeforeOccurredAt  *time.Time
	BeforeID          uint64
	Limit             int
}

// Summary is a sanitized audit row safe for tenant administrators.
type Summary struct {
	ID                uint64
	ActorType         string
	ActorMembershipID uint64
	ActionCode        string
	ResourceType      string
	ResourceID        uint64
	Outcome           string
	RequestID         string
	TraceID           string
	OccurredAt        time.Time
	Category          string
}

// List returns a page of sanitized audit events for the verified tenant.
func (s *Store) List(ctx context.Context, filter ListFilter) ([]Summary, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Model(&record{}).Where("tenant_id = ?", actor.TenantID)
	if filter.From != nil {
		query = query.Where("occurred_at >= ?", filter.From.UTC())
	}
	if filter.To != nil {
		query = query.Where("occurred_at <= ?", filter.To.UTC())
	}
	if filter.ActorMembershipID != 0 {
		query = query.Where("actor_membership_id = ?", filter.ActorMembershipID)
	}
	if filter.ActionCode != "" {
		query = query.Where("action_code = ?", filter.ActionCode)
	}
	if filter.Outcome != "" {
		query = query.Where("outcome = ?", filter.Outcome)
	}
	if filter.Category != "" {
		query = query.Where("action_code LIKE ?", filter.Category+".%")
	}
	if filter.BeforeOccurredAt != nil && filter.BeforeID != 0 {
		query = query.Where("(occurred_at < ?) OR (occurred_at = ? AND id < ?)", filter.BeforeOccurredAt.UTC(), filter.BeforeOccurredAt.UTC(), filter.BeforeID)
	}
	var rows []record
	if err := query.Order("occurred_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, errors.New("could not read audit events")
	}
	result := make([]Summary, 0, len(rows))
	for _, row := range rows {
		category := row.ActionCode
		if index := strings.Index(category, "."); index > 0 {
			category = category[:index]
		}
		result = append(result, Summary{
			ID:                row.ID,
			ActorType:         row.ActorType,
			ActorMembershipID: row.ActorMembershipID,
			ActionCode:        row.ActionCode,
			ResourceType:      row.ResourceType,
			ResourceID:        row.ResourceID,
			Outcome:           row.Outcome,
			RequestID:         row.RequestID,
			TraceID:           row.TraceID,
			OccurredAt:        row.OccurredAt.UTC(),
			Category:          category,
		})
	}
	return result, nil
}
