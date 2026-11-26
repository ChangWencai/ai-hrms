package idempotency

// Models returns the idempotency model for the embedded development schema.
func Models() []any {
	return []any{&Record{}}
}
