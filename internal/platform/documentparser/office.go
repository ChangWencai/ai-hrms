package documentparser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"io/fs"
	"path"
	"strconv"
	"strings"
)

const (
	wordNS       = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	sheetNS      = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relNS        = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	typesNS      = "http://schemas.openxmlformats.org/package/2006/content-types"
	packageRelNS = "http://schemas.openxmlformats.org/package/2006/relationships"
)

type officePackage map[string]*zip.File

func extractOffice(mime string, data []byte) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", ErrInvalid
	}
	if len(archive.File) > 1024 {
		return "", ErrLimit
	}
	p := officePackage{}
	var total uint64
	for _, entry := range archive.File {
		name := entry.Name
		clean := strings.TrimSuffix(name, "/")
		lower := strings.ToLower(clean)
		if clean == "." || clean == ".." || clean == "" || path.Clean(clean) != clean || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.ContainsAny(clean, "\\:\x00") || p[lower] != nil || entry.Flags&1 != 0 || strings.HasSuffix(lower, "vbaproject.bin") || entry.Mode()&(fs.ModeType&^fs.ModeDir) != 0 {
			return "", ErrInvalid
		}
		size := entry.UncompressedSize64
		if size > maxPartBytes || total+size > 32<<20 {
			return "", ErrLimit
		}
		total += size
		p[lower] = entry
	}
	rootPart, mainType := "/word/document.xml", DOCX
	if mime == XLSX {
		rootPart, mainType = "/xl/workbook.xml", XLSX
	}
	matched := false
	err = p.scan("[Content_Types].xml", xml.Name{Space: typesNS, Local: "Types"}, func(tokens []xml.Name, token xml.Token) error {
		if e, ok := token.(xml.StartElement); ok {
			value := strings.ToLower(attr(e, "", "ContentType"))
			if strings.Contains(value, "macroenabled") || strings.Contains(value, "vbaproject") {
				return ErrInvalid
			}
			if e.Name == (xml.Name{Space: typesNS, Local: "Override"}) && attr(e, "", "PartName") == rootPart && value == mainType+".main+xml" {
				matched = true
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if !matched {
		return "", ErrInvalid
	}
	if mime == DOCX {
		return extractWord(p)
	}
	return extractSpreadsheet(p)
}

func attr(e xml.StartElement, ns, name string) string {
	for _, a := range e.Attr {
		if a.Name.Space == ns && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// scan streams a single XML part without resolving external entities or URLs.
// Limiting both the actual reader and archive headers bounds invalid ZIP input.
func (p officePackage) scan(name string, root xml.Name, visit func([]xml.Name, xml.Token) error) error {
	entry := p[strings.ToLower(name)]
	if entry == nil {
		return ErrInvalid
	}
	r, err := entry.Open()
	if err != nil {
		return ErrInvalid
	}
	defer func() { _ = r.Close() }()
	part := &io.LimitedReader{R: r, N: maxPartBytes + 1}
	dec := xml.NewDecoder(part)
	stack := make([]xml.Name, 0, 24)
	seen := false
	for {
		tok, err := dec.Token()
		if part.N == 0 {
			return ErrLimit
		}
		if err == io.EOF {
			if seen && len(stack) == 0 {
				return nil
			}
			return ErrInvalid
		}
		if err != nil {
			return ErrInvalid
		}
		switch e := tok.(type) {
		case xml.Directive:
			return ErrInvalid // DOCTYPE and entity declarations are never needed.
		case xml.StartElement:
			if len(stack) == 0 {
				if seen || e.Name != root {
					return ErrInvalid
				}
				seen = true
			}
			if len(stack) >= 64 {
				return ErrLimit
			}
			stack = append(stack, e.Name)
		case xml.CharData:
			if len(stack) == 0 && strings.TrimSpace(string(e)) != "" {
				return ErrInvalid
			}
		}
		if err := visit(stack, tok); err != nil {
			return err
		}
		if _, ok := tok.(xml.EndElement); ok {
			stack = stack[:len(stack)-1]
		}
	}
}

type limitedText struct{ strings.Builder }

func (b *limitedText) add(s string) error {
	if len(s) > maxOutputBytes-b.Len() {
		return ErrLimit
	}
	b.WriteString(s)
	return nil
}

func extractWord(p officePackage) (string, error) {
	var out limitedText
	err := p.scan("word/document.xml", xml.Name{Space: wordNS, Local: "document"}, func(stack []xml.Name, tok xml.Token) error {
		if len(stack) < 3 || stack[1] != (xml.Name{Space: wordNS, Local: "body"}) {
			return nil
		}
		last := stack[len(stack)-1]
		if last.Space != wordNS {
			return nil
		}
		switch x := tok.(type) {
		case xml.CharData:
			if last.Local == "t" {
				return out.add(string(x))
			}
		case xml.StartElement:
			if last.Local == "tab" {
				return out.add("\t")
			}
			if last.Local == "br" || last.Local == "cr" {
				return out.add("\n")
			}
		case xml.EndElement:
			if last.Local == "p" {
				return out.add("\n")
			}
		}
		return nil
	})
	return out.String(), err
}

func extractSpreadsheet(p officePackage) (string, error) {
	var sheets []struct{ name, id string }
	err := p.scan("xl/workbook.xml", xml.Name{Space: sheetNS, Local: "workbook"}, func(stack []xml.Name, tok xml.Token) error {
		if e, ok := tok.(xml.StartElement); ok && len(stack) == 3 && stack[1] == (xml.Name{Space: sheetNS, Local: "sheets"}) && e.Name == (xml.Name{Space: sheetNS, Local: "sheet"}) && (attr(e, "", "state") == "" || attr(e, "", "state") == "visible") {
			if len(sheets) >= 64 {
				return ErrLimit
			}
			sheets = append(sheets, struct{ name, id string }{attr(e, "", "name"), attr(e, relNS, "id")})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	targets := map[string]string{}
	err = p.scan("xl/_rels/workbook.xml.rels", xml.Name{Space: packageRelNS, Local: "Relationships"}, func(stack []xml.Name, tok xml.Token) error {
		e, ok := tok.(xml.StartElement)
		if !ok || len(stack) != 2 || e.Name != (xml.Name{Space: packageRelNS, Local: "Relationship"}) || attr(e, "", "Type") != relNS+"/worksheet" || strings.EqualFold(attr(e, "", "TargetMode"), "External") {
			return nil
		}
		id, target := attr(e, "", "Id"), attr(e, "", "Target")
		if strings.HasPrefix(target, "/") {
			target = strings.TrimPrefix(target, "/")
		} else {
			target = "xl/" + target
		}
		if id == "" || targets[id] != "" || path.Clean(target) != target || !strings.HasPrefix(target, "xl/") || !strings.HasSuffix(target, ".xml") || strings.ContainsAny(target, "\\:%?#") {
			return ErrInvalid
		}
		targets[id] = target
		return nil
	})
	if err != nil {
		return "", err
	}
	var shared []string
	if p["xl/sharedstrings.xml"] != nil {
		var text limitedText
		total := 0
		err = p.scan("xl/sharedStrings.xml", xml.Name{Space: sheetNS, Local: "sst"}, func(stack []xml.Name, tok xml.Token) error {
			if len(stack) < 2 || stack[1] != (xml.Name{Space: sheetNS, Local: "si"}) {
				return nil
			}
			if x, ok := tok.(xml.CharData); ok && spreadsheetText(stack, 1) {
				return text.add(string(x))
			}
			if _, ok := tok.(xml.EndElement); ok && len(stack) == 2 {
				total += text.Len()
				if total > 2*maxOutputBytes || len(shared) >= 50000 {
					return ErrLimit
				}
				shared = append(shared, text.String())
				text.Reset()
			}
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	var out limitedText
	for _, sheet := range sheets {
		target := targets[sheet.id]
		if target == "" {
			return "", ErrInvalid
		}
		var body limitedText
		if err := readWorksheet(p, target, shared, &body); err != nil {
			return "", err
		}
		if strings.TrimSpace(body.String()) == "" {
			continue
		}
		if err := out.add(sheet.name + "\n"); err != nil {
			return "", err
		}
		if err := out.add(body.String()); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func spreadsheetText(stack []xml.Name, parent int) bool {
	n := len(stack)
	t := xml.Name{Space: sheetNS, Local: "t"}
	r := xml.Name{Space: sheetNS, Local: "r"}
	return (n == parent+2 && stack[n-1] == t) || (n == parent+3 && stack[n-2] == r && stack[n-1] == t)
}

func readWorksheet(p officePackage, name string, shared []string, out *limitedText) error {
	var cell limitedText
	var kind string
	var first bool
	return p.scan(name, xml.Name{Space: sheetNS, Local: "worksheet"}, func(stack []xml.Name, tok xml.Token) error {
		n := len(stack)
		if n < 3 || stack[1] != (xml.Name{Space: sheetNS, Local: "sheetData"}) || stack[2] != (xml.Name{Space: sheetNS, Local: "row"}) {
			return nil
		}
		if n == 3 {
			switch tok.(type) {
			case xml.StartElement:
				first = true
			case xml.EndElement:
				if !first {
					return out.add("\n")
				}
			}
			return nil
		}
		if stack[3] != (xml.Name{Space: sheetNS, Local: "c"}) {
			return nil
		}
		switch x := tok.(type) {
		case xml.StartElement:
			if n == 4 {
				kind = attr(x, "", "t")
				cell.Reset()
			}
		case xml.CharData:
			if (n == 5 && stack[4] == (xml.Name{Space: sheetNS, Local: "v"}) && kind != "inlineStr") || (kind == "inlineStr" && stack[4] == (xml.Name{Space: sheetNS, Local: "is"}) && spreadsheetText(stack, 4)) {
				return cell.add(string(x))
			}
		case xml.EndElement:
			if n != 4 || kind == "e" {
				return nil
			}
			value := cell.String()
			if kind == "s" && value != "" {
				index, err := strconv.Atoi(strings.TrimSpace(value))
				if err != nil || index < 0 || index >= len(shared) {
					return ErrInvalid
				}
				value = shared[index]
			}
			if strings.TrimSpace(value) == "" {
				return nil
			}
			if !first {
				if err := out.add("\t"); err != nil {
					return err
				}
			}
			first = false
			return out.add(value)
		}
		return nil
	})
}
