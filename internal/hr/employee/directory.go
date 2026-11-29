package employee

import (
	"context"
	"sort"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/org"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/permission"
	"example.com/aihr/hrms/internal/platform/secrets"
	"example.com/aihr/hrms/internal/platform/tenant"
	"gorm.io/gorm"
)

// MaskedField is a value plus whether it was masked for the caller.
type MaskedField struct {
	Value  *string `json:"value"`
	Masked bool    `json:"masked"`
}

func hiddenField() MaskedField { return MaskedField{Value: nil, Masked: true} }

func maskedValue(value string, keepTail int) MaskedField {
	if len(value) <= keepTail {
		return MaskedField{Value: nil, Masked: true}
	}
	masked := strings.Repeat("*", len(value)-keepTail) + value[len(value)-keepTail:]
	return MaskedField{Value: &masked, Masked: true}
}

func visibleValue(value string) MaskedField {
	return MaskedField{Value: &value, Masked: false}
}

// EmploymentSummary is one employment of a person.
type EmploymentSummary struct {
	EmploymentID     string  `json:"employmentId"`
	EmploymentNumber string  `json:"employmentNumber"`
	LegalEntityID    string  `json:"legalEntityId"`
	LegalEntityName  string  `json:"legalEntityName"`
	Status           string  `json:"status"`
	HiredOn          string  `json:"hiredOn"`
	EndedOn          *string `json:"endedOn,omitempty"`
}

// AssignmentView is one dated assignment row.
type AssignmentView struct {
	AssignmentID   string  `json:"assignmentId"`
	DepartmentID   string  `json:"departmentId"`
	DepartmentName string  `json:"departmentName"`
	PositionID     string  `json:"positionId"`
	PositionName   string  `json:"positionName"`
	ManagerName    *string `json:"managerName"`
	EffectiveFrom  string  `json:"effectiveFrom"`
	EffectiveTo    *string `json:"effectiveTo,omitempty"`
	AssignmentType string  `json:"assignmentType"`
}

// DirectoryItem is one employment-scoped row of the employee directory.
type DirectoryItem struct {
	EmployeeID       string  `json:"employeeId"`
	EmploymentID     string  `json:"employmentId"`
	EmployeeNumber   string  `json:"employeeNumber"`
	DisplayName      string  `json:"displayName"`
	LegalEntityID    string  `json:"legalEntityId"`
	LegalEntityName  string  `json:"legalEntityName"`
	DepartmentID     *string `json:"departmentId"`
	DepartmentName   *string `json:"departmentName"`
	PositionID       *string `json:"positionId"`
	PositionName     *string `json:"positionName"`
	EmploymentStatus string  `json:"employmentStatus"`
	HiredOn          string  `json:"hiredOn"`
	DuplicateName    bool    `json:"duplicateName"`
}

// DirectoryFilter narrows a directory query.
type DirectoryFilter struct {
	Keyword      string
	DepartmentID uint64
	Status       string
}

type directoryState struct {
	employees   map[uint64]Employee
	employments []Employment
	assignments map[uint64][]JobAssignment
	entities    map[uint64]org.LegalEntity
	departments map[uint64]org.Department
	positions   map[uint64]org.Position
}

