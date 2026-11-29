// Package documentparser runs binary document extraction in an isolated helper.
package documentparser

import "errors"

const (
	PDF            = "application/pdf"
	DOCX           = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	XLSX           = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	maxInputBytes  = 10 << 20
	maxOutputBytes = 1 << 20
	maxPartBytes   = 8 << 20
	maxPages       = 200
)

var (
	ErrInvalid     = errors.New("invalid or unsupported document content")
	ErrLimit       = errors.New("document parser resource limit exceeded")
	ErrUnavailable = errors.New("isolated document parser unavailable")
)

// Section is extracted text and an optional one-based PDF page number.
type Section struct {
	Text string
	Page uint16
}
