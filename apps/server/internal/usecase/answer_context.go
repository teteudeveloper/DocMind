package usecase

import (
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// AssembleContext removes near-duplicates and keeps the best chunks inside the token budget.
// A chunk is a near-duplicate when it overlaps more than 50% of an already selected chunk of the
// same document version.
func AssembleContext(candidates []domain.ScoredChunk, maxTokens int) []domain.ScoredChunk {
	sorted := slices.Clone(candidates)
	slices.SortStableFunc(sorted, func(a, b domain.ScoredChunk) int {
		if a.Rank != b.Rank {
			return a.Rank - b.Rank
		}
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		return 0
	})
	var selected []domain.ScoredChunk
	used := 0
	for _, item := range sorted {
		c := item.Chunk
		duplicate := false
		for _, other := range selected {
			o := other.Chunk
			if o.DocumentVersionID != c.DocumentVersionID {
				continue
			}
			overlap := min(o.EndOffset, c.EndOffset) - max(o.StartOffset, c.StartOffset)
			shorter := min(o.EndOffset-o.StartOffset, c.EndOffset-c.StartOffset)
			if shorter > 0 && float64(overlap)/float64(shorter) > 0.5 {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		if used+c.TokenCount > maxTokens && len(selected) > 0 {
			break
		}
		selected = append(selected, item)
		used += c.TokenCount
	}
	return selected
}

// FormatSources renders the context as numbered <source> blocks.
func FormatSources(context []domain.ScoredChunk) string {
	parts := make([]string, len(context))
	for i, item := range context {
		c := item.Chunk
		page := ""
		if c.Page != nil {
			page = fmt.Sprintf(` page="%d"`, *c.Page)
		}
		parts[i] = fmt.Sprintf("<source id=\"%d\" document=\"%s\"%s>\n%s\n</source>", i+1, html.EscapeString(c.DocumentTitle), page, c.Text)
	}
	return strings.Join(parts, "\n\n")
}

// ValidatedAnswer is the answer after the citation check.
type ValidatedAnswer struct {
	Text           string
	Citations      []domain.Citation
	Grounded       bool
	RemovedIndexes []int
}

// ValidateAnswer drops unknown citation indexes and decides whether the answer is grounded.
func ValidateAnswer(text string, context []domain.ScoredChunk, tpl ports.PromptTemplate, requireCitations bool) ValidatedAnswer {
	var removed []int
	kept := citationRE.ReplaceAllStringFunc(text, func(m string) string {
		n, _ := strconv.Atoi(m[1 : len(m)-1])
		if n >= 1 && n <= len(context) {
			return m
		}
		removed = append(removed, n)
		return ""
	})
	cleaned := strings.TrimSpace(spacesRE.ReplaceAllString(kept, " "))
	var order []int
	for _, m := range citationRE.FindAllStringSubmatch(cleaned, -1) {
		n, _ := strconv.Atoi(m[1])
		if !slices.Contains(order, n) {
			order = append(order, n)
		}
	}
	citations := make([]domain.Citation, 0, len(order))
	for _, i := range order {
		c := context[i-1].Chunk
		citations = append(citations, domain.Citation{
			Index: i, DocumentID: c.DocumentID, ChunkID: c.ID, DocumentTitle: c.DocumentTitle,
			Page: c.Page, StartOffset: c.StartOffset, EndOffset: c.EndOffset,
		})
	}
	notFound := strings.ToLower(strings.TrimRight(tpl.NotFoundAnswer, "."))
	saysNotFound := strings.Contains(strings.ToLower(cleaned), notFound)
	if len(citations) == 0 && (saysNotFound || requireCitations) {
		return ValidatedAnswer{Text: tpl.NotFoundAnswer, Grounded: false, RemovedIndexes: removed}
	}
	return ValidatedAnswer{Text: cleaned, Citations: citations, Grounded: len(citations) > 0, RemovedIndexes: removed}
}

// RenderUser fills {sources} and {question} in the user template.
func RenderUser(tpl ports.PromptTemplate, sources, question string) string {
	return strings.NewReplacer("{sources}", sources, "{question}", question).Replace(tpl.User)
}