// ListDirectory returns employment-scoped directory rows within the caller's data scope.
func (s *Service) ListDirectory(ctx context.Context, filter DirectoryFilter, offset, pageSize int) ([]DirectoryItem, int, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, 0, err
	}
	state, err := s.loadDirectoryState(ctx, actor.TenantID)
	if err != nil {
		return nil, 0, err
	}
	scopedEmployeeIDs, err := s.scopedEmployeeIDs(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	now := s.now().UTC()
	nameCounts := map[string]int{}
	for _, employee := range state.employees {
		nameCounts[employee.DisplayName]++
	}
	rows := make([]DirectoryItem, 0, len(state.employments))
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
		if filter.DepartmentID != 0 {
			if assignment == nil || assignment.DepartmentID != filter.DepartmentID {
				descendants, descendantErr := s.org.DescendantDepartmentIDsForTenant(ctx, actor.TenantID, filter.DepartmentID)
				if descendantErr != nil {
					return nil, 0, descendantErr
				}
				matched := false
				if assignment != nil {
					for _, departmentID := range descendants {
						if assignment.DepartmentID == departmentID {
							matched = true
							break
						}
					}
				}
				if !matched {
					continue
				}
			}
		}
		if filter.Status != "" && employment.Status != filter.Status {
			continue
		}
		if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
			if !strings.Contains(employee.DisplayName, keyword) && !strings.Contains(employment.EmploymentNo, keyword) {
				continue
			}
		}
		row := DirectoryItem{
			EmployeeID:       ids.Encode(ids.Employee, employee.ID),
			EmploymentID:     ids.Encode(ids.Employment, employment.ID),
			EmployeeNumber:   employment.EmploymentNo,
			DisplayName:      employee.DisplayName,
			EmploymentStatus: employment.Status,
			HiredOn:          formatDate(employment.HiredOn),
			DuplicateName:    nameCounts[employee.DisplayName] > 1,
		}
		if entity, ok := state.entities[employment.LegalEntityID]; ok {
			row.LegalEntityID = ids.Encode(ids.LegalEntity, entity.ID)
			row.LegalEntityName = entity.Name
		}
		if assignment != nil {
			if department, ok := state.departments[assignment.DepartmentID]; ok {
				departmentID := ids.Encode(ids.Department, department.ID)
				row.DepartmentID = &departmentID
				row.DepartmentName = &department.Name
			}
			if position, ok := state.positions[assignment.PositionID]; ok {
				positionID := ids.Encode(ids.Position, position.ID)
				row.PositionID = &positionID
				row.PositionName = &position.Title
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].EmployeeNumber < rows[j].EmployeeNumber })
	total := len(rows)
	start := offset
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return rows[start:end], total, nil
}

func (s *Service) loadDirectoryState(ctx context.Context, tenantID uint64) (*directoryState, error) {
	state := &directoryState{
		employees:   map[uint64]Employee{},
		assignments: map[uint64][]JobAssignment{},
		entities:    map[uint64]org.LegalEntity{},
		departments: map[uint64]org.Department{},
		positions:   map[uint64]org.Position{},
	}
	var employees []Employee
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&employees).Error; err != nil {
		return nil, apperr.Internal.WithDetail("无法读取员工档案。")
	}
	for _, employee := range employees {
		state.employees[employee.ID] = employee
	}
	var employments []Employment
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&employments).Error; err != nil {
		return nil, apperr.Internal.WithDetail("无法读取用工关系。")
	}
	state.employments = employments
	employmentIDs := make([]uint64, 0, len(employments))
	for _, employment := range employments {
		employmentIDs = append(employmentIDs, employment.ID)
	}
	assignments, err := s.store.AssignmentsForEmployments(ctx, tenantID, employmentIDs)
	if err != nil {
		return nil, err
	}
	state.assignments = assignments
	var entities []org.LegalEntity
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&entities).Error; err != nil {
		return nil, apperr.Internal.WithDetail("无法读取法人主体。")
	}
	for _, entity := range entities {
		state.entities[entity.ID] = entity
	}
	var departments []org.Department
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&departments).Error; err != nil {
		return nil, apperr.Internal.WithDetail("无法读取组织部门。")
	}
	for _, department := range departments {
		state.departments[department.ID] = department
	}
	var positions []org.Position
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&positions).Error; err != nil {
		return nil, apperr.Internal.WithDetail("无法读取岗位目录。")
	}
	for _, position := range positions {
		state.positions[position.ID] = position
	}
	return state, nil
}

