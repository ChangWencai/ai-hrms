package attendance

import (
	"errors"
	"testing"
)

// TestIsDuplicateKeyError covers the detection used by the number-allocation
// retries. Correction numbers and monthly source versions derive from
// MAX(...)+1, so a concurrent writer must be recognised and retried instead of
// failing the request.
func TestRetryableWriteDetection(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"mysql duplicate", errors.New("Error 1062 (23000): Duplicate entry '1-2' for key 'uq_attendance_daily_result'"), true},
		{"sqlite unique", errors.New("UNIQUE constraint failed: attendance_daily_results.correction_no"), true},
		{"duplicate key wording", errors.New("duplicate key value violates unique constraint"), true},
		{"mysql deadlock", errors.New("Error 1213 (40001): Deadlock found when trying to get lock; try restarting transaction"), true},
		{"lock wait timeout", errors.New("Error 1205 (HY000): Lock wait timeout exceeded; try restarting transaction"), true},
		{"sqlite busy", errors.New("database is locked (5) (SQLITE_BUSY)"), true},
		{"unrelated", errors.New("could not read correction number"), false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := isRetryableWriteError(testCase.err); got != testCase.want {
				t.Fatalf("isRetryableWriteError(%v) = %v, want %v", testCase.err, got, testCase.want)
			}
		})
	}
}
