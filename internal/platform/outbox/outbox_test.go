package outbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/platform/messaging"
	"example.com/aihr/hrms/internal/platform/store"
	"example.com/aihr/hrms/internal/platform/types"
	"gorm.io/gorm"
)

type recordingPublisher struct {
	mu        sync.Mutex
	published []messaging.Envelope
	failNext  bool
}

func (p *recordingPublisher) Publish(_ context.Context, envelope messaging.Envelope) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failNext {
		p.failNext = false
		return errors.New("broker unavailable")
	}
	p.published = append(p.published, envelope)
	return nil
}

func newTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	connections, err := store.OpenSQLite("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("OpenSQLite() error = %v", err)
	}
	t.Cleanup(func() { _ = connections.Close() })
	if err := store.AutoMigrate(connections.DB, &Event{}); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	return connections.DB
}

func newTestWriter(t *testing.T) *Writer {
	t.Helper()
	counter := uint64(0)
	writer, err := NewWriter(func() (uint64, error) {
		counter++
		return counter, nil
	})
	if err != nil {
		t.Fatalf("NewWriter() error = %v", err)
	}
	return writer
}

func TestAppendAndRelayPublishesCommittedEvent(t *testing.T) {
	db := newTestDatabase(t)
	writer := newTestWriter(t)
	publisher := &recordingPublisher{}
	relay, err := NewRelay(db, publisher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("NewRelay() error = %v", err)
	}

	eventID, err := writer.Append(db, 7, NewEvent{
		AggregateType:    "leave_application",
		AggregateID:      44,
		AggregateVersion: 2,
		Type:             "com.aihr.attendance.leave_application.submitted.v1",
		Data:             map[string]string{"status": "submitted"},
	})
	if err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	if eventID.IsZero() {
		t.Fatal("Append() returned a zero event ID")
	}

	delivered, err := relay.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if delivered != 1 || len(publisher.published) != 1 {
		t.Fatalf("delivered = %d, published = %d", delivered, len(publisher.published))
	}
	envelope := publisher.published[0]
	if envelope.TenantID != 7 || envelope.AggregateVersion != 2 {
		t.Fatalf("envelope = %+v", envelope)
	}
	if envelope.Subject != "hr.v1.attendance.leave_application.submitted" {
		t.Fatalf("subject = %q", envelope.Subject)
	}

	var rows []Event
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if rows[0].PublishedAt == nil {
		t.Fatal("outbox row was not marked as published")
	}

	if delivered, err := relay.RunOnce(context.Background()); err != nil || delivered != 0 {
		t.Fatalf("second RunOnce() = %d, %v; want 0, nil", delivered, err)
	}
}

func TestRelayKeepsEventPendingOnPublishFailure(t *testing.T) {
	db := newTestDatabase(t)
	writer := newTestWriter(t)
	publisher := &recordingPublisher{failNext: true}
	relay, err := NewRelay(db, publisher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("NewRelay() error = %v", err)
	}
	if _, err := writer.Append(db, 7, NewEvent{AggregateType: "employee", AggregateID: 1, AggregateVersion: 1, Type: "com.aihr.employee.created.v1", Data: map[string]int{"n": 1}}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	if _, err := relay.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	var row Event
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("First() error = %v", err)
	}
	if row.PublishedAt != nil {
		t.Fatal("failed event was marked as published")
	}
	if row.PublishAttempts != 1 || row.LastErrorCode == nil {
		t.Fatalf("failure accounting = attempts %d, code %v", row.PublishAttempts, row.LastErrorCode)
	}
	// 连续失败时计数持续累加且事件保持未发布状态:这是日志与告警判定
	// 「持续失败」的依据,必须能被观察到。
	publisher.failNext = true
	if _, relayErr := relay.RunOnce(context.Background()); relayErr != nil {
		t.Fatalf("second relay: %v", relayErr)
	}
	var again Event
	if findErr := db.Where("id = ?", row.ID).First(&again).Error; findErr != nil {
		t.Fatalf("reload: %v", findErr)
	}
	if again.PublishAttempts != 2 {
		t.Fatalf("attempts = %d, want 2", again.PublishAttempts)
	}
	if again.PublishedAt != nil {
		t.Fatal("failed event must stay unpublished")
	}
	// The next pass retries and succeeds.
	if delivered, err := relay.RunOnce(context.Background()); err != nil || delivered != 1 {
		t.Fatalf("retry RunOnce() = %d, %v", delivered, err)
	}
}

func TestAppendValidatesEvent(t *testing.T) {
	db := newTestDatabase(t)
	writer := newTestWriter(t)
	if _, err := writer.Append(db, 0, NewEvent{AggregateType: "x", AggregateID: 1, AggregateVersion: 1, Type: "t", Data: map[string]int{}}); err == nil {
		t.Fatal("Append accepted a missing tenant")
	}
	if _, err := writer.Append(db, 1, NewEvent{AggregateType: "", AggregateID: 1, AggregateVersion: 1, Type: "t", Data: map[string]int{}}); err == nil {
		t.Fatal("Append accepted a missing aggregate type")
	}
	if _, err := writer.Append(db, 1, NewEvent{AggregateType: "x", AggregateID: 1, AggregateVersion: 1, Type: "t"}); err == nil {
		t.Fatal("Append accepted missing data")
	}
}

var _ = types.UUID{}
var _ = time.Now
