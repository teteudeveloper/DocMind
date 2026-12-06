package ports

import (
	"context"

	"docmind/server/internal/domain"
)

// NamedResults is the ranked output of one retriever. Order matters: ties go to earlier lists.
type NamedResults struct {
	Retriever string
	Results   []domain.ScoredChunk
}

// FusionStrategy combines the ranked lists of several retrievers.
type FusionStrategy interface {
	Name() string
	Fuse(results []NamedResults, topK int) ([]domain.ScoredChunk, error)
}

// Reranker reorders candidates by relevance to the query.
type Reranker interface {
	Name() string
	Rerank(ctx context.Context, query string, candidates []domain.ScoredChunk, topN int) ([]domain.ScoredChunk, error)
}

// LLMProvider generates text from chat messages.
type LLMProvider interface {
	Name() string
	Generate(ctx context.Context, messages []domain.Message, params domain.GenerationParams) (domain.Generation, error)
	// Stream calls emit for each delta. A non-nil error from emit stops the stream.
	Stream(ctx context.Context, messages []domain.Message, params domain.GenerationParams, emit func(domain.GenerationDelta) error) error
}

// PromptTemplate is a versioned prompt.
type PromptTemplate struct {
	Name           string
	Version        string
	Language       string
	System         string
	User           string // contains {sources} and {question}
	NotFoundAnswer string
}

// PromptRegistry returns prompt templates by name, language and version ("" = latest).
type PromptRegistry interface {
	Get(ctx context.Context, name, language, version string) (PromptTemplate, error)
}
