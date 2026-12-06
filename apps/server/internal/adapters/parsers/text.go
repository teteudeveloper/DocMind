// Package parsers holds the DocumentParser adapters: plain text, Markdown, HTML, DOCX and PDF.
package parsers

import (
	"context"
	"strings"
	"unicode/utf8"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// Default returns every built-in parser.
func Default() []ports.DocumentParser {
	return []ports.DocumentParser{Text{}, Markdown{}, HTML{}, DOCX{}, PDF{}}
}

func decodeUTF8(raw domain.RawDocument) (string, error) {
	if !utf8.Valid(raw.Data) {
		return "", domain.InvalidArgument("Text files must use UTF-8.")
	}
	return strings.TrimPrefix(string(raw.Data), "\ufeff"), nil
}

func firstHeading(text string) string {
	for _, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "#") {
			return strings.TrimSpace(strings.TrimLeft(s, "#"))
		}
	}
	return ""
}

// Text parses text/plain.
type Text struct{}

var _ ports.DocumentParser = Text{}

func (Text) MimeTypes() []string { return []string{domain.MimeText} }

func (Text) Parse(_ context.Context, raw domain.RawDocument) (domain.ParsedDocument, error) {
	text, err := decodeUTF8(raw)
	if err != nil {
		return domain.ParsedDocument{}, err
	}
	return domain.ParsedDocument{Text: text}, nil
}

// Markdown parses text/markdown. It drops YAML front matter; the title is the first heading.
type Markdown struct{}

var _ ports.DocumentParser = Markdown{}

func (Markdown) MimeTypes() []string { return []string{domain.MimeMarkdown} }

func (Markdown) Parse(_ context.Context, raw domain.RawDocument) (domain.ParsedDocument, error) {
	text, err := decodeUTF8(raw)
	if err != nil {
		return domain.ParsedDocument{}, err
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end != -1 {
			text = text[4+end+4:]
		}
	}
	return domain.ParsedDocument{Text: text, Title: firstHeading(text)}, nil
}
