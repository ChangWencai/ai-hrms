package attendance

import (
	"context"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"gorm.io/gorm"
)

// LeaveAccountView is the API projection of one balance account.
type LeaveAccountView struct {
	AccountID        string    `json:"accountId"`
	EmploymentID     string    `json:"employmentId"`
	LeaveTypeID      string    `json:"leaveTypeId"`
	LeaveTypeCode    string    `json:"leaveTypeCode"`
	LeaveTypeName    string    `json:"leaveTypeName"`
	PeriodStart      string    `json:"periodStart"`
	PeriodEnd        *string   `json:"periodEnd,omitempty"`
	GrantedMinutes   int64     `json:"grantedMinutes"`
	UsedMinutes      int64     `json:"usedMinutes"`
	ReservedMinutes  int64     `json:"reservedMinutes"`
	AvailableMinutes int64     `json:"availableMinutes"`
	GrantedDays      string    `json:"grantedDays"`
	UsedDays         string    `json:"usedDays"`
	ReservedDays     string    `json:"reservedDays"`
	AvailableDays    string    `json:"availableDays"`
	BalanceVersion   string    `json:"balanceVersion"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// LedgerEntryView is the API projection of one balance movement.
type LedgerEntryView struct {
	EntryID      string    `json:"entryId"`
	EntryType    string    `json:"entryType"`
	DeltaMinutes int64     `json:"deltaMinutes"`
	BalanceAfter int64     `json:"balanceAfterMinutes"`
	SourceType   string    `json:"sourceType"`
	SourceID     string    `json:"sourceId"`
	EffectiveAt  time.Time `json:"effectiveAt"`
	CreatedAt    time.Time `json:"createdAt"`
}

func (s *Service) leaveTypeIndex(ctx context.Context, tenantID uint64) (map[uint64]LeaveType, error) {
	records, err := s.store.LeaveTypes(ctx, tenantID, true)
	if err != nil {
		return nil, apperr.From(err)
	}
	index := make(map[uint64]LeaveType, len(records))
	for _, record := range records {
		index[record.ID] = record
	}
	return index, nil
}

func (s *Service) accountViews(ctx context.Context, tenantID uint64, accounts []LeaveAccount, standardDayMinutes int64) ([]LeaveAccountView, error) {
	if len(accounts) == 0 {
		return []LeaveAccountView{}, nil
	}
	types, err := s.leaveTypeIndex(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	result := make([]LeaveAccountView, 0, len(accounts))
	for _, account := range accounts {
		view := LeaveAccountView{
			AccountID:        ids.Encode(ids.LeaveAccount, account.ID),
			EmploymentID:     ids.Encode(ids.Employment, account.EmploymentID),
			LeaveTypeID:      ids.Encode(ids.LeaveType, account.LeaveTypeID),
			PeriodStart:      account.PeriodStart.Format("2006-01-02"),
			GrantedMinutes:   account.GrantedMinutes,
			UsedMinutes:      account.UsedMinutes,
			ReservedMinutes:  account.ReservedMinutes,
			AvailableMinutes: account.AvailableMinutes(),
			GrantedDays:      formatDays(account.GrantedMinutes, standardDayMinutes),
			UsedDays:         formatDays(account.UsedMinutes, standardDayMinutes),
			ReservedDays:     formatDays(account.ReservedMinutes, standardDayMinutes),
			AvailableDays:    formatDays(account.AvailableMinutes(), standardDayMinutes),
			BalanceVersion:   balanceVersionToken([]LeaveAccount{account}, 0),
			UpdatedAt:        account.UpdatedAt,
		}
		if leaveType, ok := types[account.LeaveTypeID]; ok {
			view.LeaveTypeCode = leaveType.Code
			view.LeaveTypeName = leaveType.Name
		}
		if account.PeriodEnd != nil {
			formatted := account.PeriodEnd.Format("2006-01-02")
			view.PeriodEnd = &formatted
		}
		result = append(result, view)
	}
	return result, nil
}

// standardDayMinutesFor loads the standard day capacity of the effective policy.
func (s *Service) standardDayMinutesFor(ctx context.Context, tenantID uint64) int64 {
	_, rules, err := s.effectivePolicy(ctx, nil, tenantID, s.now().UTC())
	if err != nil {
		return 480
	}
	minutes := rules.StandardDayMinutes()
	if minutes <= 0 {
		return 480
	}
	return minutes
}

// ListAccounts returns the leave balances visible to the caller. HR reads any
// employment; a member without the read permission only sees their own.
func (s *Service) ListAccounts(ctx context.Context, employmentID uint64, canReadAll bool) ([]LeaveAccountView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	var targets []uint64
	if canReadAll {
		if employmentID != 0 {
			targets = []uint64{employmentID}
		} else {
			employeeIDs, scopeErr := s.employment.ScopedEmployeeIDs(ctx)
			if scopeErr != nil {
				return nil, apperr.From(scopeErr)
			}
			ids := make([]uint64, 0, len(employeeIDs))
			for employeeID := range employeeIDs {
				ids = append(ids, employeeID)
			}
			snapshots, snapshotErr := s.employment.EmploymentSnapshotsByEmployees(ctx, ids)
			if snapshotErr != nil {
				return nil, apperr.From(snapshotErr)
			}
			for _, snapshot := range snapshots {
				targets = append(targets, snapshot.EmploymentID)
			}
		}
	} else {
		snapshot, selfErr := s.selfEmployment(ctx, employmentID)
		if selfErr != nil {
			return nil, selfErr
		}
		targets = []uint64{snapshot.EmploymentID}
	}
	accounts, err := s.store.LeaveAccountsByEmployments(ctx, actor.TenantID, targets)
	if err != nil {
		return nil, apperr.From(err)
	}
	return s.accountViews(ctx, actor.TenantID, accounts, s.standardDayMinutesFor(ctx, actor.TenantID))
}

// GrantLeaveInput grants or adjusts a leave balance for one employment.
type GrantLeaveInput struct {
	EmploymentID   uint64
	LeaveTypeCode  string
	GrantedMinutes int64
	PeriodStart    string
	PeriodEnd      string
}

// GrantLeave creates an account or adds a grant to the account covering the
// period, appending an idempotent ledger entry.
func (s *Service) GrantLeave(ctx context.Context, input GrantLeaveInput) (LeaveAccountView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return LeaveAccountView{}, err
	}
	if input.EmploymentID == 0 {
		return LeaveAccountView{}, apperr.Validation(apperr.FieldError{Field: "employmentId", Code: "REQUIRED", Message: "必须指定用工关系。"})
	}
	leaveTypeCode := strings.TrimSpace(input.LeaveTypeCode)
	if leaveTypeCode == "" {
		return LeaveAccountView{}, apperr.Validation(apperr.FieldError{Field: "leaveTypeCode", Code: "REQUIRED", Message: "必须指定假期类型。"})
	}
	if input.GrantedMinutes == 0 || input.GrantedMinutes > 24*60*366 {
		return LeaveAccountView{}, apperr.Validation(apperr.FieldError{Field: "grantedMinutes", Code: "INVALID_MINUTES", Message: "授予分钟数必须为正数且不超过 366 天。"})
	}
	periodStart, err := parseDate(strings.TrimSpace(input.PeriodStart))
	if err != nil {
		return LeaveAccountView{}, apperr.Validation(apperr.FieldError{Field: "periodStart", Code: "INVALID_DATE", Message: "账期开始日期格式应为 YYYY-MM-DD。"})
	}
	var periodEnd *time.Time
	if strings.TrimSpace(input.PeriodEnd) != "" {
		parsed, parseErr := parseDate(strings.TrimSpace(input.PeriodEnd))
		if parseErr != nil {
			return LeaveAccountView{}, apperr.Validation(apperr.FieldError{Field: "periodEnd", Code: "INVALID_DATE", Message: "账期结束日期格式应为 YYYY-MM-DD。"})
		}
		if !parsed.After(periodStart) {
			return LeaveAccountView{}, apperr.Validation(apperr.FieldError{Field: "periodEnd", Code: "INVALID_PERIOD", Message: "账期结束日期必须晚于开始日期。"})
		}
		periodEnd = &parsed
	}
	if _, err := s.employment.EmploymentSnapshot(ctx, input.EmploymentID); err != nil {
		return LeaveAccountView{}, apperr.From(err)
	}
	leaveType, err := s.store.LeaveTypeByCode(ctx, actor.TenantID, leaveTypeCode)
	if err != nil {
		return LeaveAccountView{}, apperr.From(err)
	}
	if leaveType.Status != "active" {
		return LeaveAccountView{}, apperr.InvalidState.WithDetail("该假期类型已停用。")
	}
	var accountID uint64
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		account, lockErr := s.store.LockLeaveAccountFor(tx, actor.TenantID, input.EmploymentID, leaveType.ID, periodStart)
		if lockErr != nil {
			if !apperr.Is(lockErr, "RESOURCE_NOT_FOUND") {
				return lockErr
			}
			newID, idErr := s.store.NewID()
			if idErr != nil {
				return idErr
			}
			account = LeaveAccount{
				TenantID:     actor.TenantID,
				ID:           newID,
				EmploymentID: input.EmploymentID,
				LeaveTypeID:  leaveType.ID,
				PeriodStart:  periodStart,
				PeriodEnd:    periodEnd,
			}
			if createErr := s.store.CreateLeaveAccount(tx, account); createErr != nil {
				return createErr
			}
		}
		accountID = account.ID
		granted := account.GrantedMinutes + input.GrantedMinutes
		if updateErr := s.store.UpdateLeaveAccount(tx, actor.TenantID, account.ID, map[string]any{
			"granted_minutes": granted,
			"balance_version": account.BalanceVersion + 1,
		}); updateErr != nil {
			return updateErr
		}
		available := granted - account.UsedMinutes - account.ReservedMinutes
		entryID, idErr := s.store.NewID()
		if idErr != nil {
			return idErr
		}
		entryKey := ledgerKey("grant", entryID)
		return s.store.CreateLedgerEntry(tx, LeaveLedgerEntry{
			TenantID:          actor.TenantID,
			ID:                entryID,
			LeaveAccountID:    account.ID,
			EntryType:         LedgerGrant,
			DeltaMinutes:      input.GrantedMinutes,
			BalanceAfter:      available,
			SourceType:        LedgerSourceManual,
			SourceID:          account.ID,
			IdempotencyKey:    entryKey,
			EffectiveAt:       s.now().UTC(),
			ActorMembershipID: &actor.MembershipID,
		})
	})
	if err != nil {
		return LeaveAccountView{}, apperr.From(err)
	}
	account, err := s.store.LeaveAccountByID(ctx, actor.TenantID, accountID)
	if err != nil {
		return LeaveAccountView{}, apperr.From(err)
	}
	views, err := s.accountViews(ctx, actor.TenantID, []LeaveAccount{account}, s.standardDayMinutesFor(ctx, actor.TenantID))
	if err != nil {
		return LeaveAccountView{}, err
	}
	if len(views) == 0 {
		return LeaveAccountView{}, apperr.Internal
	}
	return views[0], nil
}

// Ledger returns the movements of one account. HR reads any account; a member
// only reads an account of their own employment.
func (s *Service) Ledger(ctx context.Context, accountID uint64, canReadAll bool) ([]LedgerEntryView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	account, err := s.store.LeaveAccountByID(ctx, actor.TenantID, accountID)
	if err != nil {
		return nil, apperr.From(err)
	}
	if !canReadAll {
		self, selfErr := s.selfEmployment(ctx, account.EmploymentID)
		if selfErr != nil || self.EmploymentID != account.EmploymentID {
			return nil, apperr.NotFound
		}
	}
	entries, err := s.store.LedgerEntries(ctx, actor.TenantID, accountID, 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	result := make([]LedgerEntryView, 0, len(entries))
	for _, entry := range entries {
		result = append(result, LedgerEntryView{
			EntryID:      ids.Encode(ids.LedgerEntry, entry.ID),
			EntryType:    entry.EntryType,
			DeltaMinutes: entry.DeltaMinutes,
			BalanceAfter: entry.BalanceAfter,
			SourceType:   entry.SourceType,
			SourceID:     ids.Encode(ids.Reference, entry.SourceID),
			EffectiveAt:  entry.EffectiveAt,
			CreatedAt:    entry.CreatedAt,
		})
	}
	return result, nil
}
