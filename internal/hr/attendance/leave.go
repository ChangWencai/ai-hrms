package attendance

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/idempotency"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/outbox"
	"gorm.io/gorm"
)

// LeaveSegmentView is the API projection of one work-date split.
type LeaveSegmentView struct {
	WorkDate string    `json:"workDate"`
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
	Minutes  int64     `json:"minutes"`
}

// LeaveApplicationView is the API projection of one leave application.
type LeaveApplicationView struct {
	ApplicationID          string             `json:"applicationId"`
	ApplicationNo          string             `json:"applicationNo"`
	EmployeeID             string             `json:"employeeId"`
	EmployeeName           string             `json:"employeeName"`
	EmploymentID           string             `json:"employmentId"`
	LeaveTypeCode          string             `json:"leaveTypeCode"`
	LeaveTypeName          string             `json:"leaveTypeName"`
	StartsAt               time.Time          `json:"startsAt"`
	EndsAt                 time.Time          `json:"endsAt"`
	Timezone               string             `json:"timezone"`
	RequestedMinutes       int64              `json:"requestedMinutes"`
	RequestedDays          string             `json:"requestedDays"`
	Reason                 *string            `json:"reason,omitempty"`
	Status                 string             `json:"status"`
	WorkflowInstanceID     *string            `json:"workflowInstanceId,omitempty"`
	WorkflowStartStatus    string             `json:"workflowStartStatus"`
	WorkflowStartErrorCode *string            `json:"workflowStartErrorCode,omitempty"`
	NextStep               *string            `json:"nextStep,omitempty"`
	SubmittedAt            *time.Time         `json:"submittedAt,omitempty"`
	DecidedAt              *time.Time         `json:"decidedAt,omitempty"`
	Segments               []LeaveSegmentView `json:"segments,omitempty"`
	AllowedActions         []string           `json:"allowedActions"`
	Version                uint64             `json:"version"`
	CreatedAt              time.Time          `json:"createdAt"`
	UpdatedAt              time.Time          `json:"updatedAt"`
}

// LeavePreview is the read-only projection returned by the preview action.
type LeavePreview struct {
	LeaveTypeCode    string             `json:"leaveTypeCode"`
	LeaveTypeName    string             `json:"leaveTypeName"`
	EmploymentID     string             `json:"employmentId"`
	RequestedMinutes int64              `json:"requestedMinutes"`
	RequestedDays    string             `json:"requestedDays"`
	AvailableMinutes int64              `json:"availableMinutes"`
	AvailableDays    string             `json:"availableDays"`
	BalanceVersion   string             `json:"balanceVersion"`
	PolicyVersion    string             `json:"policyVersion"`
	Segments         []LeaveSegmentView `json:"segments"`
	Warnings         []string           `json:"warnings"`
}

// LeavePreviewInput is the preview payload.
type LeavePreviewInput struct {
	EmploymentID  uint64
	LeaveTypeCode string
	StartsAt      string
	EndsAt        string
}

// SubmitLeaveInput is the submit payload.
type SubmitLeaveInput struct {
	EmploymentID           uint64
	LeaveTypeCode          string
	StartsAt               string
	EndsAt                 string
	Reason                 string
	ExpectedBalanceVersion string
	ExpectedPolicyVersion  string
}

// RequestMeta carries the HTTP idempotency and precondition headers.
type RequestMeta struct {
	IdempotencyKey string
	IfMatch        uint64
}

// previewFacts are the revalidated facts behind a preview and a submit.
type previewFacts struct {
	employment       employee.EmploymentSnapshot
	leaveType        LeaveType
	policyVersion    AttendancePolicyVersion
	rules            PolicyRules
	segments         []SegmentPlan
	account          LeaveAccount
	hasAccount       bool
	requestedMinutes int64
	standardDay      int64
	balanceVersion   string
	policyToken      string
}

