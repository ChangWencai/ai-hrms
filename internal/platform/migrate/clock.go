package migrate

import "time"

// nowString returns the audit timestamp used for applied records.
func nowString() string { return time.Now().UTC().Format(time.RFC3339) }
