package knowledge

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

func TestPrivateResumeSourceEncryptedAndCandidateScoped(t *testing.T) {
	s, store, ctx, db := newTestService(t)
	const candidate = 8001
	plain := []byte("姓名：测试简历原件")
	var file uint64
	if err := s.StorePrivateResumeSource(ctx, candidate, "text/plain", plain, func(_ *gorm.DB, id uint64) error {
		file = id
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	metadata, err := store.FileObjectByID(ctx, testTenantID, file)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := s.blob.Get(ctx, metadata.ObjectKey)
	if err != nil || bytes.Contains(sealed, plain) || metadata.EncryptionKeyVersion == nil {
		t.Fatalf("source was not encrypted: %v", err)
	}
	var published int64
	if err := db.Model(&Document{}).Where("tenant_id = ? AND file_object_id = ?", testTenantID, file).Count(&published).Error; err != nil || published != 0 {
		t.Fatalf("source appeared in knowledge documents: count %d, %v", published, err)
	}
	if mime, actual, err := s.ReadPrivateResumeSource(ctx, candidate, file); err != nil || mime != "text/plain" || !bytes.Equal(plain, actual) {
		t.Fatalf("could not read authorized attachment: %v", err)
	}
	if _, _, err := s.ReadPrivateResumeSource(ctx, candidate+1, file); !errors.Is(err, apperr.NotFound) {
		t.Fatalf("different candidate read returned %v", err)
	}
	otherTenant := tenant.WithContext(context.Background(), tenant.Context{TenantID: testTenantID + 1, UserID: testUserID, MembershipID: testMembershipID})
	if _, _, err := s.ReadPrivateResumeSource(otherTenant, candidate, file); !errors.Is(err, apperr.NotFound) {
		t.Fatalf("different tenant read returned %v", err)
	}
	if err := s.StorePrivateResumeSource(ctx, candidate, "text/plain", plain, func(_ *gorm.DB, id uint64) error {
		file = id
		return apperr.InvalidState
	}); !errors.Is(err, apperr.InvalidState) {
		t.Fatalf("failed attachment = %v", err)
	}
	if _, err := store.FileObjectByID(ctx, testTenantID, file); !errors.Is(err, apperr.NotFound) {
		t.Fatalf("failed attachment left metadata: %v", err)
	}
	if _, err := s.blob.Get(ctx, resumeSourceKey(testTenantID, candidate, file)); err == nil {
		t.Fatal("failed attachment left an unlinked blob")
	}
}