func (s *Service) resolveFacts(ctx context.Context, tx *gorm.DB, employmentID uint64, leaveTypeCode, startsAt, endsAt string) (previewFacts, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return previewFacts{}, err
	}
	employment, err := s.selfEmployment(ctx, employmentID)
	if err != nil {
		return previewFacts{}, err
	}
	code := strings.TrimSpace(leaveTypeCode)
	if code == "" {
		return previewFacts{}, apperr.Validation(apperr.FieldError{Field: "leaveTypeCode", Code: "REQUIRED", Message: "必须指定假期类型。"})
	}
	var leaveType LeaveType
	if tx != nil {
		leaveType, err = s.store.LeaveTypeByCodeTx(tx, actor.TenantID, code)
	} else {
		leaveType, err = s.store.LeaveTypeByCode(ctx, actor.TenantID, code)
	}
	if err != nil {
		return previewFacts{}, apperr.From(err)
	}
	if leaveType.Status != "active" {
		return previewFacts{}, apperr.InvalidState.WithDetail("该假期类型已停用。")
	}
	from, err := parseTimestamp(startsAt)
	if err != nil {
		return previewFacts{}, apperr.Validation(apperr.FieldError{Field: "startAt", Code: "INVALID_TIMESTAMP", Message: "开始时间必须为 RFC3339 格式。"})
	}
	to, err := parseTimestamp(endsAt)
	if err != nil {
		return previewFacts{}, apperr.Validation(apperr.FieldError{Field: "endAt", Code: "INVALID_TIMESTAMP", Message: "结束时间必须为 RFC3339 格式。"})
	}
	policyVersion, rules, err := s.effectivePolicy(ctx, tx, actor.TenantID, from)
	if err != nil {
		return previewFacts{}, err
	}
	segments, err := rules.planSegments(from, to)
	if err != nil {
		return previewFacts{}, apperr.From(err)
	}
	var requested int64
	for _, segment := range segments {
		requested += segment.Minutes
	}
	if requested <= 0 {
		return previewFacts{}, apperr.Validation(apperr.FieldError{Field: "startAt", Code: "NO_WORKDAY", Message: "所选时间不在工作时间内，没有可计算的请假时长。"})
	}

	facts := previewFacts{
		employment:       employment,
		leaveType:        leaveType,
		policyVersion:    policyVersion,
		rules:            rules,
		segments:         segments,
		requestedMinutes: requested,
		standardDay:      rules.StandardDayMinutes(),
		policyToken:      policyVersionToken(policyVersion.ID),
	}
	var account LeaveAccount
	if tx != nil {
		account, err = s.store.LockLeaveAccountFor(tx, actor.TenantID, employment.EmploymentID, leaveType.ID, from)
	} else {
		account, err = s.store.LeaveAccountCovering(ctx, actor.TenantID, employment.EmploymentID, leaveType.ID, from)
	}
	if err != nil {
		if apperr.Is(err, "RESOURCE_NOT_FOUND") {
			facts.hasAccount = false
			facts.balanceVersion = balanceVersionToken(nil, policyVersion.ID)
			return facts, nil
		}
		return previewFacts{}, apperr.From(err)
	}
	facts.account = account
	facts.hasAccount = true
	facts.balanceVersion = balanceVersionToken([]LeaveAccount{account}, policyVersion.ID)
	return facts, nil
}

func segmentViews(segments []SegmentPlan) []LeaveSegmentView {
	result := make([]LeaveSegmentView, 0, len(segments))
	for _, segment := range segments {
		result = append(result, LeaveSegmentView{
			WorkDate: segment.WorkDate.Format("2006-01-02"),
			StartsAt: segment.StartsAt.UTC(),
			EndsAt:   segment.EndsAt.UTC(),
			Minutes:  segment.Minutes,
		})
	}
	return result
}

