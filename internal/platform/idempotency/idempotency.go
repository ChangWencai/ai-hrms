// Package idempotency implements API idempotency records. A reservation is
// stored inside the business transaction so a retried request replays the first
// stored outcome instead of creating a second business effect.
package idempotency

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/types"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrInProgress is returned when the first request with the same key has not
// finished yet.
var ErrInProgress = apperr.New(409, "IDEMPOTENCY_IN_PROGRESS", "Request in progress", "相同幂等键的请求正在处理中，请稍后重试。")

// Record is one idempotency record.
type Record struct {
	TenantID            uint64    `gorm:"column:tenant_id;primaryKey;autoIncrement:false;uniqueIndex:uq_idempotency_operation,priority:1"`
	ID                  uint64    `gorm:"column:id;primaryKey;autoIncrement:false"`
	ActorMembershipID   *uint64   `gorm:"column:actor_membership_id"`
	OperationCode       string    `gorm:"column:operation_code;size:96;not null;uniqueIndex:uq_idempotency_operation,priority:2"`
	IdempotencyKey      string    `gorm:"column:idempotency_key;size:128;not null;uniqueIndex:uq_idempotency_operation,priority:3"`
	RequestHash         []byte    `gorm:"column:request_hash;type:binary(32);not null"`
	ResponseStatus      *uint16   `gorm:"column:response_status"`
	ResponseRefType     *string   `gorm:"column:response_ref_type;size:48"`
	ResponseRefID       *uint64   `gorm:"column:response_ref_id"`
	ResponseBody        []byte    `gorm:"column:response_body;type:mediumblob"`
	ResponseContentType *string   `gorm:"column:response_content_type;size:64"`
	Status              string    `gorm:"column:status;size:24;not null;default:processing"`
	ExpiresAt           time.Time `gorm:"column:expires_at;not null"`
	CreatedAt           time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt           time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (Record) TableName() string { return "idempotency_records" }

// Request describes one idempotent operation.
type Request struct {
	TenantID          uint64
	ActorMembershipID uint64
	OperationCode     string
	Key               string
	RequestHash       []byte
}

// Reservation is the outcome of reserving an idempotency key.
type Reservation struct {
	RecordID uint64
	Replay   bool
	Status   int
	RefType  string
	RefID    uint64
}

// Store persists idempotency records.
type Store struct {
	nextID func() (uint64, error)
	now    func() time.Time
	ttl    time.Duration
}

// NewStore builds an idempotency store with a 24 hour window.
func NewStore(nextID func() (uint64, error)) (*Store, error) {
	if nextID == nil {
		return nil, errors.New("idempotency ID generator is required")
	}
	return &Store{nextID: nextID, now: time.Now, ttl: 24 * time.Hour}, nil
}

// HashRequest derives the canonical request digest for a body.
func HashRequest(body []byte) []byte {
	digest := sha256.Sum256(body)
	return digest[:]
}

// Reserve claims a key. Replays return the stored outcome; concurrent requests
// with a different body hash return IDEMPOTENCY_KEY_REUSED.
func (s *Store) Reserve(ctx context.Context, tx *gorm.DB, request Request) (Reservation, error) {
	if tx == nil {
		return Reservation{}, errors.New("idempotency reservation requires a transaction")
	}
	if request.TenantID == 0 || request.OperationCode == "" || request.Key == "" || len(request.RequestHash) != 32 {
		return Reservation{}, errors.New("idempotency request is incomplete")
	}
	var existing Record
	err := tx.WithContext(ctx).
		Where("tenant_id = ? AND operation_code = ? AND idempotency_key = ?", request.TenantID, request.OperationCode, request.Key).
		First(&existing).Error
	switch {
	case err == nil:
		if !equalHash(existing.RequestHash, request.RequestHash) {
			return Reservation{}, apperr.IdempotencyKeyReused
		}
		if existing.Status == "completed" {
			reservation := Reservation{RecordID: existing.ID, Replay: true, Status: 200, RefType: derefString(existing.ResponseRefType), RefID: derefUint64(existing.ResponseRefID)}
			if existing.ResponseStatus != nil {
				reservation.Status = int(*existing.ResponseStatus)
			}
			return reservation, nil
		}
		if existing.ExpiresAt.After(s.now().UTC()) {
			return Reservation{}, ErrInProgress
		}
		if err := tx.WithContext(ctx).Where("tenant_id = ? AND id = ?", existing.TenantID, existing.ID).Delete(&Record{}).Error; err != nil {
			return Reservation{}, errors.New("could not clear expired idempotency record")
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
	default:
		return Reservation{}, errors.New("could not read idempotency record")
	}

	recordID, err := s.nextID()
	if err != nil {
		return Reservation{}, errors.New("could not allocate idempotency ID")
	}
	now := s.now().UTC()
	row := Record{
		TenantID:       request.TenantID,
		ID:             recordID,
		OperationCode:  request.OperationCode,
		IdempotencyKey: request.Key,
		RequestHash:    request.RequestHash,
		Status:         "processing",
		ExpiresAt:      now.Add(s.ttl),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if request.ActorMembershipID != 0 {
		actor := request.ActorMembershipID
		row.ActorMembershipID = &actor
	}
	if insertErr := tx.WithContext(ctx).Create(&row).Error; insertErr != nil {
		// Two transactions can both observe a missing key before either inserts.
		// The unique index elects one winner. Read the winner with a locking read
		// so MySQL's repeatable-read snapshot sees the row committed by that
		// transaction, then return the same replay/conflict semantics as the
		// initial lookup.
		var raced Record
		readErr := tx.WithContext(ctx).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND operation_code = ? AND idempotency_key = ?", request.TenantID, request.OperationCode, request.Key).
			First(&raced).Error
		if readErr != nil {
			if isRetryableReservationRace(readErr) {
				// InnoDB may deadlock the losing insert transaction while it
				// resolves the unique-key race. The transaction can no longer
				// read the winning row, so let the caller retry after rollback.
				return Reservation{}, ErrInProgress
			}
			return Reservation{}, fmt.Errorf("could not reserve idempotency key after insert failure (%v): %w", insertErr, readErr)
		}
		if !equalHash(raced.RequestHash, request.RequestHash) {
			return Reservation{}, apperr.IdempotencyKeyReused
		}
		if raced.Status == "completed" {
			reservation := Reservation{RecordID: raced.ID, Replay: true, Status: 200, RefType: derefString(raced.ResponseRefType), RefID: derefUint64(raced.ResponseRefID)}
			if raced.ResponseStatus != nil {
				reservation.Status = int(*raced.ResponseStatus)
			}
			return reservation, nil
		}
		if raced.ExpiresAt.After(s.now().UTC()) {
			return Reservation{}, ErrInProgress
		}
		if err := tx.WithContext(ctx).Where("tenant_id = ? AND id = ?", raced.TenantID, raced.ID).Delete(&Record{}).Error; err != nil {
			return Reservation{}, errors.New("could not clear expired idempotency record")
		}
		if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
			return Reservation{}, fmt.Errorf("could not replace expired idempotency key: %w", err)
		}
	}
	return Reservation{RecordID: recordID}, nil
}

func isRetryableReservationRace(err error) bool {
	var mysqlErr *mysqlDriver.MySQLError
	if !errors.As(err, &mysqlErr) {
		return false
	}
	return mysqlErr.Number == 1205 || mysqlErr.Number == 1213
}

// Complete stores the first outcome for a reservation.
func (s *Store) Complete(ctx context.Context, tx *gorm.DB, tenantID, recordID uint64, status int, refType string, refID uint64) error {
	return s.complete(ctx, tx, tenantID, recordID, status, refType, refID, false)
}

// CompleteDurable stores an outcome for a business source that can be replayed
// beyond the HTTP idempotency window, including after operational cleanup.
func (s *Store) CompleteDurable(ctx context.Context, tx *gorm.DB, tenantID, recordID uint64, status int, refType string, refID uint64) error {
	return s.complete(ctx, tx, tenantID, recordID, status, refType, refID, true)
}

func (s *Store) complete(ctx context.Context, tx *gorm.DB, tenantID, recordID uint64, status int, refType string, refID uint64, durable bool) error {
	if tx == nil {
		return errors.New("idempotency completion requires a transaction")
	}
	updates := map[string]any{"status": "completed", "response_status": status}
	if durable {
		updates["expires_at"] = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)
	}
	if refType != "" {
		updates["response_ref_type"] = refType
	}
	if refID != 0 {
		updates["response_ref_id"] = refID
	}
	result := tx.WithContext(ctx).Model(&Record{}).
		Where("tenant_id = ? AND id = ?", tenantID, recordID).
		Updates(updates)
	if result.Error != nil {
		return errors.New("could not complete idempotency record")
	}
	if result.RowsAffected == 0 {
		return errors.New("idempotency record was not found")
	}
	return nil
}

// HashesEqual compares two request digests.
func HashesEqual(left, right []byte) bool {
	return equalHash(left, right)
}

func equalHash(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func derefUint64(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

var _ = types.UUID{}

// CompletedResponse is a stored response that can be replayed verbatim.
type CompletedResponse struct {
	Status      int
	ContentType string
	Body        []byte
	// RequestHash is the digest of the request that produced this response. A
	// reused key carrying different content must be rejected, not replayed.
	RequestHash []byte
	Found       bool
}

// LookupCompleted returns the stored response for a completed key, if any.
func (s *Store) LookupCompleted(ctx context.Context, db *gorm.DB, tenantID uint64, operationCode, key string) (CompletedResponse, error) {
	if db == nil {
		return CompletedResponse{}, errors.New("idempotency lookup requires a database")
	}
	var record Record
	err := db.WithContext(ctx).
		Where("tenant_id = ? AND operation_code = ? AND idempotency_key = ?", tenantID, operationCode, key).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CompletedResponse{}, nil
	}
	if err != nil {
		return CompletedResponse{}, errors.New("could not read idempotency record")
	}
	if record.Status != "completed" || record.ResponseStatus == nil {
		return CompletedResponse{}, nil
	}
	return CompletedResponse{
		Status:      int(*record.ResponseStatus),
		ContentType: derefString(record.ResponseContentType),
		Body:        record.ResponseBody,
		RequestHash: record.RequestHash,
		Found:       true,
	}, nil
}

// StoreResponse records the response of the first successful execution so a
// retried request can replay it instead of repeating the side effect.
func (s *Store) StoreResponse(ctx context.Context, tx *gorm.DB, tenantID, recordID uint64, status int, contentType string, body []byte) error {
	if tx == nil {
		return errors.New("idempotency response storage requires a transaction")
	}
	updates := map[string]any{
		"status":                "completed",
		"response_status":       status,
		"response_body":         body,
		"response_content_type": contentType,
	}
	result := tx.WithContext(ctx).Model(&Record{}).
		Where("tenant_id = ? AND id = ?", tenantID, recordID).
		Updates(updates)
	if result.Error != nil {
		return errors.New("could not store idempotency response")
	}
	if result.RowsAffected == 0 {
		return errors.New("idempotency record was not found")
	}
	return nil
}

// Release removes a reservation whose handler failed, so the client can retry.
func (s *Store) Release(ctx context.Context, tx *gorm.DB, tenantID, recordID uint64) error {
	if tx == nil {
		return errors.New("idempotency release requires a transaction")
	}
	if err := tx.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, recordID).
		Delete(&Record{}).Error; err != nil {
		return errors.New("could not release idempotency record")
	}
	return nil
}

// PurgeExpired deletes idempotency records whose window has elapsed. They are
// pure operational bookkeeping: keeping them forever grows the table without
// benefit, and the retention policy requires expiry cleanup.
func (s *Store) PurgeExpired(ctx context.Context, db *gorm.DB, limit int) (int64, error) {
	if db == nil {
		return 0, errors.New("idempotency purge requires a database")
	}
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	var ids []uint64
	if err := db.WithContext(ctx).Model(&Record{}).
		Where("expires_at < ?", s.now().UTC()).
		Limit(limit).Pluck("id", &ids).Error; err != nil {
		return 0, errors.New("could not read expired idempotency records")
	}
	if len(ids) == 0 {
		return 0, nil
	}
	result := db.WithContext(ctx).Where("id IN ?", ids).Delete(&Record{})
	if result.Error != nil {
		return 0, errors.New("could not delete expired idempotency records")
	}
	return result.RowsAffected, nil
}
