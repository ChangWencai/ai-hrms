package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/secrets"
)

func TestSealContextManifestEncryptsHashesAndExcludesRawContext(t *testing.T) {
	cipher, err := secrets.New(make([]byte, 32), []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{cipher: cipher}
	manifest := contextManifest{
		Version:           1,
		TenantID:          12,
		MembershipID:      34,
		ConversationID:    56,
		AgentVersionID:    78,
		ConfigurationHash: strings.Repeat("a", 64),
		PermissionHash:    hashStrings([]string{"employee.read"}),
		ToolCodes:         []string{"employee.lookup"},
		InputHash:         hashStrings([]string{"private question"}),
		MemoryHash:        hashStrings(nil),
		HistoryHash:       hashStrings(nil),
		CreatedAt:         time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC),
	}

	ciphertext, storedHash, err := service.sealContextManifest(manifest)
	if err != nil {
		t.Fatalf("sealContextManifest() error = %v", err)
	}
	if strings.Contains(string(ciphertext), "private question") {
		t.Fatal("encrypted manifest contains raw context")
	}

	plaintext, err := cipher.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}
	digest := sha256.Sum256(plaintext)
	if hex.EncodeToString(storedHash) != hex.EncodeToString(digest[:]) {
		t.Fatal("stored manifest hash does not match plaintext")
	}
	var decoded contextManifest
	if err := json.Unmarshal(plaintext, &decoded); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if decoded.InputHash != manifest.InputHash || decoded.PermissionHash != manifest.PermissionHash {
		t.Fatalf("unexpected manifest hashes: %+v", decoded)
	}
	if strings.Contains(string(plaintext), "private question") {
		t.Fatal("manifest contains raw context")
	}
}

func TestContextHashesAndSortedCodesAreStable(t *testing.T) {
	if hashStrings([]string{"a", "b"}) == hashStrings([]string{"b", "a"}) {
		t.Fatal("ordered context inputs produced the same hash")
	}
	permissions := sortedPermissionCodes(map[string]bool{"z.read": true, "a.read": true, "x.write": false})
	if len(permissions) != 2 || permissions[0] != "a.read" || permissions[1] != "z.read" {
		t.Fatalf("unexpected permissions: %v", permissions)
	}
	tools := sortedToolCodes([]ToolSpec{{Code: "z.tool"}, {Code: "a.tool"}})
	if len(tools) != 2 || tools[0] != "a.tool" || tools[1] != "z.tool" {
		t.Fatalf("unexpected tool codes: %v", tools)
	}
}

func TestContextManifestRecorderDeduplicatesAndSortsSources(t *testing.T) {
	recorder := &contextManifestRecorder{}
	ctx := withContextManifestRecorder(context.Background(), recorder)
	recordContextSources(ctx, "payroll.payslip", "pay_2", "pay_1", "pay_2", "")
	recordContextSources(ctx, "attendance.punch", "punch_1")

	manifest := recorder.snapshot()
	want := []contextSource{
		{Type: "attendance.punch", ID: "punch_1"},
		{Type: "payroll.payslip", ID: "pay_1"},
		{Type: "payroll.payslip", ID: "pay_2"},
	}
	if len(manifest.Sources) != len(want) {
		t.Fatalf("got %d sources, want %d: %+v", len(manifest.Sources), len(want), manifest.Sources)
	}
	for index := range want {
		if manifest.Sources[index] != want[index] {
			t.Fatalf("source %d = %+v, want %+v", index, manifest.Sources[index], want[index])
		}
	}

	manifest.Sources[0].ID = "mutated"
	if recorder.snapshot().Sources[0].ID != want[0].ID {
		t.Fatal("snapshot mutation changed the recorder")
	}
}

func TestRecordWorkflowContextSourceUsesBusinessSubjectID(t *testing.T) {
	recorder := &contextManifestRecorder{}
	ctx := withContextManifestRecorder(context.Background(), recorder)
	recordWorkflowContextSource(ctx, &workflowSubmission{
		subjectType: attendance.SubjectLeaveApplication,
		subjectID:   42,
	})

	wantID := ids.Encode(ids.LeaveApp, 42)
	if !containsContextSource(recorder.snapshot().Sources, "attendance.leave_application", wantID) {
		t.Fatalf("manifest did not record the submitted leave application %q: %+v", wantID, recorder.snapshot().Sources)
	}
}