func currentAssignment(assignments []JobAssignment, at time.Time) *JobAssignment {
	var selected *JobAssignment
	for index := range assignments {
		assignment := assignments[index]
		if assignment.ValidFrom.After(at) {
			continue
		}
		if assignment.ValidTo != nil && !assignment.ValidTo.After(at) {
			continue
		}
		if selected == nil || (assignment.IsPrimary && !selected.IsPrimary) || (assignment.IsPrimary == selected.IsPrimary && assignment.ValidFrom.After(selected.ValidFrom)) {
			candidate := assignment
			selected = &candidate
		}
	}
	return selected
}

// scopedEmployeeIDs returns nil for tenant/organization scope (all rows), a
// single-element set for self scope, or department-filtered employee ids.
func (s *Service) scopedEmployeeIDs(ctx context.Context, actor tenant.Context) (map[uint64]struct{}, error) {
	scope, err := s.identity.DataScope(ctx, "employee")
	if err != nil {
		return nil, err
	}
	if scope == permission.ScopeTenant || scope == permission.ScopeOrganization {
		return nil, nil
	}
	result := map[uint64]struct{}{}
	if scope == permission.ScopeSelf {
		if employeeID, ok := s.identity.SelfEmployeeID(ctx); ok {
			result[employeeID] = struct{}{}
		}
		return result, nil
	}
	// Department scope: the current member's own department plus descendants.
	departmentIDs, err := s.scopedDepartments(ctx, actor)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	allEmployments := []Employment{}
	if err := s.store.DB().WithContext(ctx).Where("tenant_id = ?", actor.TenantID).Find(&allEmployments).Error; err != nil {
		return nil, apperr.Internal
	}
	for _, employment := range allEmployments {
		assignments, assignmentErr := s.store.AssignmentsForEmployment(ctx, actor.TenantID, employment.ID)
		if assignmentErr != nil {
			return nil, assignmentErr
		}
		if assignment := currentAssignment(assignments, now); assignment != nil {
			if _, ok := departmentIDs[assignment.DepartmentID]; ok {
				result[employment.EmployeeID] = struct{}{}
			}
		}
	}
	return result, nil
}

