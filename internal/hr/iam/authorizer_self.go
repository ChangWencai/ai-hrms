package iam

import (
	"slices"

	"example.com/aihr/hrms/internal/platform/permission"
)

// selfScopedCodes lists the catalog permissions that only ever act on the
// caller's own data. Every active member holds them implicitly; the owning
// domain still enforces self-scope and member-to-employee linkage.
func selfScopedCodes() []string {
	codes := make([]string, 0, len(permission.Catalog))
	for _, definition := range permission.Catalog {
		if !definition.TenantManage {
			codes = append(codes, string(definition.Code))
		}
	}
	return codes
}

// effectiveCodes adds the implicit self-scoped permissions to the granted set.
func effectiveCodes(granted []string) []string {
	result := make([]string, 0, len(granted)+len(permission.Catalog))
	result = append(result, granted...)
	for _, code := range selfScopedCodes() {
		if !slices.Contains(result, code) {
			result = append(result, code)
		}
	}
	return result
}
