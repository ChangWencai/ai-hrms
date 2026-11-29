package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

type contextSource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type contextManifest struct {
	Version           uint16          `json:"version"`
	TenantID          uint64          `json:"tenantId"`
	MembershipID      uint64          `json:"membershipId"`
	ConversationID    uint64          `json:"conversationId"`
	AgentVersionID    uint64          `json:"agentVersionId"`
	ConfigurationHash string          `json:"configurationHash"`
	PermissionHash    string          `json:"permissionHash"`
	ToolCodes         []string        `json:"toolCodes"`
	InputHash         string          `json:"inputHash"`
	MemoryHash        string          `json:"memoryHash"`
	HistoryHash       string          `json:"historyHash"`
	Sources           []contextSource `json:"sources,omitempty"`
	CreatedAt         time.Time       `json:"createdAt"`
}

type contextManifestRecorder struct {
	mu       sync.Mutex
	manifest contextManifest
}

type contextManifestRecorderKey struct{}

func withContextManifestRecorder(ctx context.Context, recorder *contextManifestRecorder) context.Context {
	return context.WithValue(ctx, contextManifestRecorderKey{}, recorder)
}

func recordContextSources(ctx context.Context, sourceType string, sourceIDs ...string) {
	recorder, ok := ctx.Value(contextManifestRecorderKey{}).(*contextManifestRecorder)
	if !ok {
		return
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()

	seen := make(map[contextSource]struct{}, len(recorder.manifest.Sources)+len(sourceIDs))
	for _, source := range recorder.manifest.Sources {
		seen[source] = struct{}{}
	}
	for _, sourceID := range sourceIDs {
		if sourceID == "" {
			continue
		}
		source := contextSource{Type: sourceType, ID: sourceID}
		if _, exists := seen[source]; exists {
			continue
		}
		recorder.manifest.Sources = append(recorder.manifest.Sources, source)
		seen[source] = struct{}{}
	}
	sort.Slice(recorder.manifest.Sources, func(i, j int) bool {
		if recorder.manifest.Sources[i].Type != recorder.manifest.Sources[j].Type {
			return recorder.manifest.Sources[i].Type < recorder.manifest.Sources[j].Type
		}
		return recorder.manifest.Sources[i].ID < recorder.manifest.Sources[j].ID
	})
}

func (r *contextManifestRecorder) snapshot() contextManifest {
	r.mu.Lock()
	defer r.mu.Unlock()
	manifest := r.manifest
	manifest.ToolCodes = append([]string(nil), r.manifest.ToolCodes...)
	manifest.Sources = append([]contextSource(nil), r.manifest.Sources...)
	return manifest
}

func (s *Service) sealContextManifest(manifest contextManifest) ([]byte, []byte, error) {
	plain, err := json.Marshal(manifest)
	if err != nil {
		return nil, nil, err
	}
	ciphertext, err := s.cipher.Encrypt(plain)
	if err != nil {
		return nil, nil, err
	}
	hash := sha256.Sum256(plain)
	return ciphertext, hash[:], nil
}

func (s *Service) restoreContextManifest(ctx context.Context, run Run) (context.Context, error) {
	if len(run.ContextManifestCiphertext) == 0 || len(run.ContextManifestHash) != sha256.Size {
		return nil, errors.New("context manifest is missing or invalid")
	}
	plaintext, err := s.cipher.Decrypt(run.ContextManifestCiphertext)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(plaintext)
	if !bytes.Equal(hash[:], run.ContextManifestHash) {
		return nil, errors.New("context manifest integrity check failed")
	}
	var manifest contextManifest
	if err := json.Unmarshal(plaintext, &manifest); err != nil {
		return nil, err
	}
	if manifest.Version != 1 || manifest.TenantID != run.TenantID ||
		manifest.MembershipID != run.InitiatingMembershipID ||
		manifest.ConversationID != run.ConversationID ||
		manifest.AgentVersionID != run.AgentVersionID {
		return nil, errors.New("context manifest identity does not match run")
	}
	return withContextManifestRecorder(ctx, &contextManifestRecorder{manifest: manifest}), nil
}

func (s *Service) persistContextManifest(ctx context.Context, tenantID, runID uint64) error {
	recorder, ok := ctx.Value(contextManifestRecorderKey{}).(*contextManifestRecorder)
	if !ok {
		return nil
	}
	ciphertext, hash, err := s.sealContextManifest(recorder.snapshot())
	if err != nil {
		return err
	}
	return s.store.UpdateRun(nil, tenantID, runID, map[string]any{
		"context_manifest_ciphertext": ciphertext,
		"context_manifest_hash":       hash,
	})
}

func hashStrings(values []string) string {
	encoded, _ := json.Marshal(values)
	hash := sha256.Sum256(encoded)
	return hex.EncodeToString(hash[:])
}

func sortedPermissionCodes(permissions map[string]bool) []string {
	codes := make([]string, 0, len(permissions))
	for code, enabled := range permissions {
		if enabled {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

func sortedToolCodes(tools []ToolSpec) []string {
	codes := make([]string, 0, len(tools))
	for _, tool := range tools {
		codes = append(codes, tool.Code)
	}
	sort.Strings(codes)
	return codes
}
