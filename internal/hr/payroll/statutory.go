package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/store"
	"gorm.io/gorm"
)

// Contribution rule and statutory profile status values.
const (
	RuleDraft     = "draft"
	RuleActive    = "active"
	ProfileActive = "active"
)

// RegionalContributionRule holds the statutory parameters of one region.
type RegionalContributionRule struct {
	TenantID               uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	RegionCode             string     `gorm:"column:region_code;size:32;not null"`
	RuleCode               string     `gorm:"column:rule_code;size:64;not null"`
	VersionNo              uint32     `gorm:"column:version_no;not null"`
	ParametersJSON         []byte     `gorm:"column:parameters_json;type:json;not null"`
	EffectiveFrom          time.Time  `gorm:"column:effective_from;type:date;not null"`
	EffectiveTo            *time.Time `gorm:"column:effective_to;type:date"`
	Status                 string     `gorm:"column:status;size:24;not null;default:draft"`
	ApprovedByMembershipID *uint64    `gorm:"column:approved_by_membership_id"`
	ApprovedAt             *time.Time `gorm:"column:approved_at"`
	CreatedAt              time.Time  `gorm:"column:created_at;autoCreateTime"`
}

// TableName binds the model to the baseline table.
func (RegionalContributionRule) TableName() string { return "regional_contribution_rules" }