// PreviewLeave validates a request and returns balances without creating a
// document.
func (s *Service) PreviewLeave(ctx context.Context, input LeavePreviewInput) (LeavePreview, error) {
	facts, err := s.resolveFacts(ctx, nil, input.EmploymentID, input.LeaveTypeCode, input.StartsAt, input.EndsAt)
	if err != nil {
		return LeavePreview{}, err
	}
	available := int64(0)
	warnings := []string{}
	if facts.hasAccount {
		available = facts.account.AvailableMinutes()
	} else {
		warnings = append(warnings, "尚未为该假期类型分配额度，请联系 HR。")
	}
	if available < facts.requestedMinutes {
		warnings = append(warnings, "可用余额不足，提交将被拒绝。")
	}
	return LeavePreview{
		LeaveTypeCode:    facts.leaveType.Code,
		LeaveTypeName:    facts.leaveType.Name,
		EmploymentID:     ids.Encode(ids.Employment, facts.employment.EmploymentID),
		RequestedMinutes: facts.requestedMinutes,
		RequestedDays:    formatDays(facts.requestedMinutes, facts.standardDay),
		AvailableMinutes: available,
		AvailableDays:    formatDays(available, facts.standardDay),
		BalanceVersion:   facts.balanceVersion,
		PolicyVersion:    facts.policyToken,
		Segments:         segmentViews(facts.segments),
		Warnings:         warnings,
	}, nil
}

func requestHash(parts ...string) []byte {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return digest[:]
}

// SubmitLeave creates a leave application, reserves the balance and emits the
// workflow start event in one local transaction.
func (s *Service) SubmitLeave(ctx context.Context, input SubmitLeaveInput, meta RequestMeta) (LeaveApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveApplicationView{}, err
	}
	key := strings.TrimSpace(meta.IdempotencyKey)
	if key == "" {
		return LeaveApplicationView{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "提交请假必须携带 Idempotency-Key 请求头。"})
	}
	hash := requestHash(
		"leave.submit",
		ids.Encode(ids.Membership, actor.MembershipID),
		fmt.Sprintf("%d", input.EmploymentID),
		input.LeaveTypeCode, input.StartsAt, input.EndsAt, input.Reason,
	)
	var applicationID uint64
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     "attendance.leave.submit",
			Key:               key,
			RequestHash:       hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if reservation.Replay {
			applicationID = reservation.RefID
			return nil
		}
		appID, submitErr := s.submitInTx(ctx, tx, input)
		if submitErr != nil {
			return submitErr
		}
		applicationID = appID
		return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 201, "leave_application", appID)
	})
	if err != nil {
		return LeaveApplicationView{}, apperr.From(err)
	}
	return s.GetApplication(ctx, applicationID, false)
}