func (s *Service) scopedDepartments(ctx context.Context, actor tenant.Context) (map[uint64]struct{}, error) {
	departmentIDs := map[uint64]struct{}{}
	employeeID, ok := s.identity.SelfEmployeeID(ctx)
	if !ok {
		return departmentIDs, nil
	}
	employments, err := s.store.EmploymentsForEmployee(ctx, actor.TenantID, employeeID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	for _, employment := range employments {
		assignments, assignmentErr := s.store.AssignmentsForEmployment(ctx, actor.TenantID, employment.ID)
		if assignmentErr != nil {
			return nil, assignmentErr
		}
		if assignment := currentAssignment(assignments, now); assignment != nil {
			descendants, descendantErr := s.org.DescendantDepartmentIDsForTenant(ctx, actor.TenantID, assignment.DepartmentID)
			if descendantErr != nil {
				return nil, descendantErr
			}
			for _, id := range descendants {
				departmentIDs[id] = struct{}{}
			}
		}
	}
	return departmentIDs, nil
}

// ProfileView is the aggregate person profile.
type ProfileView struct {
	EmployeeID           string              `json:"employeeId"`
	DisplayName          string              `json:"displayName"`
	PreferredName        string              `json:"preferredName,omitempty"`
	Version              uint64              `json:"version"`
	SelectedEmploymentID *string             `json:"selectedEmploymentId"`
	Employments          []EmploymentSummary `json:"employments"`
	EmployeeNumber       *string             `json:"employeeNumber"`
	LegalEntityName      *string             `json:"legalEntityName"`
	DepartmentName       *string             `json:"departmentName"`
	PositionName         *string             `json:"positionName"`
	HiredOn              *string             `json:"hiredOn"`
	Contact              ContactView         `json:"contact"`
	Sensitive            SensitiveView       `json:"sensitive"`
	Assignments          []AssignmentView    `json:"assignments"`
}

// ContactView is the field-authorized contact block.
type ContactView struct {
	Phone            MaskedField `json:"phone"`
	Email            MaskedField `json:"email"`
	EmergencyContact MaskedField `json:"emergencyContact"`
}

// SensitiveView is the field-authorized sensitive block.
type SensitiveView struct {
	IDCardNumber MaskedField `json:"idCardNumber"`
	BankAccount  MaskedField `json:"bankAccount"`
	SalaryBand   MaskedField `json:"salaryBand"`
}

// GetProfile returns the aggregate profile with field-level authorization.
func (s *Service) GetProfile(ctx context.Context, employeeID, selectedEmploymentID uint64) (ProfileView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	employee, err := s.store.EmployeeByID(ctx, actor.TenantID, employeeID)
	if err != nil {
		return ProfileView{}, err
	}
	selfEmployeeID, isSelf := s.identity.SelfEmployeeID(ctx)
	isSelf = isSelf && selfEmployeeID == employeeID
	codes, err := s.identity.PermissionCodes(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	canReadPhone := isSelf || containsCode(codes, string(permission.EmployeePhoneRead))
	canReadSensitive := containsCode(codes, string(permission.EmployeeSensitiveRead))
	employments, err := s.store.EmploymentsForEmployee(ctx, actor.TenantID, employeeID)
	if err != nil {
		return ProfileView{}, err
	}
	summaries := make([]EmploymentSummary, 0, len(employments))
	entities := map[uint64]org.LegalEntity{}
	for _, employment := range employments {
		entity, entityErr := s.org.LegalEntity(ctx, actor.TenantID, employment.LegalEntityID)
		if entityErr == nil {
			entities[employment.LegalEntityID] = entity
		}
		summary := EmploymentSummary{
			EmploymentID:     ids.Encode(ids.Employment, employment.ID),
			EmploymentNumber: employment.EmploymentNo,
			LegalEntityID:    ids.Encode(ids.LegalEntity, employment.LegalEntityID),
			LegalEntityName:  entity.Name,
			Status:           employment.Status,
			HiredOn:          formatDate(employment.HiredOn),
		}
		if employment.TerminatedOn != nil {
			endedOn := formatDate(*employment.TerminatedOn)
			summary.EndedOn = &endedOn
		}
		summaries = append(summaries, summary)
	}
	view := ProfileView{
		EmployeeID:           ids.Encode(ids.Employee, employee.ID),
		DisplayName:          employee.DisplayName,
		Version:              employee.Version,
		Employments:          summaries,
		Assignments:          []AssignmentView{},
		SelectedEmploymentID: nil,
	}
	if employee.PreferredName != nil {
		view.PreferredName = *employee.PreferredName
	}
	profile, profileErr := s.store.PrivateProfile(ctx, actor.TenantID, employeeID)
	if profileErr != nil && !apperr.Is(profileErr, "RESOURCE_NOT_FOUND") {
		return ProfileView{}, profileErr
	}
	view.Contact = ContactView{Phone: hiddenField(), Email: hiddenField(), EmergencyContact: hiddenField()}
	view.Sensitive = SensitiveView{IDCardNumber: hiddenField(), BankAccount: hiddenField(), SalaryBand: hiddenField()}
	if len(profile.PhoneCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(profile.PhoneCiphertext); decryptErr == nil {
			if canReadPhone {
				view.Contact.Phone = visibleValue(plain)
			} else {
				view.Contact.Phone = maskedValue(plain, 4)
			}
		}
	}
	if len(employee.WorkEmailCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(employee.WorkEmailCiphertext); decryptErr == nil {
			if canReadPhone {
				view.Contact.Email = visibleValue(plain)
			} else {
				view.Contact.Email = maskedValue(plain, 12)
			}
		}
	}
	if len(profile.EmergencyContactCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(profile.EmergencyContactCiphertext); decryptErr == nil {
			view.Contact.EmergencyContact = maskedValue(plain, 4)
		}
	}
	if canReadSensitive && len(profile.NationalIDCiphertext) > 0 {
		if plain, decryptErr := s.cipher.DecryptString(profile.NationalIDCiphertext); decryptErr == nil {
			view.Sensitive.IDCardNumber = visibleValue(plain)
		}
	}
	if selectedEmploymentID != 0 {
		var selected *Employment
		for index := range employments {
			if employments[index].ID == selectedEmploymentID {
				selected = &employments[index]
				break
			}
		}
		if selected == nil {
			return ProfileView{}, apperr.NotFound.WithDetail("无法打开该用工关系。")
		}
		encodedSelection := ids.Encode(ids.Employment, selected.ID)
		view.SelectedEmploymentID = &encodedSelection
		view.EmployeeNumber = &selected.EmploymentNo
		if entity, ok := entities[selected.LegalEntityID]; ok {
			view.LegalEntityName = &entity.Name
		}
		assignments, assignmentErr := s.store.AssignmentsForEmployment(ctx, actor.TenantID, selected.ID)
		if assignmentErr != nil {
			return ProfileView{}, assignmentErr
		}
		now := s.now().UTC()
		current := currentAssignment(assignments, now)
		if current != nil {
			department, _ := s.org.Department(ctx, actor.TenantID, current.DepartmentID)
			position, _ := s.org.Position(ctx, actor.TenantID, current.PositionID)
			if department.ID != 0 {
				view.DepartmentName = &department.Name
			}
			if position.ID != 0 {
				view.PositionName = &position.Title
			}
		}
		hiredOn := formatDate(selected.HiredOn)
		view.HiredOn = &hiredOn
		view.Assignments = s.assignmentViews(ctx, actor.TenantID, assignments)
	}
	return view, nil
}

func (s *Service) assignmentViews(ctx context.Context, tenantID uint64, assignments []JobAssignment) []AssignmentView {
	result := make([]AssignmentView, 0, len(assignments))
	for _, assignment := range assignments {
		department, _ := s.org.Department(ctx, tenantID, assignment.DepartmentID)
		position, _ := s.org.Position(ctx, tenantID, assignment.PositionID)
		view := AssignmentView{
			AssignmentID:   ids.Encode(ids.JobAssignment, assignment.ID),
			DepartmentID:   ids.Encode(ids.Department, assignment.DepartmentID),
			DepartmentName: department.Name,
			PositionID:     ids.Encode(ids.Position, assignment.PositionID),
			PositionName:   position.Title,
			EffectiveFrom:  formatDate(assignment.ValidFrom),
			AssignmentType: assignment.AssignmentType,
		}
		if assignment.ValidTo != nil {
			effectiveTo := formatDate(*assignment.ValidTo)
			view.EffectiveTo = &effectiveTo
		}
		if assignment.ManagerAssignmentID != nil {
			if managerAssignment, managerErr := s.store.AssignmentByID(ctx, tenantID, *assignment.ManagerAssignmentID); managerErr == nil {
				if managerEmployment, employmentErr := s.store.EmploymentByID(ctx, tenantID, managerAssignment.EmploymentID); employmentErr == nil {
					if managerEmployee, employeeErr := s.store.EmployeeByID(ctx, tenantID, managerEmployment.EmployeeID); employeeErr == nil {
						managerName := managerEmployee.DisplayName
						view.ManagerName = &managerName
					}
				}
			}
		}
		result = append(result, view)
	}
	return result
}

func containsCode(codes []string, target string) bool {
	for _, code := range codes {
		if code == target {
			return true
		}
	}
	return false
}

// SelfEmployeeID exposes the current member's linked employee.
func (s *Service) SelfEmployeeID(ctx context.Context) (uint64, bool) {
	return s.identity.SelfEmployeeID(ctx)
}

// SelfProfile returns the current member's own profile.
func (s *Service) SelfProfile(ctx context.Context) (ProfileView, error) {
	employeeID, ok := s.identity.SelfEmployeeID(ctx)
	if !ok {
		return ProfileView{}, apperr.NotFound.WithDetail("当前账号未关联员工档案。")
	}
	return s.GetProfile(ctx, employeeID, 0)
}

// CreateEmployeeInput creates a natural-person record.
type CreateEmployeeInput struct {
	DisplayName   string
	PreferredName string
	WorkEmail     string
	Phone         string
	PersonalEmail string
	NationalID    string
	SourceCode    string
}

func (s *Service) createEmployeeRecord(ctx context.Context, tx *gorm.DB, tenantID uint64, input CreateEmployeeInput) (Employee, error) {
	displayName := strings.TrimSpace(input.DisplayName)
	if len([]rune(displayName)) < 1 || len([]rune(displayName)) > 128 {
		return Employee{}, apperr.Validation(apperr.FieldError{Field: "displayName", Code: "LENGTH", Message: "姓名长度需在 1 到 128 个字符之间。"})
	}
	id, err := s.store.NewID()
	if err != nil {
		return Employee{}, apperr.Internal
	}
	profileID, err := s.store.NewID()
	if err != nil {
		return Employee{}, apperr.Internal
	}
	employee := Employee{
		TenantID:    tenantID,
		ID:          id,
		DisplayName: displayName,
		Status:      "active",
		SourceCode:  firstNonEmpty(input.SourceCode, "manual"),
		Version:     1,
	}
	if preferred := strings.TrimSpace(input.PreferredName); preferred != "" {
		employee.PreferredName = &preferred
	}
	profile := PrivateProfile{TenantID: tenantID, ID: profileID, EmployeeID: id}
	if err := s.fillEncryptedFields(ctx, &employee, &profile, input.WorkEmail, input.Phone, input.PersonalEmail, input.NationalID); err != nil {
		return Employee{}, err
	}
	if createErr := s.store.CreateEmployee(tx, employee); createErr != nil {
		return Employee{}, createErr
	}
	if createErr := s.store.UpsertPrivateProfile(tx, profile); createErr != nil {
		return Employee{}, createErr
	}
	return employee, nil
}

// CreateEmployee creates a person record with encrypted private fields.
func (s *Service) CreateEmployee(ctx context.Context, input CreateEmployeeInput) (ProfileView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	employeeID := uint64(0)
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		employee, createErr := s.createEmployeeRecord(ctx, tx, actor.TenantID, input)
		if createErr != nil {
			return createErr
		}
		employeeID = employee.ID
		return s.recordAudit(ctx, tx, "employee.create", "employee", employee.ID)
	})
	if err != nil {
		return ProfileView{}, apperr.From(err)
	}
	return s.GetProfile(ctx, employeeID, 0)
}

