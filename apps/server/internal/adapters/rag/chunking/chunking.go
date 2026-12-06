// Package chunking adapts the text engine to the TextNormalizer and Chunker ports.
package chunking

import (
	"docmind/server/internal/domain"
	"docmind/server/internal/engine"
	"docmind/server/internal/ports"
)

// Normalizer cleans text with engine.NormalizeText.
type Normalizer struct{ Dehyphenate bool }

// NewNormalizer returns a normalizer that joins words hyphenated across lines.
func NewNormalizer() Normalizer { return Normalizer{Dehyphenate: true} }

func (n Normalizer) Normalize(text string) string { return engine.NormalizeText(text, n.Dehyphenate) }

// Chunker splits documents with engine.SplitText.
type Chunker struct{}

func (Chunker) Name() string { return "engine" }

func (Chunker) Split(doc domain.ParsedDocument, p ports.ChunkingParams) ([]domain.ChunkDraft, error) {
	spans, err := engine.SplitText(doc.Text, p.Strategy, p.MaxTokens, p.OverlapTokens)
	if err != nil {
		return nil, err
	}
	runes := []rune(doc.Text)
	drafts := make([]domain.ChunkDraft, len(spans))
	for i, s := range spans {
		drafts[i] = domain.ChunkDraft{
			Ordinal: i, Text: engine.Substring(runes, s.Start, s.End), TokenCount: s.Tokens,
			StartOffset: s.Start, EndOffset: s.End,
			Page: doc.PageAt(s.Start), Section: doc.SectionAt(s.Start), Metadata: map[string]any{},
		}
	}
	return drafts, nil
}

var (
	_ ports.TextNormalizer = Normalizer{}
	_ ports.Chunker        = Chunker{}
)
