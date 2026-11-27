package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// toolRow builds the persisted definition of one built-in tool. Provisioning and
// runtime reconciliation share it so the catalogue cannot drift between them.
func toolRow(tenantID, toolID uint64, spec ToolSpec) Tool {
	definition := []byte(spec.Code + ":" + spec.PermissionCode + ":" + spec.RiskLevel)
	definitionHash := sha256.Sum256(definition)
	schemaJSON, _ := json.Marshal(spec.InputSchema)
	outputSchema, _ := json.Marshal(map[string]any{"type": "object"})
	confirmationPolicy := "none"
	if spec.RiskLevel == RiskL3 {
		confirmationPolicy = "user_confirmation"
	}
	return Tool{
		TenantID:           tenantID,
		ID:                 toolID,
		ToolCode:           spec.Code,
		VersionNo:          1,
		OwnerDomain:        "ai",
		HandlerBuildRef:    spec.Code,
		Description:        spec.Description,
		InputSchemaJSON:    schemaJSON,
		OutputSchemaJSON:   outputSchema,
		PermissionCode:     spec.PermissionCode,
		RiskLevel:          spec.RiskLevel,
		ConfirmationPolicy: confirmationPolicy,
		DefinitionHash:     definitionHash[:],
		Status:             "active",
	}
}

// toolBindingDigest returns a deterministic digest of the bound tool contracts so
// it can be folded into the agent configuration hash. A published agent version
// therefore fixes the exact tool contracts it may use.
func toolBindingDigest(specs []ToolSpec) []byte {
	codes := make([]string, 0, len(specs))
	for _, spec := range specs {
		codes = append(codes, spec.Code+":"+spec.PermissionCode+":"+spec.RiskLevel)
	}
	sort.Strings(codes)
	digest := sha256.Sum256([]byte(strings.Join(codes, "|")))
	return digest[:]
}

// ensureToolRowsTx inserts missing tool rows and returns code to tool id.
func (s *Service) ensureToolRowsTx(tx *gorm.DB, tenantID uint64) (map[string]uint64, error) {
	existing, err := s.store.ToolsByCodesTx(tx, tenantID, builtinToolCodes())
	if err != nil {
		return nil, err
	}
	result := make(map[string]uint64, len(builtinTools()))
	for code, tool := range existing {
		result[code] = tool.ID
	}
	for _, spec := range builtinTools() {
		if _, ok := result[spec.Code]; ok {
			continue
		}
		toolID, idErr := s.store.NewID()
		if idErr != nil {
			return nil, idErr
		}
		if createErr := s.store.CreateTool(tx, toolRow(tenantID, toolID, spec)); createErr != nil {
			return nil, createErr
		}
		result[spec.Code] = toolID
	}
	return result, nil
}

// bindToolsTx binds every catalogue tool to each agent version of the tenant.
// ai_agent_tools is the contract layer for published agents: a run resolves
// concrete tool records, so newly added tools must be bound before they can be
// used and audited.
func (s *Service) bindToolsTx(tx *gorm.DB, tenantID uint64, toolIDs map[string]uint64) error {
	versions, err := s.store.AgentVersionIDsTx(tx, tenantID, 20)
	if err != nil {
		return err
	}
	for _, versionID := range versions {
		bound, boundErr := s.store.BoundToolIDsByVersionTx(tx, tenantID, versionID)
		if boundErr != nil {
			return boundErr
		}
		for _, toolID := range toolIDs {
			if _, ok := bound[toolID]; ok {
				continue
			}
			bindingID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			if bindErr := s.store.CreateAgentTool(tx, AgentTool{
				TenantID: tenantID, ID: bindingID, AgentVersionID: versionID, ToolID: toolID, Enabled: true,
			}); bindErr != nil {
				// A concurrent reconciliation may have inserted the same binding; the
				// unique index protects us and the row is already in place.
				if isDuplicateKey(bindErr) {
					continue
				}
				return bindErr
			}
		}
	}
	return nil
}

// ensureToolsTx inserts missing tools and binds the full catalogue to every agent
// version in one transaction.
func (s *Service) ensureToolsTx(tx *gorm.DB, tenantID uint64) error {
	toolIDs, err := s.ensureToolRowsTx(tx, tenantID)
	if err != nil {
		return err
	}
	return s.bindToolsTx(tx, tenantID, toolIDs)
}

// EnsureTools reconciles the tenant tool catalogue and its agent bindings with the
// code catalogue. It runs on every tool resolution so a tenant created before a
// tool existed still gets both the row and the binding: ai_tool_invocations.tool_id
// is a foreign key to ai_tools, so a missing row would lose the audit trail.
func (s *Service) EnsureTools(ctx context.Context, tenantID uint64) error {
	if tenantID == 0 {
		return nil
	}
	tools, err := s.store.ToolsByCodes(ctx, tenantID, builtinToolCodes())
	if err != nil {
		return err
	}
	missing := len(tools) < len(builtinTools())
	if !missing {
		// Rows exist; check that the newest agent version has them bound.
		versions, versionErr := s.store.AgentVersionIDs(ctx, tenantID, 1)
		if versionErr != nil {
			return versionErr
		}
		for _, versionID := range versions {
			bound, boundErr := s.store.AgentToolIDs(ctx, tenantID, versionID)
			if boundErr != nil {
				return boundErr
			}
			if len(bound) < len(tools) {
				missing = true
			}
		}
	}
	if !missing {
		return nil
	}
	return s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return s.ensureToolsTx(tx, tenantID)
	})
}

// builtinToolCodes lists the tool codes published by this build.
func builtinToolCodes() []string {
	specs := builtinTools()
	codes := make([]string, 0, len(specs))
	for _, spec := range specs {
		codes = append(codes, spec.Code)
	}
	return codes
}

// isDuplicateKey reports whether the database rejected a row because a unique or
// primary key already exists. Both MySQL and SQLite phrase this differently.
func isDuplicateKey(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "unique constraint failed") ||
		strings.Contains(message, "already exists")
}
