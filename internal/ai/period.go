package ai

import (
	"strings"
	"time"
)

// extractPeriod finds an RFC3339 "start/end" pair in the question, with or
// without surrounding brackets. Natural-language date parsing is intentionally
// out of scope for the deterministic planner.
func extractPeriod(query string) (string, string, bool) {
	for _, field := range strings.Fields(query) {
		candidate := strings.Trim(field, "[](){},，。；;")
		parts := strings.Split(candidate, "/")
		if len(parts) != 2 {
			continue
		}
		start, end := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if !isRFC3339(start) || !isRFC3339(end) {
			continue
		}
		return start, end, true
	}
	return "", "", false
}

func isRFC3339(value string) bool {
	_, err := time.Parse(time.RFC3339, value)
	return err == nil
}