// EmployeeStatutoryProfile stores the encrypted statutory parameters of one
// employment in a region.
type EmployeeStatutoryProfile struct {
	TenantID             uint64     `gorm:"column:tenant_id;primaryKey;autoIncrement:false"`
	ID                   uint64     `gorm:"column:id;primaryKey;autoIncrement:false"`
	EmploymentID         uint64     `gorm:"column:employment_id;not null"`
	RegionCode           string     `gorm:"column:region_code;size:32;not null"`
	ProfileCiphertext    []byte     `gorm:"column:profile_ciphertext;type:mediumblob;not null"`
	LookupHashesJSON     []byte     `gorm:"column:lookup_hashes_json;type:json"`
	ValidFrom            time.Time  `gorm:"column:valid_from;type:date;not null"`
	ValidTo              *time.Time `gorm:"column:valid_to;type:date"`
	EncryptionKeyVersion string     `gorm:"column:encryption_key_version;size:64;not null"`
	CreatedAt            time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

// TableName binds the model to the baseline table.
func (EmployeeStatutoryProfile) TableName() string { return "employee_statutory_profiles" }

// ContributionRate is one employee/employer rate pair.
type ContributionRate struct {
	Employee string `json:"employee"`
	Employer string `json:"employer"`
}

// ContributionParameters is the validated rule document of a region.
type ContributionParameters struct {
	BaseMin      string           `json:"baseMin"`
	BaseMax      string           `json:"baseMax"`
	Pension      ContributionRate `json:"pension"`
	Medical      ContributionRate `json:"medical"`
	Unemployment ContributionRate `json:"unemployment"`
	HousingFund  ContributionRate `json:"housingFund"`
}

// ContributionAmount is one computed statutory contribution.
type ContributionAmount struct {
	Item           string `json:"item"`
	Base           string `json:"base"`
	EmployeeAmount string `json:"employeeAmount"`
	EmployerAmount string `json:"employerAmount"`
}

// ContributionResult is the statutory contribution of one employment-month.
type ContributionResult struct {
	EmploymentID  string               `json:"employmentId"`
	RegionCode    string               `json:"regionCode"`
	RuleID        string               `json:"ruleId"`
	Year          int                  `json:"year"`
	Month         int                  `json:"month"`
	Items         []ContributionAmount `json:"items"`
	EmployeeTotal string               `json:"employeeTotal"`
	EmployerTotal string               `json:"employerTotal"`
}

// RegionalRuleView is the API projection of a contribution rule.
type RegionalRuleView struct {
	RuleID        string                 `json:"ruleId"`
	RegionCode    string                 `json:"regionCode"`
	RuleCode      string                 `json:"ruleCode"`
	VersionNo     uint32                 `json:"versionNo"`
	Parameters    ContributionParameters `json:"parameters"`
	EffectiveFrom string                 `json:"effectiveFrom"`
	EffectiveTo   *string                `json:"effectiveTo,omitempty"`
	Status        string                 `json:"status"`
}

// StatutoryProfileView is the API projection of a statutory profile.
type StatutoryProfileView struct {
	ProfileID    string  `json:"profileId"`
	EmploymentID string  `json:"employmentId"`
	RegionCode   string  `json:"regionCode"`
	BaseAmount   string  `json:"baseAmount"`
	HousingBase  string  `json:"housingFundBase"`
	ValidFrom    string  `json:"validFrom"`
	ValidTo      *string `json:"validTo,omitempty"`
}

// statutoryProfilePayload is the encrypted content of a profile.
type statutoryProfilePayload struct {
	BaseAmount  string `json:"baseAmount"`
	HousingBase string `json:"housingFundBase"`
}

// CreateRegionalRuleInput creates a new version of a regional rule.
type CreateRegionalRuleInput struct {
	RegionCode    string
	RuleCode      string
	Parameters    ContributionParameters
	EffectiveFrom string
	EffectiveTo   string
}

// CreateRegionalRule appends a new version of a region's contribution rule.
func (s *Service) CreateRegionalRule(ctx context.Context, input CreateRegionalRuleInput) (RegionalRuleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return RegionalRuleView{}, err
	}
	regionCode := strings.TrimSpace(input.RegionCode)
	if regionCode == "" || len(regionCode) > 32 {
		return RegionalRuleView{}, apperr.Validation(apperr.FieldError{Field: "regionCode", Code: "INVALID_REGION", Message: "地区代码不能为空且不超过 32 个字符。"})
	}
	ruleCode := strings.TrimSpace(input.RuleCode)
	if ruleCode == "" || len(ruleCode) > 64 {
		return RegionalRuleView{}, apperr.Validation(apperr.FieldError{Field: "ruleCode", Code: "INVALID_RULE", Message: "规则代码不能为空且不超过 64 个字符。"})
	}
	parameters := input.Parameters
	if validationErr := validateContributionParameters(parameters); validationErr != nil {
		return RegionalRuleView{}, validationErr
	}
	effectiveFrom, err := parseDate(input.EffectiveFrom)
	if err != nil {
		return RegionalRuleView{}, apperr.Validation(apperr.FieldError{Field: "effectiveFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	var effectiveTo *time.Time
	if strings.TrimSpace(input.EffectiveTo) != "" {
		parsed, parseErr := parseDate(input.EffectiveTo)
		if parseErr != nil {
			return RegionalRuleView{}, apperr.Validation(apperr.FieldError{Field: "effectiveTo", Code: "INVALID_DATE", Message: "失效日期格式应为 YYYY-MM-DD。"})
		}
		if !parsed.After(effectiveFrom) {
			return RegionalRuleView{}, apperr.Validation(apperr.FieldError{Field: "effectiveTo", Code: "INVALID_PERIOD", Message: "失效日期必须晚于生效日期。"})
		}
		effectiveTo = &parsed
	}
	encoded, marshalErr := json.Marshal(parameters)
	if marshalErr != nil {
		return RegionalRuleView{}, apperr.Internal
	}
	id, err := s.store.NewID()
	if err != nil {
		return RegionalRuleView{}, apperr.Internal
	}
	record := RegionalContributionRule{
		TenantID: actor.TenantID, ID: id, RegionCode: regionCode, RuleCode: ruleCode,
		ParametersJSON: encoded, EffectiveFrom: effectiveFrom, EffectiveTo: effectiveTo,
		Status: RuleActive,
	}
	approvedBy := actor.MembershipID
	now := s.now().UTC()
	record.ApprovedByMembershipID = &approvedBy
	record.ApprovedAt = &now
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		version, versionErr := s.store.NextRuleVersion(tx, actor.TenantID, regionCode, ruleCode)
		if versionErr != nil {
			return versionErr
		}
		record.VersionNo = version
		if createErr := s.store.CreateRegionalRule(tx, record); createErr != nil {
			if store.IsDuplicate(createErr) {
				return apperr.New(409, "CONTRIBUTION_RULE_CONFLICT", "Rule conflict", "该地区规则正在被其他请求处理，请稍后重试。")
			}
			return createErr
		}
		return s.recordAudit(ctx, tx, "payroll.contribution_rule.create", "regional_contribution_rule", id)
	})
	if err != nil {
		return RegionalRuleView{}, apperr.From(err)
	}
	return regionalRuleView(record), nil
}

// ListRegionalRules lists contribution rules, optionally filtered by region.
func (s *Service) ListRegionalRules(ctx context.Context, regionCode string) ([]RegionalRuleView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.store.RegionalRules(ctx, actor.TenantID, strings.TrimSpace(regionCode), 100)
	if err != nil {
		return nil, apperr.From(err)
	}
	views := make([]RegionalRuleView, 0, len(records))
	for _, record := range records {
		views = append(views, regionalRuleView(record))
	}
	return views, nil
}

// SetStatutoryProfileInput sets one employment's statutory parameters.
type SetStatutoryProfileInput struct {
	EmploymentID uint64
	RegionCode   string
	BaseAmount   string
	HousingBase  string
	ValidFrom    string
	ValidTo      string
}

// SetStatutoryProfile stores (and encrypts) the statutory profile of an employment.
func (s *Service) SetStatutoryProfile(ctx context.Context, input SetStatutoryProfileInput) (StatutoryProfileView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return StatutoryProfileView{}, err
	}
	if err := s.requireEmploymentScope(ctx, input.EmploymentID); err != nil {
		return StatutoryProfileView{}, err
	}
	regionCode := strings.TrimSpace(input.RegionCode)
	if regionCode == "" || len(regionCode) > 32 {
		return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "regionCode", Code: "INVALID_REGION", Message: "地区代码不能为空且不超过 32 个字符。"})
	}
	baseAmount := strings.TrimSpace(input.BaseAmount)
	if _, parseErr := centsFromDecimal(baseAmount); parseErr != nil {
		return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "baseAmount", Code: "INVALID_AMOUNT", Message: "缴费基数必须为合法金额。"})
	}
	housingBase := strings.TrimSpace(input.HousingBase)
	if housingBase == "" {
		housingBase = baseAmount
	}
	if _, parseErr := centsFromDecimal(housingBase); parseErr != nil {
		return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "housingFundBase", Code: "INVALID_AMOUNT", Message: "公积金基数必须为合法金额。"})
	}
	validFrom, err := parseDate(input.ValidFrom)
	if err != nil {
		return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "validFrom", Code: "INVALID_DATE", Message: "生效日期格式应为 YYYY-MM-DD。"})
	}
	var validTo *time.Time
	if strings.TrimSpace(input.ValidTo) != "" {
		parsed, parseErr := parseDate(input.ValidTo)
		if parseErr != nil {
			return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_DATE", Message: "失效日期格式应为 YYYY-MM-DD。"})
		}
		if !parsed.After(validFrom) {
			return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "validTo", Code: "INVALID_PERIOD", Message: "失效日期必须晚于生效日期。"})
		}
		validTo = &parsed
	}
	payload, marshalErr := json.Marshal(statutoryProfilePayload{BaseAmount: baseAmount, HousingBase: housingBase})
	if marshalErr != nil {
		return StatutoryProfileView{}, apperr.Internal
	}
	ciphertext, encryptErr := s.cipher.Encrypt(payload)
	if encryptErr != nil {
		return StatutoryProfileView{}, apperr.Internal
	}
	id, err := s.store.NewID()
	if err != nil {
		return StatutoryProfileView{}, apperr.Internal
	}
	record := EmployeeStatutoryProfile{
		TenantID: actor.TenantID, ID: id, EmploymentID: input.EmploymentID, RegionCode: regionCode,
		ProfileCiphertext: ciphertext, ValidFrom: validFrom, ValidTo: validTo,
		EncryptionKeyVersion: keyVersionLabel,
	}
	err = s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if createErr := s.store.CreateStatutoryProfile(tx, record); createErr != nil {
			return createErr
		}
		return s.recordAudit(ctx, tx, "payroll.statutory_profile.create", "employee_statutory_profile", id)
	})
	if err != nil {
		return StatutoryProfileView{}, apperr.From(err)
	}
	return s.statutoryProfileView(record), nil
}

