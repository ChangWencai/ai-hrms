package documentparser

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestOfficeFilesFromDocumentTools(t *testing.T) {
	for _, tc := range []struct{ name, mime, want string }{
		{"policy.docx", DOCX, "Employees receive ten days."},
		{"policy.xlsx", XLSX, "Full-time\t10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.name)
			if err != nil {
				t.Fatal(err)
			}
			text, err := extractOffice(tc.mime, data)
			if err != nil || !strings.Contains(text, tc.want) || strings.Contains(text, "Internal only") {
				t.Fatalf("extract = %q, %v", text, err)
			}
		})
	}
}

func officeFixture(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const wordTypes = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`
const sheetTypes = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`

func TestOfficeExtractsDocumentAndVisibleWorkbookText(t *testing.T) {
	doc := officeFixture(t, map[string]string{"[Content_Types].xml": wordTypes, "word/document.xml": `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>年假</w:t><w:tab/><w:t>Annual leave</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>10 days</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`})
	got, err := extractOffice(DOCX, doc)
	if err != nil || strings.TrimSpace(got) != "年假\tAnnual leave\n10 days" {
		t.Fatalf("docx = %q, %v", got, err)
	}
	book := officeFixture(t, map[string]string{
		"[Content_Types].xml":        sheetTypes,
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Leave" r:id="rId1"/><sheet name="Hidden" state="hidden" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><r><t>Annual</t></r><r><t> leave</t></r></si></sst>`,
		"xl/worksheets/sheet2.xml":   `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row><c t="s"><v>0</v></c><c><f>WEBSERVICE("https://example.invalid")</f><v>10</v></c><c t="inlineStr"><is><t>days</t></is></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet1.xml":   `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row><c><v>SECRET</v></c></row></sheetData></worksheet>`,
	})
	got, err = extractOffice(XLSX, book)
	if err != nil || strings.TrimSpace(got) != "Leave\nAnnual leave\t10\tdays" {
		t.Fatalf("xlsx = %q, %v", got, err)
	}
}

func TestOfficeRejectsMalformedAndOversizedPackages(t *testing.T) {
	for _, tc := range []struct {
		name  string
		parts map[string]string
		want  error
	}{
		{"malformed XML", map[string]string{"[Content_Types].xml": wordTypes, "word/document.xml": "<unclosed>"}, ErrInvalid},
		{"wrong package type", map[string]string{"[Content_Types].xml": sheetTypes, "word/document.xml": "<anything/>"}, ErrInvalid},
		{"unsafe entry", map[string]string{"../escape": "content", "[Content_Types].xml": wordTypes}, ErrInvalid},
		{"macro", map[string]string{"word/vbaProject.bin": "macro", "[Content_Types].xml": wordTypes}, ErrInvalid},
		{"expanded limit", map[string]string{"[Content_Types].xml": wordTypes, "word/document.xml": strings.Repeat("x", maxPartBytes+1)}, ErrLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := extractOffice(DOCX, officeFixture(t, tc.parts)); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}
