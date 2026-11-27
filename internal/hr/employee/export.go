package employee

import (
	"context"
	"encoding/csv"
	"io"
	"strings"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// ExportEmployees writes the employee directory as CSV within the caller's data
// scope. PRD requires enterprise data export and a personal-information access
// and export mechanism ("个人信息访问和导出机制"); neither was implemented.
//
// Phone numbers are included only when the caller holds employee.phone.read;
// otherwise the column carries a masked value. The handler audits the export
// because bulk extraction of personal data is sensitive.
func (s *Service) ExportEmployees(ctx context.Context, w io.Writer) (int, error) {
	actor, err := tenant.FromContext(ctx)
	if err != nil {
		return 0, err
	}
	state, err := s.loadDirectoryState(ctx, actor.TenantID)
	if err != nil {
		return 0, err
	}
	scopedEmployeeIDs, err := s.scopedEmployeeIDs(ctx, actor)
	if err != nil {
		return 0, err
	}
	codes, err := s.identity.PermissionCodes(ctx)
	if err != nil {
		return 0, err
	}
	canReadPhone := containsCode(codes, string(permission.EmployeePhoneRead))
	now := s.now().UTC()

	writer := csv.NewWriter(w)
	writer.UseCRLF = true
	if err := writer.Write([]string{"姓名", "法人主体", "部门", "岗位", "任职状态", "入职日期", "手机号", "企业邮箱"}); err != nil {
		return 0, apperr.Internal
	}
	rows := 0
	for _, employment := range state.employments {
		employee, ok := state.employees[employment.EmployeeID]
		if !ok {
			continue
		}
		if scopedEmployeeIDs != nil {
			if _, allowed := scopedEmployeeIDs[employee.ID]; !allowed {
				continue
			}
		}
		assignment := currentAssignment(state.assignments[employment.ID], now)
		record := []string{employee.DisplayName, "", "", "", employment.Status, formatDate(employment.HiredOn), "", ""}
		if entity, ok := state.entities[employment.LegalEntityID]; ok {
			record[1] = entity.Name
		}
		if assignment != nil {
			if department, ok := state.departments[assignment.DepartmentID]; ok {
				record[2] = department.Name
			}
			if position, ok := state.positions[assignment.PositionID]; ok {
				record[3] = position.Title
			}
		}
		// Contact details are decrypted only to decide what may be disclosed.
		if profile, profileErr := s.store.PrivateProfile(ctx, actor.TenantID, employee.ID); profileErr == nil {
			if len(profile.PhoneCiphertext) > 0 {
				if plain, decryptErr := s.cipher.DecryptString(profile.PhoneCiphertext); decryptErr == nil {
					if canReadPhone {
						record[6] = plain
					} else {
						record[6] = maskPhone(plain)
					}
				}
			}
		}
		if len(employee.WorkEmailCiphertext) > 0 {
			if plain, decryptErr := s.cipher.DecryptString(employee.WorkEmailCiphertext); decryptErr == nil {
				record[7] = plain
			}
		}
		for index, cell := range record {
			record[index] = sanitizeCSVCell(cell)
		}
		if err := writer.Write(record); err != nil {
			return rows, apperr.Internal
		}
		rows++
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return rows, apperr.Internal
	}
	// Bulk extraction of personal data is sensitive, so the export is audited.
	// Record requires a caller-owned transaction; Execute opens one and commits the
	// audit row atomically. The error is surfaced so a missing trail is noticed.
	if s.audit != nil {
		if auditErr := s.audit.Execute(ctx, audit.Event{
			ActionCode:   "employee.export",
			ResourceType: "employee_directory",
			ResourceID:   uint64(rows),
		}, func(*gorm.DB) error { return nil }); auditErr != nil {
			return rows, apperr.Internal.WithDetail("无法记录导出审计。")
		}
	}
	return rows, nil
}

// maskPhone keeps the first three and last four digits of a mobile number.
func maskPhone(value string) string {
	if len(value) < 7 {
		return "***"
	}
	return value[:3] + strings.Repeat("*", len(value)-7) + value[len(value)-4:]
}

// sanitizeCSVCell neutralises spreadsheet formula injection.
func sanitizeCSVCell(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}
