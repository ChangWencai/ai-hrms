package service

import "testing"

func TestConsumesEvents(t *testing.T) {
	cases := []struct {
		role   string
		worker bool
		want   bool
	}{
		{"", false, true}, // default role: API consumes
		{"", true, false}, // default role: worker does not, unless configured
		{"api", false, true},
		{"api", true, false},
		{"worker", false, false},
		{"worker", true, true},
		{"both", false, true},
		{"both", true, true},
	}
	for _, testCase := range cases {
		if got := consumesEvents(testCase.role, testCase.worker); got != testCase.want {
			t.Fatalf("consumesEvents(%q, %v) = %v, want %v", testCase.role, testCase.worker, got, testCase.want)
		}
	}
}
