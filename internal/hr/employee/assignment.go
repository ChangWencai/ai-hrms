package employee

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/audit"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// AssignmentChangeInput 描述一次任职变动（调岗、调部门、晋升或汇报关系变更）。
//
// 变动不覆盖历史:旧任职被关闭(写入 valid_to),新任职从生效日开始,
// 因此任何时候都能回答「某人在某天属于哪个部门、向谁汇报」。
type AssignmentChangeInput struct {
	DepartmentID        uint64
	PositionID          uint64
	JobLevelID          uint64
	ManagerEmploymentID uint64
	EffectiveFrom       string
	ChangeReasonCode    string
	Reason              string
}

// AssignmentChangeView 是变动后的任职视图。
type AssignmentChangeView struct {
	AssignmentID   string `json:"assignmentId"`
	EmploymentID   string `json:"employmentId"`
	DepartmentID   string `json:"departmentId"`
	PositionID     string `json:"positionId"`
	JobLevelID     string `json:"jobLevelId,omitempty"`
	ManagerName    string `json:"managerName,omitempty"`
	EffectiveFrom  string `json:"effectiveFrom"`
	PreviousClosed string `json:"previousClosedOn,omitempty"`
	ChangeReason   string `json:"changeReasonCode,omitempty"`
}

// 任职变动的允许原因码。限制取值避免出现无法统计的自由文本。
var assignmentChangeReasons = map[string]struct{}{
	"transfer":     {}, // 调部门
	"promotion":    {}, // 晋升
	"demotion":     {}, // 降级
	"position":     {}, // 调岗
	"manager":      {}, // 汇报关系变更
	"organization": {}, // 组织调整
}

// ChangeAssignment 追加一条任职变动,并关闭原来的主任职。
func (s *Service) ChangeAssignment(ctx context.Context, employmentID uint64, input AssignmentChangeInput) (AssignmentChangeView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return AssignmentChangeView{}, err
	}
	employment, err := s.store.EmploymentByID(ctx, actor.TenantID, employmentID)
	if err != nil {
		return AssignmentChangeView{}, err
	}
	if employment.Status == EmploymentTerminated || employment.Status == "ended" {
		return AssignmentChangeView{}, apperr.InvalidState.WithDetail("用工关系已结束,不能办理异动。")
	}
	reasonCode := strings.TrimSpace(input.ChangeReasonCode)
	if reasonCode == "" {
		reasonCode = "transfer"
	}
	if _, ok := assignmentChangeReasons[reasonCode]; !ok {
		return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{
			Field: "changeReasonCode", Code: "INVALID_REASON",
			Message: "变动原因仅支持 transfer、promotion、demotion、position、manager 或 organization。",
		})
	}
	effectiveFrom := s.now().UTC().Truncate(24 * time.Hour)
	if raw := strings.TrimSpace(input.EffectiveFrom); raw != "" {
		parsed, parseErr := parseDate(raw)
		if parseErr != nil {
			return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{Field: "effectiveFrom", Code: "INVALID_DATE", Message: "生效日期需为 YYYY-MM-DD。"})
		}
		effectiveFrom = parsed
	}
	current, err := s.currentPrimaryAssignmentOrError(ctx, actor.TenantID, employmentID)
	if err != nil {
		return AssignmentChangeView{}, err
	}
	if !effectiveFrom.After(current.ValidFrom) {
		return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{
			Field: "effectiveFrom", Code: "MUST_BE_AFTER_CURRENT",
			Message: "生效日期必须晚于当前任职的起始日期。",
		})
	}
	departmentID := input.DepartmentID
	if departmentID == 0 {
		departmentID = current.DepartmentID
	}
	positionID := input.PositionID
	if positionID == 0 {
		positionID = current.PositionID
	}
	jobLevelID := input.JobLevelID
	if jobLevelID == 0 && current.JobLevelID != nil {
		jobLevelID = *current.JobLevelID
	}
	if departmentID == current.DepartmentID && positionID == current.PositionID &&
		equalOptionalID(jobLevelID, current.JobLevelID) && input.ManagerEmploymentID == 0 {
		return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{
			Field: "departmentId", Code: "NO_CHANGE",
			Message: "部门、岗位、职级与汇报关系均未变化,无需办理异动。",
		})
	}
	if departmentID != current.DepartmentID {
		department, deptErr := s.org.Department(ctx, actor.TenantID, departmentID)
		if deptErr != nil {
			return AssignmentChangeView{}, deptErr
		}
		if department.Status != "active" {
			return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{Field: "departmentId", Code: "INACTIVE_DEPARTMENT", Message: "部门已停用。"})
		}
	}
	if positionID != current.PositionID {
		position, posErr := s.org.Position(ctx, actor.TenantID, positionID)
		if posErr != nil {
			return AssignmentChangeView{}, posErr
		}
		if position.Status != "active" {
			return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{Field: "positionId", Code: "INACTIVE_POSITION", Message: "岗位已停用。"})
		}
	}
	var managerAssignmentID *uint64
	managerName := ""
	if input.ManagerEmploymentID != 0 {
		if input.ManagerEmploymentID == employmentID {
			return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "SELF_MANAGER", Message: "不能把本人设为直属上级。"})
		}
		managerAssignment, managerErr := s.currentPrimaryAssignment(ctx, actor.TenantID, input.ManagerEmploymentID, effectiveFrom)
		if managerErr != nil {
			return AssignmentChangeView{}, apperr.Validation(apperr.FieldError{Field: "managerEmploymentId", Code: "MANAGER_NOT_ASSIGNED", Message: "直属上级在该生效日没有有效任职关系。"})
		}
		managerAssignmentID = &managerAssignment.ID
		managerName = s.displayNameForEmployment(ctx, actor.TenantID, input.ManagerEmploymentID)
	} else {
		managerAssignmentID = current.ManagerAssignmentID
	}
	newID, err := s.store.NewID()
	if err != nil {
		return AssignmentChangeView{}, err
	}
	eventID, err := s.store.NewID()
	if err != nil {
		return AssignmentChangeView{}, err
	}
	assignment := JobAssignment{
		TenantID:            actor.TenantID,
		ID:                  newID,
		EmploymentID:        employmentID,
		DepartmentID:        departmentID,
		PositionID:          positionID,
		ManagerAssignmentID: managerAssignmentID,
		AssignmentType:      AssignmentPrimary,
		IsPrimary:           true,
		ValidFrom:           effectiveFrom,
		Version:             1,
	}
	if jobLevelID != 0 {
		level := jobLevelID
		assignment.JobLevelID = &level
	}
	if reasonCode != "" {
		code := reasonCode
		assignment.ChangeReasonCode = &code
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 关闭旧任职:有效期末日取生效日的前一天,保证两段任职不重叠。
		closeOn := effectiveFrom.AddDate(0, 0, -1)
		if closeErr := s.store.CloseAssignment(tx, actor.TenantID, current.ID, closeOn); closeErr != nil {
			return closeErr
		}
		if createErr := s.store.CreateAssignment(tx, assignment); createErr != nil {
			return createErr
		}
		if eventErr := s.store.CreateEmploymentEvent(tx, EmploymentEvent{
			TenantID:          actor.TenantID,
			ID:                eventID,
			EmploymentID:      employmentID,
			EventType:         "assignment_changed",
			EffectiveOn:       effectiveFrom,
			ActorMembershipID: &actor.MembershipID,
		}); eventErr != nil {
			return eventErr
		}
		if s.audit == nil {
			return nil
		}
		// 审计必须写在同一个事务里:audit.Execute 会自开事务,
		// 在已有事务内调用会形成嵌套事务并可能与行锁互相等待。
		return s.audit.Record(ctx, tx, audit.Event{
			ActionCode:   "employee.assignment.change",
			ResourceType: "job_assignment",
			ResourceID:   newID,
		})
	})
	if err != nil {
		return AssignmentChangeView{}, apperr.From(err)
	}
	return AssignmentChangeView{
		AssignmentID:   ids.Encode(ids.JobAssignment, newID),
		EmploymentID:   ids.Encode(ids.Employment, employmentID),
		DepartmentID:   ids.Encode(ids.Department, departmentID),
		PositionID:     ids.Encode(ids.Position, positionID),
		JobLevelID:     encodeOptionalID(ids.JobLevel, jobLevelID),
		ManagerName:    managerName,
		EffectiveFrom:  effectiveFrom.Format("2006-01-02"),
		PreviousClosed: closedOn(current.ValidTo, effectiveFrom),
		ChangeReason:   reasonCode,
	}, nil
}