func (s *Service) fillEncryptedFields(_ context.Context, employee *Employee, profile *PrivateProfile, workEmail, phone, personalEmail, nationalID string) error {
	if value := strings.TrimSpace(workEmail); value != "" {
		encrypted, err := s.cipher.EncryptString(value)
		if err != nil {
			return apperr.Internal
		}
		employee.WorkEmailCiphertext = encrypted
		employee.WorkEmailLookupHash = s.cipher.LookupHash(secrets.NormalizeEmail(value))
	}
	if value := secrets.NormalizePhone(phone); value != "" {
		encrypted, err := s.cipher.EncryptString(value)
		if err != nil {
			return apperr.Internal
		}
		profile.PhoneCiphertext = encrypted
		profile.PhoneLookupHash = s.cipher.LookupHash(value)
	}
	if value := secrets.NormalizeEmail(personalEmail); value != "" {
		encrypted, err := s.cipher.EncryptString(value)
		if err != nil {
			return apperr.Internal
		}
		profile.PersonalEmailCiphertext = encrypted
		profile.PersonalEmailLookupHash = s.cipher.LookupHash(value)
	}
	if value := strings.TrimSpace(nationalID); value != "" {
		encrypted, err := s.cipher.EncryptString(value)
		if err != nil {
			return apperr.Internal
		}
		profile.NationalIDCiphertext = encrypted
		profile.NationalIDLookupHash = s.cipher.LookupHash(value)
	}
	return nil
}

