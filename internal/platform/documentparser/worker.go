package documentparser

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"unicode/utf8"
)

// RunWorker is the private pipe protocol used by the packaged parser helper.
// It must run inside the launcher; it is not an in-process parser fallback.
func RunWorker(mime string, input io.Reader, output io.Writer, pdfTool string) int {
	data, err := io.ReadAll(io.LimitReader(input, maxInputBytes+1))
	if err != nil || len(data) == 0 {
		return 20
	}
	if len(data) > maxInputBytes {
		return 21
	}
	var sections []Section
	switch mime {
	case PDF:
		sections, err = extractPDF(data, pdfTool)
	case DOCX, XLSX:
		var text string
		text, err = extractOffice(mime, data)
		sections = []Section{{Text: text}}
	default:
		return 20
	}
	switch {
	case errors.Is(err, ErrLimit):
		return 21
	case errors.Is(err, ErrUnavailable):
		return 22
	case err != nil:
		return 20
	}
	if err := json.NewEncoder(output).Encode(sections); err != nil {
		return 22
	}
	return 0
}

func extractPDF(data []byte, tool string) ([]Section, error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, ErrInvalid
	}
	cmd := exec.Command(tool, "-q", "-enc", "UTF-8", "-f", "1", "-l", "201", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	var stdout cappedBuffer
	stdout.limit = maxOutputBytes
	cmd.Stdout = &stdout
	err := cmd.Run()
	if stdout.exceeded {
		return nil, ErrLimit
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 126 {
			return nil, ErrInvalid
		}
		return nil, ErrUnavailable
	}
	if !utf8.Valid(stdout.Bytes()) {
		return nil, ErrInvalid
	}
	text := strings.TrimSuffix(stdout.String(), "\f")
	pages := strings.Split(text, "\f")
	if len(pages) > maxPages {
		return nil, ErrLimit
	}
	sections := make([]Section, 0, len(pages))
	for i, page := range pages {
		if strings.TrimSpace(page) != "" {
			sections = append(sections, Section{Text: page, Page: uint16(i + 1)})
		}
	}
	return sections, nil
}

type cappedBuffer struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		b.exceeded = true
		return 0, ErrLimit
	}
	return b.buffer.Write(p)
}

func (b *cappedBuffer) Bytes() []byte  { return b.buffer.Bytes() }
func (b *cappedBuffer) String() string { return b.buffer.String() }
