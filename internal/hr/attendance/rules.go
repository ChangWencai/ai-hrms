package attendance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/apperr"
)

// PolicyRules is the validated rule document of one attendance policy version.
// P0 supports a fixed workday window with an optional unpaid break; shift
// scheduling and flexible hours are P1 scope.
type PolicyRules struct {
	Timezone   string `json:"timezone"`
	Workdays   []int  `json:"workdays"`
	WorkStart  string `json:"workStart"`
	WorkEnd    string `json:"workEnd"`
	BreakStart string `json:"breakStart,omitempty"`
	BreakEnd   string `json:"breakEnd,omitempty"`
}

// defaultPolicyRules is the built-in rule document provisioned for every tenant.
func defaultPolicyRules(timezone string) PolicyRules {
	if strings.TrimSpace(timezone) == "" {
		timezone = "Asia/Shanghai"
	}
	return PolicyRules{
		Timezone:   timezone,
		Workdays:   []int{1, 2, 3, 4, 5},
		WorkStart:  "09:00",
		WorkEnd:    "18:00",
		BreakStart: "12:00",
		BreakEnd:   "13:00",
	}
}

func parseClock(value string) (int, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, errors.New("clock value must be HH:MM")
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, errors.New("clock hour is invalid")
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, errors.New("clock minute is invalid")
	}
	return hour*60 + minute, nil
}

// Validate checks the rule document and normalizes defaults.
func (r *PolicyRules) Validate() error {
	if _, err := time.LoadLocation(strings.TrimSpace(r.Timezone)); err != nil {
		return errors.New("policy timezone is invalid")
	}
	if len(r.Workdays) == 0 {
		return errors.New("policy workdays are required")
	}
	seen := map[int]struct{}{}
	for _, weekday := range r.Workdays {
		if weekday < 0 || weekday > 6 {
			return errors.New("policy workday is out of range")
		}
		if _, duplicate := seen[weekday]; duplicate {
			return errors.New("policy workdays must be unique")
		}
		seen[weekday] = struct{}{}
	}
	start, err := parseClock(r.WorkStart)
	if err != nil {
		return err
	}
	end, err := parseClock(r.WorkEnd)
	if err != nil {
		return err
	}
	if end <= start {
		return errors.New("policy work end must be after work start")
	}
	if r.BreakStart != "" || r.BreakEnd != "" {
		breakStart, startErr := parseClock(r.BreakStart)
		breakEnd, endErr := parseClock(r.BreakEnd)
		if startErr != nil || endErr != nil {
			return errors.New("policy break window is invalid")
		}
		if breakEnd <= breakStart {
			return errors.New("policy break end must be after break start")
		}
		if breakStart < start || breakEnd > end {
			return errors.New("policy break window must stay inside the workday")
		}
	}
	return nil
}

// dailyWindow is one work date window in the policy timezone.
type dailyWindow struct {
	Date      time.Time
	Start     time.Time
	End       time.Time
	BreakFrom *time.Time
	BreakTo   *time.Time
}

// StandardDayMinutes is the paid minute capacity of one full workday.
func (r PolicyRules) StandardDayMinutes() int64 {
	start, _ := parseClock(r.WorkStart)
	end, _ := parseClock(r.WorkEnd)
	minutes := int64(end - start)
	if r.BreakStart != "" && r.BreakEnd != "" {
		breakStart, _ := parseClock(r.BreakStart)
		breakEnd, _ := parseClock(r.BreakEnd)
		minutes -= int64(breakEnd - breakStart)
	}
	if minutes < 0 {
		return 0
	}
	return minutes
}

