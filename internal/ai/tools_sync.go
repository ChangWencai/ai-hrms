package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"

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

// ensureToolsTx inserts any built-in tool the tenant does not have yet.
func (s *Service) ensureToolsTx(tx *gorm.DB, tenantID uint64) error {
	existing, err := s.store.ToolCodesForTenantTx(tx, tenantID, builtinToolCodes())
	if err != nil {
		return err
	}
	for _, spec := range builtinTools() {
		if _, ok := existing[spec.Code]; ok {
			continue
		}
		toolID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		if createErr := s.store.CreateTool(tx, toolRow(tenantID, toolID, spec)); createErr != nil {
			return createErr
		}
	}
	return nil
}

// EnsureTools reconciles the tenant tool catalogue with the code catalogue. It
// runs on every tool resolution so a tenant created before a tool existed still
// gets the row: ai_tool_invocations.tool_id is a foreign key to ai_tools, so a
// missing row would make the run fail instead of merely losing audit detail.
func (s *Service) EnsureTools(ctx context.Context, tenantID uint64) error {
	if tenantID == 0 {
		return nil
	}
	existing, err := s.store.ToolCodesForTenant(ctx, tenantID, builtinToolCodes())
	if err != nil {
		return err
	}
	missing := false
	for _, spec := range builtinTools() {
		if _, ok := existing[spec.Code]; !ok {
			missing = true
			break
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