func (s *Service) submitInTx(ctx context.Context, tx *gorm.DB, input SubmitLeaveInput) (uint64, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return 0, err
	}
	facts, err := s.resolveFacts(ctx, tx, input.EmploymentID, input.LeaveTypeCode, input.StartsAt, input.EndsAt)
	if err != nil {
		return 0, err
	}
	if expected := strings.TrimSpace(input.ExpectedPolicyVersion); expected != "" && expected != facts.policyToken {
		return 0, apperr.New(409, "PREVIEW_STALE", "Preview stale", "考勤规则已更新，请重新预览后再提交。")
	}
	if expected := strings.TrimSpace(input.ExpectedBalanceVersion); expected != "" && expected != facts.balanceVersion {
		return 0, apperr.New(409, "PREVIEW_STALE", "Preview stale", "假期余额已变化，请重新预览后再提交。")
	}
	if !facts.hasAccount || facts.account.AvailableMinutes() < facts.requestedMinutes {
		return 0, apperr.New(422, "LEAVE_BALANCE_INSUFFICIENT", "Leave balance insufficient", "可用假期余额不足。")
	}
	from, _ := parseTimestamp(input.StartsAt)
	to, _ := parseTimestamp(input.EndsAt)
	overlap, err := s.store.OverlappingApplication(ctx, tx, actor.TenantID, facts.employment.EmploymentID, from, to)
	if err != nil {
		return 0, err
	}
	if overlap {
		return 0, apperr.New(409, "LEAVE_APPLICATION_OVERLAP", "Leave application overlap", "该时段已存在请假申请，不能重复提交。")
	}

	appID, err := s.store.NewID()
	if err != nil {
		return 0, err
	}
	now := s.now().UTC()
	app := LeaveApplication{
		TenantID:         actor.TenantID,
		ID:               appID,
		ApplicationNo:    fmt.Sprintf("LA-%d-%s", now.Year(), strings.ToUpper(strconv.FormatUint(appID, 36))),
		EmploymentID:     facts.employment.EmploymentID,
		LeaveTypeID:      facts.leaveType.ID,
		StartsAtUTC:      from,
		EndsAtUTC:        to,
		Timezone:         facts.rules.Timezone,
		RequestedMinutes: facts.requestedMinutes,
		Status:           LeaveSubmitted,
		SubmittedAt:      &now,
		Version:          1,
	}
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		ciphertext, encryptErr := s.cipher.EncryptString(reason)
		if encryptErr != nil {
			return 0, apperr.Internal
		}
		app.ReasonCiphertext = ciphertext
	}
	if err := s.store.CreateLeaveApplication(tx, app); err != nil {
		return 0, err
	}
	segments := make([]LeaveApplicationSegment, 0, len(facts.segments))
	for _, segment := range facts.segments {
		segmentID, idErr := s.store.NewID()
		if idErr != nil {
			return 0, idErr
		}
		segments = append(segments, LeaveApplicationSegment{
			TenantID:           actor.TenantID,
			ID:                 segmentID,
			LeaveApplicationID: appID,
			WorkDate:           segment.WorkDate,
			SegmentStartUTC:    segment.StartsAt.UTC(),
			SegmentEndUTC:      segment.EndsAt.UTC(),
			Minutes:            segment.Minutes,
		})
	}
	if err := s.store.CreateSegments(tx, segments); err != nil {
		return 0, err
	}
	reserved := facts.account.ReservedMinutes + facts.requestedMinutes
	balanceAfter := facts.account.GrantedMinutes - facts.account.UsedMinutes - reserved
	if err := s.store.UpdateLeaveAccount(tx, actor.TenantID, facts.account.ID, map[string]any{
		"reserved_minutes": reserved,
		"balance_version":  facts.account.BalanceVersion + 1,
	}); err != nil {
		return 0, err
	}
	entryID, err := s.store.NewID()
	if err != nil {
		return 0, err
	}
	if err := s.store.CreateLedgerEntry(tx, LeaveLedgerEntry{
		TenantID:          actor.TenantID,
		ID:                entryID,
		LeaveAccountID:    facts.account.ID,
		EntryType:         LedgerReserve,
		DeltaMinutes:      -facts.requestedMinutes,
		BalanceAfter:      balanceAfter,
		SourceType:        LedgerSourceApp,
		SourceID:          appID,
		IdempotencyKey:    ledgerKey("reserve", appID),
		EffectiveAt:       now,
		ActorMembershipID: &actor.MembershipID,
	}); err != nil {
		return 0, err
	}
	if err := s.emitSubmitted(ctx, tx, app, facts.leaveType); err != nil {
		return 0, err
	}
	if err := s.recordAudit(ctx, tx, "attendance.leave.submit", "leave_application", appID); err != nil {
		return 0, err
	}
	return appID, nil
}

func (s *Service) emitSubmitted(ctx context.Context, tx *gorm.DB, app LeaveApplication, leaveType LeaveType) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"subjectType":           SubjectLeaveApplication,
		"subjectId":             ids.Encode(ids.Reference, app.ID),
		"requesterMembershipId": ids.Encode(ids.Membership, actor.MembershipID),
		"employmentId":          ids.Encode(ids.Employment, app.EmploymentID),
		"leaveApplicationId":    ids.Encode(ids.LeaveApp, app.ID),
		"leaveTypeCode":         leaveType.Code,
		"requestedMinutes":      app.RequestedMinutes,
		"status":                app.Status,
		"submittedAt":           app.SubmittedAt,
		"variables": map[string]any{
			"leaveTypeCode":    leaveType.Code,
			"leaveTypeName":    leaveType.Name,
			"requestedMinutes": app.RequestedMinutes,
			"startsAt":         app.StartsAtUTC.Format(time.RFC3339),
			"endsAt":           app.EndsAtUTC.Format(time.RFC3339),
		},
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
		AggregateType:    "leave_application",
		AggregateID:      app.ID,
		AggregateVersion: app.Version,
		Type:             EventLeaveSubmitted,
		Data:             payload,
	})
	return err
}

