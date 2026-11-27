package idempotency

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"
)

// TestStoreAndReplayResponse guards the generic API idempotency path: the first
// response must be stored so a retried request replays it verbatim instead of
// repeating the side effect (creating a second record).
func TestStoreAndReplayResponse(t *testing.T) {
	store, db := newTestStore(t)
	ctx := context.Background()
	const tenantID = uint64(9101)
	const operation = "http:POST:/v1/tenants/:tenantId/candidates"
	const key = "idem-key-1"
	body := []byte(`{"code":"x"}`)
	hash := HashRequest([]byte("POST /v1/tenants/:tenantId/candidates " + string(body)))

	var reservation Reservation
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reserved, reserveErr := store.Reserve(ctx, tx, Request{
			TenantID: tenantID, ActorMembershipID: 1,
			OperationCode: operation, Key: key, RequestHash: hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		reservation = reserved
		return nil
	}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if reservation.Replay {
		t.Fatal("first reservation must not be a replay")
	}

	// Nothing is replayable until the response is stored.
	completed, err := store.LookupCompleted(ctx, db, tenantID, operation, key)
	if err != nil {
		t.Fatalf("lookup before store: %v", err)
	}
	if completed.Found {
		t.Fatal("response must not be replayable before it is stored")
	}

	responseBody := []byte(`{"candidateId":"cand_1"}`)
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.StoreResponse(ctx, tx, tenantID, reservation.RecordID, 201, "application/json", responseBody)
	}); err != nil {
		t.Fatalf("store response: %v", err)
	}

	completed, err = store.LookupCompleted(ctx, db, tenantID, operation, key)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if !completed.Found || completed.Status != 201 {
		t.Fatalf("completed = %+v", completed)
	}
	if string(completed.Body) != string(responseBody) {
		t.Fatalf("body = %q, want %q", completed.Body, responseBody)
	}
	if completed.ContentType != "application/json" {
		t.Fatalf("content type = %q", completed.ContentType)
	}

	// Replaying the same key reports a replay, and the stored body is unchanged.
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		replayed, replayErr := store.Reserve(ctx, tx, Request{
			TenantID: tenantID, ActorMembershipID: 1,
			OperationCode: operation, Key: key, RequestHash: hash,
		})
		if replayErr != nil {
			return replayErr
		}
		if !replayed.Replay {
			t.Fatal("second reservation must be a replay")
		}
		return nil
	}); err != nil {
		t.Fatalf("reserve replay: %v", err)
	}

	// A retried request with a different body must not replay the old response.
	reuseErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, reserveErr := store.Reserve(ctx, tx, Request{
			TenantID: tenantID, ActorMembershipID: 1,
			OperationCode: operation, Key: key,
			RequestHash: HashRequest([]byte("POST /v1/tenants/:tenantId/candidates other")),
		})
		return reserveErr
	})
	if reuseErr == nil {
		t.Fatal("reusing a key with a different body must fail")
	}
}

// TestReleaseAllowsRetryAfterFailure guards the 5xx path: a failed attempt must
// release its reservation so the client can retry with the same key.
func TestReleaseAllowsRetryAfterFailure(t *testing.T) {
	store, db := newTestStore(t)
	ctx := context.Background()
	const tenantID = uint64(9102)
	const operation = "http:POST:/v1/tenants/:tenantId/roles"
	hash := HashRequest([]byte("POST roles"))

	var reservation Reservation
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reserved, reserveErr := store.Reserve(ctx, tx, Request{
			TenantID: tenantID, ActorMembershipID: 1,
			OperationCode: operation, Key: "k-fail", RequestHash: hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		reservation = reserved
		return nil
	}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.Release(ctx, tx, tenantID, reservation.RecordID)
	}); err != nil {
		t.Fatalf("release: %v", err)
	}
	// After release the same key can be claimed again without a replay.
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		again, againErr := store.Reserve(ctx, tx, Request{
			TenantID: tenantID, ActorMembershipID: 1,
			OperationCode: operation, Key: "k-fail", RequestHash: hash,
		})
		if againErr != nil {
			return againErr
		}
		if again.Replay {
			t.Fatal("released key must be claimable again, not replayed")
		}
		return nil
	}); err != nil {
		t.Fatalf("re-reserve: %v", err)
	}
}

// TestLookupCompletedReturnsRequestHash guards the replay guard: the middleware
// compares the stored digest with the incoming request so a reused key with
// different content is rejected instead of replaying an unrelated response.
func TestLookupCompletedReturnsRequestHash(t *testing.T) {
	store, db := newTestStore(t)
	ctx := context.Background()
	const tenantID = uint64(9103)
	const operation = "http:POST:/v1/tenants/:tenantId/knowledge/bases"
	const key = "hash-key-1"
	originalHash := HashRequest([]byte("POST kb alpha"))

	var reservation Reservation
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reserved, reserveErr := store.Reserve(ctx, tx, Request{
			TenantID: tenantID, ActorMembershipID: 1,
			OperationCode: operation, Key: key, RequestHash: originalHash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		reservation = reserved
		return nil
	}); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return store.StoreResponse(ctx, tx, tenantID, reservation.RecordID, 201, "application/json", []byte("{}"))
	}); err != nil {
		t.Fatalf("store response: %v", err)
	}

	completed, err := store.LookupCompleted(ctx, db, tenantID, operation, key)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if !completed.Found {
		t.Fatal("response should be replayable")
	}
	if !HashesEqual(completed.RequestHash, originalHash) {
		t.Fatalf("stored hash does not match the original request")
	}
	// A different request body must not be considered equal.
	if HashesEqual(completed.RequestHash, HashRequest([]byte("POST kb beta"))) {
		t.Fatal("different request content must not match the stored hash")
	}
}

// TestPurgeExpiredRemovesOnlyClosedWindows guards the idempotency cleanup: rows
// past expires_at are deleted while rows still inside their window survive.
func TestPurgeExpiredRemovesOnlyClosedWindows(t *testing.T) {
	store, db := newTestStore(t)
	ctx := context.Background()
	const tenantID = uint64(9201)
	hash := HashRequest([]byte("POST x"))

	insert := func(key string, expiresAt time.Time) {
		if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			_, reserveErr := store.Reserve(ctx, tx, Request{
				TenantID: tenantID, ActorMembershipID: 1,
				OperationCode: "http:POST:/v1/x", Key: key, RequestHash: hash,
			})
			return reserveErr
		}); err != nil {
			t.Fatalf("reserve %s: %v", key, err)
		}
		if err := db.WithContext(ctx).Model(&Record{}).
			Where("tenant_id = ? AND idempotency_key = ?", tenantID, key).
			Update("expires_at", expiresAt).Error; err != nil {
			t.Fatalf("set expiry %s: %v", key, err)
		}
	}
	insert("expired-key", time.Now().UTC().Add(-time.Hour))
	insert("active-key", time.Now().UTC().Add(time.Hour))

	removed, err := store.PurgeExpired(ctx, db, 100)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	var remaining []Record
	if err := db.WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&remaining).Error; err != nil {
		t.Fatalf("list records: %v", err)
	}
	if len(remaining) != 1 || remaining[0].IdempotencyKey != "active-key" {
		t.Fatalf("remaining = %+v", remaining)
	}
}
