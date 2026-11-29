package documentparser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// textPDF creates a valid PDF with real page objects, a font, streams and an
// xref. It includes a blank page to check page numbers survive text extraction.
func textPDF(pages int) []byte {
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
	kids := strings.Builder{}
	for i := 0; i < pages; i++ {
		page := len(objects) + 1
		fmt.Fprintf(&kids, "%d 0 R ", page)
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", page+1))
		content := ""
		if i != 1 {
			content = fmt.Sprintf("BT /F1 15 Tf 70 740 Td (Annual leave page %d) Tj ET\n", i+1)
		}
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", pages, kids.String())
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, obj := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return b.Bytes()
}

func TestPDFWorkerRealDocument(t *testing.T) {
	tool := os.Getenv("HR_TEST_PDFTOTEXT")
	if tool == "" {
		var err error
		tool, err = exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("pdftotext is not installed")
		}
	}
	var output bytes.Buffer
	if code := RunWorker(PDF, bytes.NewReader(textPDF(3)), &output, tool); code != 0 {
		t.Fatalf("worker exited %d", code)
	}
	var sections []Section
	if err := json.Unmarshal(output.Bytes(), &sections); err != nil || len(sections) != 2 || sections[0].Page != 1 || sections[1].Page != 3 || !strings.Contains(sections[1].Text, "Annual leave page 3") {
		t.Fatalf("sections = %+v, %v", sections, err)
	}
	if _, err := extractPDF(textPDF(201), tool); !errors.Is(err, ErrLimit) {
		t.Fatalf("large PDF error = %v", err)
	}
	if _, err := extractPDF([]byte("%PDF-1.4\nwrong"), tool); !errors.Is(err, ErrInvalid) {
		t.Fatalf("malformed PDF error = %v", err)
	}
}

func TestLauncherDiscardsPartialOutputAndEnforcesLimit(t *testing.T) {
	for _, tc := range []struct {
		args string
		want error
	}{
		{`printf '[{"Text":"partial"}]'; exit 20`, ErrInvalid},
		{`head -c 8000000 /dev/zero`, ErrLimit},
		{`printf '[{"Text":"partial"}]'; exit 22`, ErrUnavailable},
	} {
		sections, err := run(context.Background(), nil, exec.CommandContext, "/bin/sh", "-c", tc.args)
		if len(sections) != 0 || !errors.Is(err, tc.want) {
			t.Fatalf("sections = %+v, error = %v, want %v", sections, err, tc.want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := run(ctx, nil, exec.CommandContext, "/bin/sh", "-c", "exit 0"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled = %v", err)
	}
}

func TestPackagedSandbox(t *testing.T) {
	if os.Getenv("HR_TEST_PARSER_SANDBOX") != "1" {
		t.Skip("requires the packaged Linux runtime with namespaces")
	}
	sections, err := Parse(context.Background(), PDF, textPDF(3))
	if err != nil || len(sections) != 2 || sections[1].Page != 3 {
		t.Fatalf("sandbox PDF = %+v, %v", sections, err)
	}
	office := officeFixture(t, map[string]string{"[Content_Types].xml": wordTypes, "word/document.xml": `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Annual leave policy</w:t></w:r></w:p></w:body></w:document>`})
	sections, err = Parse(context.Background(), DOCX, office)
	if err != nil || len(sections) != 1 || !strings.Contains(sections[0].Text, "Annual leave policy") {
		t.Fatalf("sandbox DOCX = %+v, %v", sections, err)
	}
}
