package permission

import (
	"strings"
	"testing"
)

// TestCatalogCodesAreConsistent guards two classes of configuration defects that
// make endpoints unreachable in production:
//  1. a permission code referenced by handlers but missing from the catalog;
//  2. a catalog code that no built-in role template grants.
func TestCatalogCodesAreConsistent(t *testing.T) {
	defined := make(map[Code]struct{}, len(Catalog))
	for _, definition := range Catalog {
		defined[definition.Code] = struct{}{}
	}

	// Every catalog entry must be reachable through at least one role template.
	granted := map[Code]struct{}{}
	for _, template := range RoleTemplates {
		for _, code := range template.Permissions {
			granted[code] = struct{}{}
			if _, ok := defined[code]; !ok {
				t.Fatalf("role %q grants undefined permission %q", template.Code, code)
			}
		}
	}

	missingFromRoles := make([]Code, 0)
	for _, definition := range Catalog {
		// Platform operator permissions are validated through the platform
		// operator record, not through tenant role templates.
		if strings.HasPrefix(string(definition.Code), "platform.") {
			continue
		}
		if _, ok := granted[definition.Code]; !ok {
			missingFromRoles = append(missingFromRoles, definition.Code)
		}
	}
	if len(missingFromRoles) > 0 {
		t.Fatalf("permissions granted to no role: %v", missingFromRoles)
	}

	// Attendance extension codes must be reachable by both operators and employees
	// where the semantics require it.
	owner := mustTemplate(t, "owner")
	employee := mustTemplate(t, "employee")
	for _, code := range []Code{AttendanceOvertimeApprove, AttendanceTripApprove, AttendanceAdjustmentApprove, AttendanceShiftWrite, AttendanceScheduleWrite} {
		if !contains(owner.Permissions, code) {
			t.Fatalf("owner must be able to use %q", code)
		}
	}
	for _, code := range []Code{AttendanceOvertimeCreate, AttendanceTripCreate, AttendanceAdjustmentCreate} {
		if !contains(employee.Permissions, code) {
			t.Fatalf("employee must be able to submit %q", code)
		}
	}
}

func mustTemplate(t *testing.T, code string) RoleTemplate {
	t.Helper()
	template, ok := TemplateByCode(code)
	if !ok {
		t.Fatalf("missing role template %q", code)
	}
	return template
}

func contains(codes []Code, target Code) bool {
	for _, code := range codes {
		if code == target {
			return true
		}
	}
	return false
}