// GetStatutoryProfile loads the profile effective on a date.
func (s *Service) GetStatutoryProfile(ctx context.Context, employmentID uint64, onDate string) (StatutoryProfileView, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return StatutoryProfileView{}, err
	}
	if err := s.requireEmploymentScope(ctx, employmentID); err != nil {
		return StatutoryProfileView{}, err
	}
	date, err := parseDate(onDate)
	if err != nil {
		return StatutoryProfileView{}, apperr.Validation(apperr.FieldError{Field: "onDate", Code: "INVALID_DATE", Message: "日期格式应为 YYYY-MM-DD。"})
	}
	record, err := s.store.StatutoryProfileOn(ctx, actor.TenantID, employmentID, date)
	if err != nil {
		return StatutoryProfileView{}, apperr.From(err)
	}
	return s.statutoryProfileView(record), nil
}

// CalculateContributionsInput asks for statutory contributions of a month.
type CalculateContributionsInput struct {
	EmploymentID uint64
	Year         int
	Month        int
}

// CalculateContributions computes the statutory contributions of one employment
// for a month using the effective regional rule and profile.
func (s *Service) CalculateContributions(ctx context.Context, input CalculateContributionsInput) (ContributionResult, error) {
	actor, err := s.actor(ctx)
	if err != nil {
		return ContributionResult{}, err
	}
	if err := s.requireEmploymentScope(ctx, input.EmploymentID); err != nil {
		return ContributionResult{}, err
	}
	if input.Year < 2000 || input.Year > 2100 || input.Month < 1 || input.Month > 12 {
		return ContributionResult{}, apperr.Validation(apperr.FieldError{Field: "month", Code: "INVALID_PERIOD", Message: "月份不合法。"})
	}
	monthStart := time.Date(input.Year, time.Month(input.Month), 1, 0, 0, 0, 0, time.UTC)
	profile, err := s.store.StatutoryProfileOn(ctx, actor.TenantID, input.EmploymentID, monthStart)
	if err != nil {
		return ContributionResult{}, apperr.From(err)
	}
	rule, err := s.store.EffectiveRegionalRule(ctx, actor.TenantID, profile.RegionCode, monthStart)
	if err != nil {
		return ContributionResult{}, apperr.From(err)
	}
	var parameters ContributionParameters
	if unmarshalErr := json.Unmarshal(rule.ParametersJSON, &parameters); unmarshalErr != nil {
		return ContributionResult{}, errors.New("contribution rule parameters are malformed")
	}
	payload, err := s.statutoryProfilePayloadOf(profile)
	if err != nil {
		return ContributionResult{}, apperr.From(err)
	}
	result, computeErr := computeContributions(parameters, payload)
	if computeErr != nil {
		return ContributionResult{}, apperr.From(computeErr)
	}
	result.EmploymentID = ids.Encode(ids.Employment, input.EmploymentID)
	result.RegionCode = profile.RegionCode
	result.RuleID = ids.Encode(ids.ContributionRule, rule.ID)
	result.Year = input.Year
	result.Month = input.Month
	return result, nil
}