// WithdrawLeave withdraws a not-yet-decided application and releases the
// reserved balance in one transaction.
func (s *Service) WithdrawLeave(ctx context.Context, applicationID uint64, meta RequestMeta) (LeaveApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveApplicationView{}, err
	}
	key := strings.TrimSpace(meta.IdempotencyKey)
	if key == "" {
		return LeaveApplicationView{}, apperr.Validation(apperr.FieldError{Field: "Idempotency-Key", Code: "REQUIRED", Message: "撤回请假必须携带 Idempotency-Key 请求头。"})
	}
	application, err := s.store.LeaveApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return LeaveApplicationView{}, apperr.From(err)
	}
	if _, selfErr := s.selfEmployment(ctx, application.EmploymentID); selfErr != nil {
		return LeaveApplicationView{}, selfErr
	}
	switch application.Status {
	case LeaveSubmitted, LeavePendingApproval, LeaveBlocked:
	default:
		return LeaveApplicationView{}, apperr.InvalidState.WithDetail("当前状态不允许撤回请假申请。")
	}
	if meta.IfMatch != 0 && meta.IfMatch != application.Version {
		return LeaveApplicationView{}, apperr.VersionConflict
	}
	hash := requestHash("leave.withdraw", ids.Encode(ids.Membership, actor.MembershipID), fmt.Sprintf("%d", applicationID), fmt.Sprintf("%d", meta.IfMatch))
	var instanceID *uint64
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		reservation, reserveErr := s.idempotency.Reserve(ctx, tx, idempotency.Request{
			TenantID:          actor.TenantID,
			ActorMembershipID: actor.MembershipID,
			OperationCode:     "attendance.leave.withdraw",
			Key:               key,
			RequestHash:       hash,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if reservation.Replay {
			return nil
		}
		current, loadErr := s.store.LeaveApplicationByIDTx(tx, actor.TenantID, applicationID)
		if loadErr != nil {
			return loadErr
		}
		if current.Status != LeaveSubmitted && current.Status != LeavePendingApproval && current.Status != LeaveBlocked {
			return apperr.InvalidState.WithDetail("当前状态不允许撤回请假申请。")
		}
		now := s.now().UTC()
		if updateErr := s.store.UpdateLeaveApplication(tx, actor.TenantID, applicationID, map[string]any{
			"status":                    LeaveWithdrawn,
			"decided_at":                now,
			"workflow_start_error_code": nil,
			"version":                   current.Version + 1,
		}); updateErr != nil {
			return updateErr
		}
		if ledgerErr := s.applyLedger(ctx, tx, current, "release"); ledgerErr != nil {
			return ledgerErr
		}
		if eventErr := s.emitWithdrawn(ctx, tx, current); eventErr != nil {
			return eventErr
		}
		if auditErr := s.recordAudit(ctx, tx, "attendance.leave.withdraw", "leave_application", applicationID); auditErr != nil {
			return auditErr
		}
		instanceID = current.WorkflowInstanceID
		return s.idempotency.Complete(ctx, tx, actor.TenantID, reservation.RecordID, 200, "leave_application", applicationID)
	})
	if err != nil {
		return LeaveApplicationView{}, apperr.From(err)
	}
	if instanceID != nil && s.workflow != nil {
		if cancelErr := s.workflow.Cancel(ctx, actor.TenantID, SubjectLeaveApplication, applicationID, actor.MembershipID); cancelErr != nil && !apperr.Is(cancelErr, "RESOURCE_NOT_FOUND") {
			s.log.Warn("could not cancel the leave approval after withdrawal", "applicationId", applicationID, "error", cancelErr.Error())
		}
	}
	return s.GetApplication(ctx, applicationID, false)
}

