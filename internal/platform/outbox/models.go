package outbox

// Models returns the outbox model for the embedded development schema.
func Models() []any {
	return []any{&Event{}}
}