// computeContributions applies a rule to a profile payload.
func computeContributions(parameters ContributionParameters, payload statutoryProfilePayload) (ContributionResult, error) {
	baseMin, err := centsFromDecimal(parameters.BaseMin)
	if err != nil {
		return ContributionResult{}, errors.New("rule base minimum is malformed")
	}
	baseMax, err := centsFromDecimal(parameters.BaseMax)
	if err != nil {
		return ContributionResult{}, errors.New("rule base maximum is malformed")
	}
	base, err := centsFromDecimal(payload.BaseAmount)
	if err != nil {
		return ContributionResult{}, errors.New("profile base amount is malformed")
	}
	housingBase, err := centsFromDecimal(payload.HousingBase)
	if err != nil {
		return ContributionResult{}, errors.New("profile housing base is malformed")
	}
	// Statutory bases are clamped into the region's declared range.
	clampedBase := clampCents(base, baseMin, baseMax)
	clampedHousing := clampCents(housingBase, baseMin, baseMax)
	items := []ContributionAmount{
		contributionItem("pension", clampedBase, parameters.Pension),
		contributionItem("medical", clampedBase, parameters.Medical),
		contributionItem("unemployment", clampedBase, parameters.Unemployment),
		contributionItem("housing_fund", clampedHousing, parameters.HousingFund),
	}
	var employeeTotal, employerTotal int64
	for _, item := range items {
		value, _ := centsFromDecimal(item.EmployeeAmount)
		employeeTotal += value
		value, _ = centsFromDecimal(item.EmployerAmount)
		employerTotal += value
	}
	return ContributionResult{
		Items:         items,
		EmployeeTotal: decimalFromCents(employeeTotal),
		EmployerTotal: decimalFromCents(employerTotal),
	}, nil
}

// contributionItem computes one contribution pair from a base and rates.
func contributionItem(code string, base int64, rate ContributionRate) ContributionAmount {
	employeeRate, employeeErr := rateFraction(rate.Employee)
	employerRate, employerErr := rateFraction(rate.Employer)
	if employeeErr != nil {
		employeeRate = 0
	}
	if employerErr != nil {
		employerRate = 0
	}
	return ContributionAmount{
		Item: code, Base: decimalFromCents(base),
		EmployeeAmount: decimalFromCents(int64(float64(base) * employeeRate)),
		EmployerAmount: decimalFromCents(int64(float64(base) * employerRate)),
	}
}

