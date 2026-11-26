package attendance

import (
	"fmt"
)

// ledgerKey builds the stable idempotency key of one balance movement.
func ledgerKey(action string, refID uint64) string {
	return fmt.Sprintf("leave:%s:%d", action, refID)
}
