package audit

// Models returns the audit model for the embedded development schema.
func Models() []any {
	return []any{&record{}}
}
