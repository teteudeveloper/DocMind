package usecase

import (
	"regexp"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

var headingRE = regexp.MustCompile(`(?m)^(#{1,6}) +(.+)$`)

// NormalizeParsed normalizes page by page (keeping page offsets) and detects Markdown headings
// as sections. Offsets are code point indexes.
func NormalizeParsed(parsed domain.ParsedDocument, normalizer ports.TextNormalizer) domain.ParsedDocument {
	var text string
	var pageStarts []int
	if len(parsed.PageStarts) > 0 {
		runes := []rune(parsed.Text)
		bounds := append(append([]int{}, parsed.PageStarts...), len(runes))
		var parts []string
		offset := 0
		starts := make([]int, 0, len(parsed.PageStarts))
		for i := range parsed.PageStarts {
			page := normalizer.Normalize(substr(runes, bounds[i], bounds[i+1]))
			starts = append(starts, offset)
			if page != "" {
				parts = append(parts, page)
				offset += len([]rune(page)) + 2
			}
		}
		text = strings.Join(parts, "\n\n")
		last := max(len([]rune(text))-1, 0)
		for _, s := range starts {
			pageStarts = append(pageStarts, min(s, last))
		}
	} else {
		text = normalizer.Normalize(parsed.Text)
	}
	return domain.ParsedDocument{
		Text: text, Title: parsed.Title, PageStarts: pageStarts,
		Sections: detectSections(text), Metadata: parsed.Metadata,
	}
}

func detectSections(text string) []domain.Section {
	matches := headingRE.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return nil
	}
	// Convert byte offsets to code point offsets once.
	cp := byteToRuneIndex(text)
	total := len([]rune(text))
	sections := make([]domain.Section, len(matches))
	for i, m := range matches {
		end := total
		if i+1 < len(matches) {
			end = cp[matches[i+1][0]]
		}
		sections[i] = domain.Section{
			Title:       strings.TrimSpace(text[m[4]:m[5]]),
			StartOffset: cp[m[0]],
			EndOffset:   end,
			Level:       m[3] - m[2],
		}
	}
	return sections
}

// byteToRuneIndex maps every byte offset (and len) to its code point index.
func byteToRuneIndex(s string) []int {
	idx := make([]int, len(s)+1)
	r := -1
	for i := 0; i < len(s); i++ {
		if isRuneStart(s[i]) {
			r++
		}
		idx[i] = r
	}
	idx[len(s)] = r + 1
	return idx
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

func substr(runes []rune, start, end int) string {
	start, end = max(start, 0), min(end, len(runes))
	if start >= end {
		return ""
	}
	return string(runes[start:end])
}
