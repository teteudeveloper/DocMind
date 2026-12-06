package parsers

import (
	"context"
	"strings"

	"golang.org/x/net/html"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// HTML converts text/html to Markdown-like text: headings, list items, table cells and blocks.
type HTML struct{}

var _ ports.DocumentParser = HTML{}

func (HTML) MimeTypes() []string { return []string{domain.MimeHTML} }

var (
	htmlBlock = map[string]bool{"p": true, "div": true, "section": true, "article": true, "main": true,
		"header": true, "footer": true, "tr": true, "table": true, "pre": true}
	htmlSkip = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true, "head": true}
)

func headingLevel(tag string) int {
	if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
		return int(tag[1] - '0')
	}
	return 0
}

func (HTML) Parse(_ context.Context, raw domain.RawDocument) (domain.ParsedDocument, error) {
	source, err := decodeUTF8(raw)
	if err != nil {
		return domain.ParsedDocument{}, err
	}
	z := html.NewTokenizer(strings.NewReader(source))
	var (
		parts     []string
		title     strings.Builder
		hasTitle  bool
		skipDepth int
		inTitle   bool
	)
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if htmlSkip[tag] && tt == html.StartTagToken {
				skipDepth++
			}
			switch {
			case tag == "title":
				inTitle = tt == html.StartTagToken
			case headingLevel(tag) > 0:
				parts = append(parts, "\n\n"+strings.Repeat("#", headingLevel(tag))+" ")
			case tag == "li":
				parts = append(parts, "\n- ")
			case tag == "br":
				parts = append(parts, "\n")
			case tag == "td" || tag == "th":
				parts = append(parts, " | ")
			case htmlBlock[tag]:
				parts = append(parts, "\n\n")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if htmlSkip[tag] && skipDepth > 0 {
				skipDepth--
			}
			if tag == "title" {
				inTitle = false
			} else if headingLevel(tag) > 0 || htmlBlock[tag] {
				parts = append(parts, "\n\n")
			}
		case html.TextToken:
			data := string(z.Text()) // entities already decoded
			if inTitle {
				title.WriteString(strings.TrimSpace(data))
				hasTitle = true
				continue
			}
			if skipDepth > 0 {
				continue
			}
			if strings.TrimSpace(data) == "" {
				parts = append(parts, " ")
			} else {
				parts = append(parts, strings.Join(strings.Fields(data), " "))
			}
		}
	}
	text := strings.Join(parts, "")
	t := title.String()
	if !hasTitle || t == "" {
		t = firstHeading(text)
	}
	return domain.ParsedDocument{Text: text, Title: t}, nil
}