// UpdateEmployeeInput updates a person record.
type UpdateEmployeeInput struct {
	DisplayName     string
	PreferredName   *string
	WorkEmail       *string
	Phone           *string
	ExpectedVersion uint64
}

// UpdateEmployee updates an employee and re-encrypts changed private fields.
func (s *Service) UpdateEmployee(ctx context.Context, employeeID uint64, input UpdateEmployeeInput) (ProfileView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	employee, err := s.store.EmployeeByID(ctx, actor.TenantID, employeeID)
	if err != nil {
		return ProfileView{}, err
	}
	updates := map[string]any{}
	if displayName := strings.TrimSpace(input.DisplayName); displayName != "" {
		if len([]rune(displayName)) > 128 {
			return ProfileView{}, apperr.Validation(apperr.FieldError{Field: "displayName", Code: "LENGTH", Message: "姓名不能超过 128 个字符。"})
		}
		updates["display_name"] = displayName
	}
	if input.PreferredName != nil {
		if strings.TrimSpace(*input.PreferredName) == "" {
			updates["preferred_name"] = nil
		} else {
			updates["preferred_name"] = strings.TrimSpace(*input.PreferredName)
		}
	}
	if input.WorkEmail != nil {
		value := secrets.NormalizeEmail(*input.WorkEmail)
		if value == "" {
			return ProfileView{}, apperr.Validation(apperr.FieldError{Field: "workEmail", Code: "INVALID_EMAIL", Message: "工作邮箱不能为空。"})
		}
		encrypted, encryptErr := s.cipher.EncryptString(value)
		if encryptErr != nil {
			return ProfileView{}, apperr.Internal
		}
		updates["work_email_ciphertext"] = encrypted
		updates["work_email_lookup_hash"] = s.cipher.LookupHash(value)
	}
	if len(updates) == 0 && input.Phone == nil {
		return ProfileView{}, apperr.Validation(apperr.FieldError{Field: "body", Code: "NO_CHANGES", Message: "没有可更新的字段。"})
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(updates) > 0 {
			if updateErr := s.store.UpdateEmployee(tx, actor.TenantID, employee.ID, updates, input.ExpectedVersion); updateErr != nil {
				return updateErr
			}
		}
		if input.Phone != nil {
			profile, profileErr := s.store.PrivateProfile(ctx, actor.TenantID, employee.ID)
			if profileErr != nil && !apperr.Is(profileErr, "RESOURCE_NOT_FOUND") {
				return profileErr
			}
			profile.TenantID = actor.TenantID
			profile.EmployeeID = employee.ID
			value := secrets.NormalizePhone(*input.Phone)
			if value == "" {
				profile.PhoneCiphertext = nil
				profile.PhoneLookupHash = nil
			} else {
				encrypted, encryptErr := s.cipher.EncryptString(value)
				if encryptErr != nil {
					return apperr.Internal
				}
				profile.PhoneCiphertext = encrypted
				profile.PhoneLookupHash = s.cipher.LookupHash(value)
			}
			if upsertErr := s.store.UpsertPrivateProfile(tx, profile); upsertErr != nil {
				return upsertErr
			}
		}
		return s.recordAudit(ctx, tx, "employee.update", "employee", employee.ID)
	})
	if err != nil {
		return ProfileView{}, apperr.From(err)
	}
	return s.GetProfile(ctx, employee.ID, 0)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