func (s *Service) emitWithdrawn(ctx context.Context, tx *gorm.DB, app LeaveApplication) error {
	if s.outbox == nil {
		return apperr.DependencyUnavailable
	}
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"subjectType":             SubjectLeaveApplication,
		"subjectId":               ids.Encode(ids.Reference, app.ID),
		"leaveApplicationId":      ids.Encode(ids.LeaveApp, app.ID),
		"withdrawnByMembershipId": ids.Encode(ids.Membership, actor.MembershipID),
		"status":                  LeaveWithdrawn,
		"withdrawnAt":             s.now().UTC(),
	}
	_, err = s.outbox.Append(tx, actor.TenantID, outbox.NewEvent{
		AggregateType:    "leave_application",
		AggregateID:      app.ID,
		AggregateVersion: app.Version + 1,
		Type:             EventLeaveWithdrawn,
		Data:             payload,
	})
	return err
}

// RetryLeaveWorkflow replays a blocked workflow start for an application.
func (s *Service) RetryLeaveWorkflow(ctx context.Context, applicationID uint64) (LeaveApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveApplicationView{}, err
	}
	if s.workflow == nil {
		return LeaveApplicationView{}, apperr.DependencyUnavailable
	}
	application, err := s.store.LeaveApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return LeaveApplicationView{}, apperr.From(err)
	}
	if application.Status != LeaveBlocked && application.Status != LeaveSubmitted {
		return LeaveApplicationView{}, apperr.InvalidState.WithDetail("只有流程启动阻塞的申请可以重试启动。")
	}
	if application.WorkflowStartErrorCode == nil {
		return LeaveApplicationView{}, apperr.InvalidState.WithDetail("该申请没有阻塞的流程启动。")
	}
	instance, retryErr := s.workflow.RetryStart(ctx, actor.TenantID, SubjectLeaveApplication, applicationID)
	if retryErr != nil {
		return LeaveApplicationView{}, apperr.From(retryErr)
	}
	if err := s.store.UpdateLeaveApplication(nil, actor.TenantID, applicationID, map[string]any{
		"status":                    LeavePendingApproval,
		"workflow_instance_id":      instance.ID,
		"workflow_start_error_code": nil,
		"version":                   application.Version + 1,
	}); err != nil {
		return LeaveApplicationView{}, apperr.From(err)
	}
	return s.GetApplication(ctx, applicationID, false)
}

// applyLedger moves reserved minutes to used (consume) or back to available
// (release). Replays are ignored through the ledger idempotency key.
func (s *Service) applyLedger(ctx context.Context, tx *gorm.DB, app LeaveApplication, action string) error {
	actor, err := s.actor(ctx)
	if err != nil {
		return err
	}
	key := ledgerKey(action, app.ID)
	if _, exists, lookupErr := s.store.LedgerEntryByKeyTx(tx, actor.TenantID, key); lookupErr != nil {
		return lookupErr
	} else if exists {
		return nil
	}
	account, err := s.store.LockLeaveAccountFor(tx, actor.TenantID, app.EmploymentID, app.LeaveTypeID, app.StartsAtUTC)
	if err != nil {
		return err
	}
	used := account.UsedMinutes
	reserved := account.ReservedMinutes
	delta := int64(0)
	entryType := LedgerConsume
	switch action {
	case "consume":
		used += app.RequestedMinutes
		reserved -= app.RequestedMinutes
	case "release":
		reserved -= app.RequestedMinutes
		delta = app.RequestedMinutes
		entryType = LedgerRelease
	default:
		return errors.New("unsupported leave ledger action")
	}
	if reserved < 0 {
		reserved = 0
	}
	if err := s.store.UpdateLeaveAccount(tx, actor.TenantID, account.ID, map[string]any{
		"used_minutes":     used,
		"reserved_minutes": reserved,
		"balance_version":  account.BalanceVersion + 1,
	}); err != nil {
		return err
	}
	entryID, err := s.store.NewID()
	if err != nil {
		return err
	}
	return s.store.CreateLedgerEntry(tx, LeaveLedgerEntry{
		TenantID:       actor.TenantID,
		ID:             entryID,
		LeaveAccountID: account.ID,
		EntryType:      entryType,
		DeltaMinutes:   delta,
		BalanceAfter:   account.GrantedMinutes - used - reserved,
		SourceType:     LedgerSourceApp,
		SourceID:       app.ID,
		IdempotencyKey: key,
		EffectiveAt:    s.now().UTC(),
	})
}

