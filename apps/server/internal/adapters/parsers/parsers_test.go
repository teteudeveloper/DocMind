package parsers

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"docmind/server/internal/domain"
)

func parse(t *testing.T, p interface {
	Parse(context.Context, domain.RawDocument) (domain.ParsedDocument, error)
}, name string, data []byte) domain.ParsedDocument {
	t.Helper()
	doc, err := p.Parse(context.Background(), domain.RawDocument{Filename: name, Data: data})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return doc
}

func TestDefaultCoversEveryMime(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Default() {
		for _, m := range p.MimeTypes() {
			seen[m] = true
		}
	}
	for _, m := range []string{domain.MimeText, domain.MimeMarkdown, domain.MimeHTML, domain.MimeDOCX, domain.MimePDF} {
		if !seen[m] {
			t.Errorf("missing parser for %s", m)
		}
	}
}

func TestText(t *testing.T) {
	doc := parse(t, Text{}, "a.txt", []byte("olá mundo"))
	if doc.Text != "olá mundo" || doc.Title != "" {
		t.Fatalf("%+v", doc)
	}
	if _, err := (Text{}).Parse(context.Background(), domain.RawDocument{Data: []byte{0xff, 0xfe}}); err == nil {
		t.Fatal("invalid UTF-8 must fail")
	}
}

func TestMarkdownFrontMatter(t *testing.T) {
	doc := parse(t, Markdown{}, "a.md", []byte("---\ntitle: x\n---\n# Manual\n\nTexto."))
	if strings.Contains(doc.Text, "title: x") || doc.Title != "Manual" {
		t.Fatalf("%+v", doc)
	}
}

func TestHTML(t *testing.T) {
	src := `<html><head><title>Página</title><style>.x{}</style></head><body>
<h1>Seção  um</h1><p>Primeiro   parágrafo &amp; mais.</p><script>alert(1)</script>
<ul><li>item a</li><li>item b</li></ul><table><tr><td>c1</td><td>c2</td></tr></table></body></html>`
	doc := parse(t, HTML{}, "a.html", []byte(src))
	if doc.Title != "Página" {
		t.Fatalf("title %q", doc.Title)
	}
	for _, want := range []string{"# Seção um", "Primeiro parágrafo & mais.", "\n- item a", " | c1", " | c2"} {
		if !strings.Contains(doc.Text, want) {
			t.Errorf("missing %q in %q", want, doc.Text)
		}
	}
	for _, bad := range []string{"alert", ".x{}"} {
		if strings.Contains(doc.Text, bad) {
			t.Errorf("must skip %q", bad)
		}
	}
	doc = parse(t, HTML{}, "b.html", []byte("<h2>Só cabeçalho</h2><p>x</p>"))
	if doc.Title != "Só cabeçalho" {
		t.Fatalf("fallback title %q", doc.Title)
	}
}

func buildDocx(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	zw.Close()
	return buf.Bytes()
}

func TestDOCX(t *testing.T) {
	body := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Introdução</w:t></w:r></w:p>
<w:p><w:r><w:t xml:space="preserve">Primeiro </w:t></w:r><w:r><w:t>parágrafo.</w:t></w:r></w:p>
<w:p><w:pPr><w:pStyle w:val="Título2"/></w:pPr><w:r><w:t>Detalhes</w:t></w:r></w:p>
<w:p><w:pPr><w:outlineLvl w:val="2"/></w:pPr><w:r><w:t>Nível três</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>a</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>b</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>c</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>d</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><w:t>Fim.</w:t></w:r></w:p>
</w:body></w:document>`
	core := `<?xml version="1.0"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Manual Interno</dc:title></cp:coreProperties>`
	doc := parse(t, DOCX{}, "a.docx", buildDocx(t, map[string]string{"word/document.xml": body, "docProps/core.xml": core}))
	want := "# Introdução\n\nPrimeiro parágrafo.\n\n## Detalhes\n\n### Nível três\n\n| a | b |\n| c | d |\n\nFim."
	if doc.Text != want {
		t.Fatalf("text:\n%q\nwant:\n%q", doc.Text, want)
	}
	if doc.Title != "Manual Interno" || len(doc.PageStarts) != 0 {
		t.Fatalf("%+v", doc)
	}
	if _, err := (DOCX{}).Parse(context.Background(), domain.RawDocument{Filename: "x.docx", Data: []byte("PK\x03\x04junk")}); !domain.HasCode(err, domain.CodeInvalidArgument) {
		t.Fatalf("corrupt docx: %v", err)
	}
}

// buildPDF writes a minimal PDF with one Helvetica text line per page and a correct xref.
func buildPDF(pages []string) []byte {
	n := len(pages)
	// objects: 1 catalog, 2 pages, 3 font, then for each page: page obj, content obj.
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		3: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	kids := []string{}
	for i, text := range pages {
		pageID, contentID := 4+2*i, 5+2*i
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
		objs[pageID] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentID)
		stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
		objs[contentID] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)
	}
	objs[2] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)
	total := 3 + 2*n
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, total+1)
	for id := 1; id <= total; id++ {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, objs[id])
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", total+1)
	for id := 1; id <= total; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", total+1, xref)
	return buf.Bytes()
}

func TestPDFPages(t *testing.T) {
	doc := parse(t, PDF{}, "a.pdf", buildPDF([]string{"First page text", "Second page"}))
	if !strings.Contains(doc.Text, "First page text") || !strings.Contains(doc.Text, "Second page") {
		t.Fatalf("text %q", doc.Text)
	}
	if len(doc.PageStarts) != 2 || doc.PageStarts[0] != 0 {
		t.Fatalf("page starts %v", doc.PageStarts)
	}
	runes := []rune(doc.Text)
	if !strings.HasPrefix(string(runes[doc.PageStarts[1]:]), "Second page") {
		t.Fatalf("page 2 offset %d in %q", doc.PageStarts[1], doc.Text)
	}
	if utf8.RuneCountInString(doc.Text) != len(runes) {
		t.Fatal("unreachable")
	}
	one := parse(t, PDF{}, "b.pdf", buildPDF([]string{"Only"}))
	if len(one.PageStarts) != 0 || !strings.Contains(one.Text, "Only") {
		t.Fatalf("single page: %+v", one)
	}
}

func TestPDFCorrupt(t *testing.T) {
	_, err := (PDF{}).Parse(context.Background(), domain.RawDocument{Filename: "x.pdf", Data: []byte("%PDF-1.4 garbage")})
	if !domain.HasCode(err, domain.CodeInvalidArgument) {
		t.Fatalf("expected invalid argument, got %v", err)
	}
}
