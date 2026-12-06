package ports

import (
	"context"

	"docmind/server/internal/domain"
)

// DocumentParser extracts text from one or more MIME types.
type DocumentParser interface {
	MimeTypes() []string
	Parse(ctx context.Context, raw domain.RawDocument) (domain.ParsedDocument, error)
}

// TextNormalizer cleans extracted text before chunking.
type TextNormalizer interface {
	Normalize(text string) string
}

type ChunkingParams struct {
	Strategy      string
	MaxTokens     int
	OverlapTokens int
}

// Chunker splits a normalized document into chunk drafts.
type Chunker interface {
	Name() string
	Split(doc domain.ParsedDocument, params ChunkingParams) ([]domain.ChunkDraft, error)
}

// EmbeddingProvider turns texts into vectors of a fixed dimension.
type EmbeddingProvider interface {
	Provider() string
	Model() string
	Dimension() int
	MaxBatchSize() int
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
}
