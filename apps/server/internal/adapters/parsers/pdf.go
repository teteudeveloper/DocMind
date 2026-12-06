package parsers

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// PDF extracts the text of each page. Pages join with a blank line and PageStarts holds the
// code point offset of each page.
type PDF struct{}

var _ ports.DocumentParser = PDF{}

func (PDF) MimeTypes() []string { return []string{domain.MimePDF} }

func (PDF) Parse(_ context.Context, raw domain.RawDocument) (doc domain.ParsedDocument, err error) {
	defer func() {
		if r := recover(); r != nil {
			doc, err = domain.ParsedDocument{}, domain.InvalidArgument("Could not read '%s': %v", raw.Filename, r)
		}
	}()
	pages, err := pdfPages(raw.Data)
	if err != nil {
		return domain.ParsedDocument{}, domain.InvalidArgument("Could not read '%s': %v", raw.Filename, err)
	}
	if len(pages) <= 1 {
		text := ""
		if len(pages) == 1 {
			text = pages[0]
		}
		return domain.ParsedDocument{Text: text}, nil
	}
	starts := make([]int, 0, len(pages))
	offset := 0
	for _, p := range pages {
		starts = append(starts, offset)
		offset += utf8.RuneCountInString(p) + 2
	}
	return domain.ParsedDocument{Text: strings.Join(pages, "\n\n"), PageStarts: starts}, nil
}

func pdfPages(data []byte) ([]string, error) {
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	n := r.NumPage()
	pages := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			pages = append(pages, "")
			continue
		}
		pages = append(pages, pageText(page))
	}
	return pages, nil
}

// pageText rebuilds lines from positioned text runs.
func pageText(page pdf.Page) string {
	rows, err := page.GetTextByRow()
	if err != nil || len(rows) == 0 {
		text, err := page.GetPlainText(nil)
		if err != nil {
			panic(fmt.Errorf("page text: %w", err))
		}
		return strings.TrimSpace(text)
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		var b strings.Builder
		var lastEnd float64
		for i, word := range row.Content {
			if i > 0 && word.X-lastEnd > word.FontSize*0.15 && !strings.HasSuffix(b.String(), " ") && !strings.HasPrefix(word.S, " ") {
				b.WriteByte(' ')
			}
			b.WriteString(word.S)
			lastEnd = word.X + word.W
		}
		if s := strings.TrimSpace(b.String()); s != "" {
			lines = append(lines, s)
		}
	}
	return strings.Join(lines, "\n")
}