// currentPrimaryAssignmentOrError 读取当前生效的主任职,缺失时报可解释错误。
func (s *Service) currentPrimaryAssignmentOrError(ctx context.Context, tenantID, employmentID uint64) (JobAssignment, error) {
	assignment, err := s.currentPrimaryAssignment(ctx, tenantID, employmentID, s.now().UTC())
	if err != nil {
		return JobAssignment{}, apperr.InvalidState.WithDetail("该用工关系没有生效中的主任职,无法办理异动。")
	}
	return assignment, nil
}

// displayNameForEmployment 返回某用工关系对应员工姓名,仅用于展示。
func (s *Service) displayNameForEmployment(ctx context.Context, tenantID, employmentID uint64) string {
	employment, err := s.store.EmploymentByID(ctx, tenantID, employmentID)
	if err != nil {
		return ""
	}
	employee, err := s.store.EmployeeByID(ctx, tenantID, employment.EmployeeID)
	if err != nil {
		return ""
	}
	return employee.DisplayName
}

// equalOptionalID 比较可空标识是否相等(均为空视为相等)。
func equalOptionalID(value uint64, existing *uint64) bool {
	if existing == nil {
		return value == 0
	}
	return value == *existing
}

// encodeOptionalID 把可空标识编码为对外标识,0 值返回空串。
func encodeOptionalID(prefix string, value uint64) string {
	if value == 0 {
		return ""
	}
	return ids.Encode(prefix, value)
}

// closedOn 返回旧任职的关闭日期;无有效期末值时用生效日前一天。
func closedOn(validTo *time.Time, effectiveFrom time.Time) string {
	if validTo != nil {
		return validTo.Format("2006-01-02")
	}
	return effectiveFrom.AddDate(0, 0, -1).Format("2006-01-02")
}
