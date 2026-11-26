package permission

import "testing"

func TestCatalogCodesAreUniqueAndWellFormed(t *testing.T) {
	seen := make(map[Code]struct{}, len(Catalog))
	for _, definition := range Catalog {
		if definition.Code == "" || definition.Resource == "" || definition.Action == "" {
			t.Fatalf("catalog entry is incomplete: %+v", definition)
		}
		if definition.Code != Code(definition.Resource+"."+definition.Action) {
			t.Fatalf("code %q does not match resource/action %q/%q", definition.Code, definition.Resource, definition.Action)
		}
		if _, exists := seen[definition.Code]; exists {
			t.Fatalf("duplicate permission code %q", definition.Code)
		}
		seen[definition.Code] = struct{}{}
	}
	if len(TenantManageableCodes()) == 0 {
		t.Fatal("no tenant-manageable permissions")
	}
}

func TestRoleTemplatesReferenceKnownPermissions(t *testing.T) {
	seenRoles := make(map[string]struct{})
	for _, template := range RoleTemplates {
		if template.Code == "" || template.Name == "" {
			t.Fatalf("role template is incomplete: %+v", template)
		}
		if _, exists := seenRoles[template.Code]; exists {
			t.Fatalf("duplicate role template %q", template.Code)
		}
		seenRoles[template.Code] = struct{}{}
		for _, code := range template.Permissions {
			if _, ok := Lookup(code); !ok {
				t.Fatalf("role %q references unknown permission %q", template.Code, code)
			}
		}
		for resource, scope := range template.DataScopes {
			if resource == "" {
				t.Fatalf("role %q has an empty data scope resource", template.Code)
			}
			switch scope {
			case ScopeSelf, ScopeDepartment, ScopeOrganization, ScopeTenant:
			default:
				t.Fatalf("role %q has unsupported scope %q", template.Code, scope)
			}
		}
	}
	for _, required := range []string{"owner", "tenant_admin", "hr_admin", "manager", "employee"} {
		if _, ok := TemplateByCode(required); !ok {
			t.Fatalf("missing required role template %q", required)
		}
	}
}

func TestEmployeeRoleCannotReadOtherEmployees(t *testing.T) {
	template, ok := TemplateByCode("employee")
	if !ok {
		t.Fatal("employee role template missing")
	}
	for _, code := range template.Permissions {
		if code == EmployeeProfileRead || code == EmployeeSensitiveRead {
			t.Fatalf("employee role must not include %q", code)
		}
	}
}