// GetApplication returns one application the caller may read.
func (s *Service) GetApplication(ctx context.Context, applicationID uint64, canReadAll bool) (LeaveApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveApplicationView{}, err
	}
	application, err := s.store.LeaveApplicationByID(ctx, actor.TenantID, applicationID)
	if err != nil {
		return LeaveApplicationView{}, apperr.From(err)
	}
	if !canReadAll {
		if _, selfErr := s.selfEmployment(ctx, application.EmploymentID); selfErr != nil {
			return LeaveApplicationView{}, apperr.NotFound
		}
	}
	views, err := s.applicationViews(ctx, actor.TenantID, []LeaveApplication{application}, true)
	if err != nil {
		return LeaveApplicationView{}, err
	}
	if len(views) == 0 {
		return LeaveApplicationView{}, apperr.Internal
	}
	return views[0], nil
}

// ListApplications returns the applications visible to the caller.
func (s *Service) ListApplications(ctx context.Context, status string, employmentID uint64, from, to string, limit int, canReadAll bool) ([]LeaveApplicationView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	filter := LeaveApplicationFilter{Limit: limit}
	if trimmed := strings.TrimSpace(status); trimmed != "" {
		filter.Statuses = []string{trimmed}
	}
	if canReadAll {
		if employmentID != 0 {
			filter.EmploymentIDs = []uint64{employmentID}
		} else {
			employeeIDs, scopeErr := s.employment.ScopedEmployeeIDs(ctx)
			if scopeErr != nil {
				return nil, apperr.From(scopeErr)
			}
			index := make([]uint64, 0, len(employeeIDs))
			for employeeID := range employeeIDs {
				index = append(index, employeeID)
			}
			snapshots, snapshotErr := s.employment.EmploymentSnapshotsByEmployees(ctx, index)
			if snapshotErr != nil {
				return nil, apperr.From(snapshotErr)
			}
			for _, snapshot := range snapshots {
				filter.EmploymentIDs = append(filter.EmploymentIDs, snapshot.EmploymentID)
			}
			if len(filter.EmploymentIDs) == 0 {
				return []LeaveApplicationView{}, nil
			}
		}
	} else {
		snapshot, selfErr := s.selfEmployment(ctx, employmentID)
		if selfErr != nil {
			return nil, selfErr
		}
		filter.EmploymentIDs = []uint64{snapshot.EmploymentID}
	}
	if strings.TrimSpace(from) != "" {
		parsed, parseErr := parseDate(strings.TrimSpace(from))
		if parseErr != nil {
			return nil, apperr.Validation(apperr.FieldError{Field: "from", Code: "INVALID_DATE", Message: "开始日期格式应为 YYYY-MM-DD。"})
		}
		filter.From = &parsed
	}
	if strings.TrimSpace(to) != "" {
		parsed, parseErr := parseDate(strings.TrimSpace(to))
		if parseErr != nil {
			return nil, apperr.Validation(apperr.FieldError{Field: "to", Code: "INVALID_DATE", Message: "结束日期格式应为 YYYY-MM-DD。"})
		}
		filter.To = &parsed
	}
	applications, err := s.store.LeaveApplications(ctx, actor.TenantID, filter)
	if err != nil {
		return nil, apperr.From(err)
	}
	return s.applicationViews(ctx, actor.TenantID, applications, false)
}