// windows builds the work windows that intersect [from, to].
func (r PolicyRules) windows(from, to time.Time) ([]dailyWindow, error) {
	location, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return nil, errors.New("policy timezone is invalid")
	}
	workStart, err := parseClock(r.WorkStart)
	if err != nil {
		return nil, err
	}
	workEnd, err := parseClock(r.WorkEnd)
	if err != nil {
		return nil, err
	}
	var breakStart, breakEnd int
	hasBreak := r.BreakStart != "" && r.BreakEnd != ""
	if hasBreak {
		breakStart, err = parseClock(r.BreakStart)
		if err != nil {
			return nil, err
		}
		breakEnd, err = parseClock(r.BreakEnd)
		if err != nil {
			return nil, err
		}
	}
	workdaySet := map[time.Weekday]struct{}{}
	for _, weekday := range r.Workdays {
		workdaySet[time.Weekday(weekday)] = struct{}{}
	}

	localFrom := from.In(location)
	localTo := to.In(location)
	day := time.Date(localFrom.Year(), localFrom.Month(), localFrom.Day(), 0, 0, 0, 0, location)
	lastDay := time.Date(localTo.Year(), localTo.Month(), localTo.Day(), 0, 0, 0, 0, location)
	result := make([]dailyWindow, 0, 8)
	for !day.After(lastDay) {
		if _, ok := workdaySet[day.Weekday()]; ok {
			window := dailyWindow{
				Date:  day,
				Start: day.Add(time.Duration(workStart) * time.Minute),
				End:   day.Add(time.Duration(workEnd) * time.Minute),
			}
			if hasBreak {
				from := day.Add(time.Duration(breakStart) * time.Minute).UTC()
				to := day.Add(time.Duration(breakEnd) * time.Minute).UTC()
				window.BreakFrom = &from
				window.BreakTo = &to
			}
			result = append(result, window)
		}
		day = day.AddDate(0, 0, 1)
	}
	return result, nil
}

// SegmentPlan is the computed per-day split of one application.
type SegmentPlan struct {
	WorkDate time.Time
	StartsAt time.Time
	EndsAt   time.Time
	Minutes  int64
}

func overlapMinutes(startA, endA, startB, endB time.Time) int64 {
	start := startA
	if startB.After(start) {
		start = startB
	}
	end := endA
	if endB.Before(end) {
		end = endB
	}
	if !end.After(start) {
		return 0
	}
	return int64(end.Sub(start) / time.Minute)
}

// planSegments computes the minute split of a leave request against the rules.
// Time outside the workday window, weekends and the unpaid break are not
// counted; a request fully outside the work windows yields no segments.
func (r PolicyRules) planSegments(from, to time.Time) ([]SegmentPlan, error) {
	if !to.After(from) {
		return nil, apperr.Validation(apperr.FieldError{Field: "endAt", Code: "INVALID_PERIOD", Message: "结束时间必须晚于开始时间。"})
	}
	if to.Sub(from) > 366*24*time.Hour {
		return nil, apperr.Validation(apperr.FieldError{Field: "endAt", Code: "PERIOD_TOO_LONG", Message: "单次请假不能超过 366 天。"})
	}
	windows, err := r.windows(from, to)
	if err != nil {
		return nil, err
	}
	segments := make([]SegmentPlan, 0, len(windows))
	for _, window := range windows {
		minutes := overlapMinutes(from, to, window.Start, window.End)
		if minutes <= 0 {
			continue
		}
		if window.BreakFrom != nil && window.BreakTo != nil {
			minutes -= overlapMinutes(from, to, *window.BreakFrom, *window.BreakTo)
		}
		if minutes <= 0 {
			continue
		}
		segments = append(segments, SegmentPlan{
			WorkDate: window.Date,
			StartsAt: window.Start,
			EndsAt:   window.End,
			Minutes:  minutes,
		})
	}
	return segments, nil
}

// formatDays renders minutes as a two-decimal day count.
func formatDays(minutes, standardDayMinutes int64) string {
	if standardDayMinutes <= 0 {
		return "0.00"
	}
	return strconv.FormatFloat(float64(minutes)/float64(standardDayMinutes), 'f', 2, 64)
}

// policyVersionToken renders the opaque policy version token used by preview
// and submit staleness checks.
func policyVersionToken(versionID uint64) string {
	return "attv_" + strconv.FormatUint(versionID, 36)
}

// balanceVersionToken renders an opaque snapshot token over the affected
// accounts and the effective policy version.
func balanceVersionToken(accounts []LeaveAccount, policyVersionID uint64) string {
	sorted := make([]LeaveAccount, len(accounts))
	copy(sorted, accounts)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	hash := sha256.New()
	_, _ = fmt.Fprintf(hash, "p:%d", policyVersionID)
	for _, account := range sorted {
		_, _ = fmt.Fprintf(hash, "|a:%d:v:%d:g:%d:u:%d:r:%d", account.ID, account.BalanceVersion, account.GrantedMinutes, account.UsedMinutes, account.ReservedMinutes)
	}
	return "balv_" + hex.EncodeToString(hash.Sum(nil))[:24]
}