// rateFraction parses a decimal rate such as "0.08" or "0.005" into a fraction.
// Rates keep full precision, so they are parsed as floats rather than cents.
func rateFraction(value string) (float64, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, errors.New("empty rate")
	}
	fraction, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, err
	}
	return fraction, nil
}

// clampCents limits a value to the given range.
func clampCents(value, minimum, maximum int64) int64 {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

// validateContributionParameters checks a rule document.
func validateContributionParameters(parameters ContributionParameters) error {
	baseMin, err := centsFromDecimal(parameters.BaseMin)
	if err != nil || baseMin < 0 {
		return apperr.Validation(apperr.FieldError{Field: "baseMin", Code: "INVALID_AMOUNT", Message: "基数下限必须为合法非负金额。"})
	}
	baseMax, err := centsFromDecimal(parameters.BaseMax)
	if err != nil || baseMax <= baseMin {
		return apperr.Validation(apperr.FieldError{Field: "baseMax", Code: "INVALID_AMOUNT", Message: "基数上限必须大于下限。"})
	}
	for name, rate := range map[string]ContributionRate{
		"pension": parameters.Pension, "medical": parameters.Medical,
		"unemployment": parameters.Unemployment, "housingFund": parameters.HousingFund,
	} {
		for role, value := range map[string]string{"employee": rate.Employee, "employer": rate.Employer} {
			fraction, rateErr := rateFraction(value)
			if rateErr != nil || fraction < 0 || fraction > 1 {
				return apperr.Validation(apperr.FieldError{Field: name + "." + role, Code: "INVALID_RATE", Message: "缴费比例必须在 0 到 1 之间。"})
			}
		}
	}
	return nil
}

func regionalRuleView(record RegionalContributionRule) RegionalRuleView {
	view := RegionalRuleView{
		RuleID:     ids.Encode(ids.ContributionRule, record.ID),
		RegionCode: record.RegionCode, RuleCode: record.RuleCode,
		VersionNo: record.VersionNo, EffectiveFrom: record.EffectiveFrom.Format("2006-01-02"),
		Status: record.Status,
	}
	if unmarshalErr := json.Unmarshal(record.ParametersJSON, &view.Parameters); unmarshalErr != nil {
		view.Parameters = ContributionParameters{}
	}
	if record.EffectiveTo != nil {
		formatted := record.EffectiveTo.Format("2006-01-02")
		view.EffectiveTo = &formatted
	}
	return view
}

func (s *Service) statutoryProfileView(record EmployeeStatutoryProfile) StatutoryProfileView {
	view := StatutoryProfileView{
		ProfileID:    ids.Encode(ids.StatutoryProfile, record.ID),
		EmploymentID: ids.Encode(ids.Employment, record.EmploymentID),
		RegionCode:   record.RegionCode, ValidFrom: record.ValidFrom.Format("2006-01-02"),
	}
	if record.ValidTo != nil {
		formatted := record.ValidTo.Format("2006-01-02")
		view.ValidTo = &formatted
	}
	if payload, err := s.statutoryProfilePayloadOf(record); err == nil {
		view.BaseAmount = payload.BaseAmount
		view.HousingBase = payload.HousingBase
	}
	return view
}

// statutoryProfilePayloadOf decrypts the stored profile payload.
func (s *Service) statutoryProfilePayloadOf(record EmployeeStatutoryProfile) (statutoryProfilePayload, error) {
	plaintext, err := s.cipher.Decrypt(record.ProfileCiphertext)
	if err != nil {
		return statutoryProfilePayload{}, apperr.Internal
	}
	var payload statutoryProfilePayload
	if unmarshalErr := json.Unmarshal(plaintext, &payload); unmarshalErr != nil {
		return statutoryProfilePayload{}, apperr.Internal
	}
	return payload, nil
}

// Ensure the formatting helper stays referenced for future audit output.
var _ = fmt.Sprintf

// parseDate parses a YYYY-MM-DD value into a UTC date.
func parseDate(value string) (time.Time, error) {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

// keyVersionLabel is the encryption key version recorded on statutory profiles.
const keyVersionLabel = "v1"
