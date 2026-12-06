package parsers

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// DOCX extracts Word documents natively: paragraphs become lines, heading styles become
// Markdown headings and tables become " | " rows.
type DOCX struct{}

var _ ports.DocumentParser = DOCX{}

func (DOCX) MimeTypes() []string { return []string{domain.MimeDOCX} }

const maxDocxXML = 64 << 20 // guard against zip bombs

var headingStyle = regexp.MustCompile(`(?i)^(heading|titulo|título|ttulo)\s*(\d)$`)

func readZipFile(zr *zip.Reader, name string) ([]byte, bool, error) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, true, err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, maxDocxXML+1))
		if err != nil {
			return nil, true, err
		}
		if len(data) > maxDocxXML {
			return nil, true, domain.InvalidArgument("The DOCX file is too large to extract.")
		}
		return data, true, nil
	}
	return nil, false, nil
}

func (DOCX) Parse(_ context.Context, raw domain.RawDocument) (domain.ParsedDocument, error) {
	bad := func(err error) (domain.ParsedDocument, error) {
		if e, ok := domain.AsError(err); ok {
			return domain.ParsedDocument{}, e
		}
		return domain.ParsedDocument{}, domain.InvalidArgument("Could not read '%s': %v", raw.Filename, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw.Data), int64(len(raw.Data)))
	if err != nil {
		return bad(err)
	}
	body, ok, err := readZipFile(zr, "word/document.xml")
	if err != nil {
		return bad(err)
	}
	if !ok {
		return bad(io.ErrUnexpectedEOF)
	}
	text, err := docxText(body)
	if err != nil {
		return bad(err)
	}
	title := ""
	if core, ok, _ := readZipFile(zr, "docProps/core.xml"); ok {
		title = coreTitle(core)
	}
	if title == "" {
		title = firstHeading(text)
	}
	return domain.ParsedDocument{Text: text, Title: title}, nil
}

func attr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// docxText walks word/document.xml.
func docxText(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		out       []string
		para      strings.Builder
		level     int
		inText    bool
		tableRow  []string
		cell      strings.Builder
		cellDepth int // > 0 inside a table cell
		inPara    bool
	)
	flushPara := func() {
		line := para.String()
		para.Reset()
		if cellDepth > 0 {
			if cell.Len() > 0 && line != "" {
				cell.WriteByte(' ')
			}
			cell.WriteString(strings.TrimSpace(line))
			return
		}
		if strings.TrimSpace(line) == "" {
			out = append(out, "")
			return
		}
		if level > 0 {
			line = strings.Repeat("#", level) + " " + strings.TrimSpace(line)
		}
		out = append(out, line)
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inPara, level = true, 0
			case "pStyle":
				if m := headingStyle.FindStringSubmatch(strings.TrimSpace(attr(t, "val"))); m != nil {
					if n, _ := strconv.Atoi(m[2]); n >= 1 && n <= 6 {
						level = n
					}
				}
			case "outlineLvl":
				if n, err := strconv.Atoi(attr(t, "val")); err == nil && n >= 0 && n <= 5 && level == 0 {
					level = n + 1
				}
			case "t":
				inText = true
			case "tab":
				if inPara {
					para.WriteByte('\t')
				}
			case "br", "cr":
				if inPara {
					para.WriteByte('\n')
				}
			case "tr":
				tableRow = tableRow[:0]
			case "tc":
				cellDepth++
				cell.Reset()
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				flushPara()
				inPara = false
			case "tc":
				cellDepth--
				tableRow = append(tableRow, cell.String())
				cell.Reset()
			case "tr":
				out = append(out, "| "+strings.Join(tableRow, " | ")+" |")
			case "tbl":
				out = append(out, "")
			}
		case xml.CharData:
			if inText {
				para.Write(t)
			}
		}
	}
	// Paragraphs are separated by a blank line; rows of one table stay on consecutive lines.
	var b strings.Builder
	prevRow := false
	for _, line := range out {
		if line == "" {
			prevRow = false
			continue
		}
		row := strings.HasPrefix(line, "| ")
		if b.Len() > 0 {
			if row && prevRow {
				b.WriteString("\n")
			} else {
				b.WriteString("\n\n")
			}
		}
		b.WriteString(line)
		prevRow = row
	}
	return b.String(), nil
}

func coreTitle(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	in := false
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return strings.TrimSpace(b.String())
		}
		switch t := tok.(type) {
		case xml.StartElement:
			in = t.Name.Local == "title"
		case xml.EndElement:
			if t.Name.Local == "title" {
				return strings.TrimSpace(b.String())
			}
		case xml.CharData:
			if in {
				b.Write(t)
			}
		}
	}
}
