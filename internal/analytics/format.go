package analytics

import (
	"strconv"
)

func formatCount(value int) string {
	return strconv.Itoa(value)
}

func formatUint(value uint64) string {
	return strconv.FormatUint(value, 10)
}

// formatMinutesAsDays converts minutes with a two-decimal day value.
func formatMinutesAsDays(minutes int64) string {
	const standardDayMinutes = 480
	return strconv.FormatFloat(float64(minutes)/float64(standardDayMinutes), 'f', 2, 64)
}