func (s *Service) applicationViews(ctx context.Context, tenantID uint64, applications []LeaveApplication, withSegments bool) ([]LeaveApplicationView, error) {
	if len(applications) == 0 {
		return []LeaveApplicationView{}, nil
	}
	types, err := s.leaveTypeIndex(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	names := map[uint64]employee.EmploymentSnapshot{}
	for _, application := range applications {
		if _, ok := names[application.EmploymentID]; ok {
			continue
		}
		snapshot, snapshotErr := s.employment.EmploymentSnapshot(ctx, application.EmploymentID)
		if snapshotErr == nil {
			names[application.EmploymentID] = snapshot
		}
	}
	standardDay := s.standardDayMinutesFor(ctx, tenantID)
	result := make([]LeaveApplicationView, 0, len(applications))
	for _, application := range applications {
		view := LeaveApplicationView{
			ApplicationID:       ids.Encode(ids.LeaveApp, application.ID),
			ApplicationNo:       application.ApplicationNo,
			EmploymentID:        ids.Encode(ids.Employment, application.EmploymentID),
			StartsAt:            application.StartsAtUTC.UTC(),
			EndsAt:              application.EndsAtUTC.UTC(),
			Timezone:            application.Timezone,
			RequestedMinutes:    application.RequestedMinutes,
			RequestedDays:       formatDays(application.RequestedMinutes, standardDay),
			Status:              application.Status,
			WorkflowStartStatus: workflowStartStatus(application.WorkflowInstanceID, application.WorkflowStartErrorCode),
			AllowedActions:      allowedActions(application),
			Version:             application.Version,
			CreatedAt:           application.CreatedAt,
			UpdatedAt:           application.UpdatedAt,
			SubmittedAt:         application.SubmittedAt,
			DecidedAt:           application.DecidedAt,
		}
		if snapshot, ok := names[application.EmploymentID]; ok {
			view.EmployeeID = ids.Encode(ids.Employee, snapshot.EmployeeID)
			view.EmployeeName = snapshot.EmployeeName
		}
		if leaveType, ok := types[application.LeaveTypeID]; ok {
			view.LeaveTypeCode = leaveType.Code
			view.LeaveTypeName = leaveType.Name
		}
		if application.WorkflowInstanceID != nil {
			encoded := ids.Encode(ids.WorkflowInst, *application.WorkflowInstanceID)
			view.WorkflowInstanceID = &encoded
		}
		if application.WorkflowStartErrorCode != nil {
			code := *application.WorkflowStartErrorCode
			view.WorkflowStartErrorCode = &code
			hint := leaveErrorHint(code)
			view.NextStep = &hint
		}
		if len(application.ReasonCiphertext) > 0 {
			if reason, decryptErr := s.cipher.DecryptString(application.ReasonCiphertext); decryptErr == nil {
				view.Reason = &reason
			}
		}
		if withSegments {
			segments, segmentErr := s.store.SegmentsByApplication(ctx, tenantID, application.ID)
			if segmentErr != nil {
				return nil, apperr.From(segmentErr)
			}
			items := make([]LeaveSegmentView, 0, len(segments))
			for _, segment := range segments {
				items = append(items, LeaveSegmentView{
					WorkDate: segment.WorkDate.Format("2006-01-02"),
					StartsAt: segment.SegmentStartUTC.UTC(),
					EndsAt:   segment.SegmentEndUTC.UTC(),
					Minutes:  segment.Minutes,
				})
			}
			view.Segments = items
		}
		result = append(result, view)
	}
	return result, nil
}

func workflowStartStatus(instanceID *uint64, errorCode *string) string {
	// A blocked start has an instance in the blocked state and a safe reason
	// code; the reason code wins because the workflow never started approving.
	if errorCode != nil {
		return "blocked"
	}
	if instanceID != nil {
		return "started"
	}
	return "pending"
}

func allowedActions(application LeaveApplication) []string {
	actions := []string{}
	switch application.Status {
	case LeaveSubmitted:
		actions = append(actions, "withdraw")
		if application.WorkflowStartErrorCode != nil {
			actions = append(actions, "retry-workflow-start")
		}
	case LeavePendingApproval, LeaveBlocked:
		actions = append(actions, "withdraw")
	}
	return actions
}

func leaveErrorHint(code string) string {
	switch code {
	case "NO_TEMPLATE", "WORKFLOW_TEMPLATE_MISSING":
		return "缺少已发布的请假审批模板，请管理员配置后重试启动。"
	case "NO_MANAGER":
		return "未解析到直属上级审批人，请管理员补齐任职关系中的上级后重试启动。"
	case "NO_APPROVER":
		return "未解析到具备请假审批权限的人事审批人，请管理员授权后重试启动。"
	case "SELF_APPROVAL":
		return "唯一可用的审批人不能是申请人本人，请管理员补充独立审批人后重试启动。"
	default:
		return "审批流程启动受阻，请联系管理员处理后在申请详情中重试启动。"
	}
}
