// Package usecase holds the use cases. Each use case receives a context.Context and a
// domain.TenantContext, checks the role, and talks to adapters only through ports.
package usecase

import (
	"context"
	"slices"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// Limits are the request limits and policies of the process.
type Limits struct {
	MaxUploadBytes         int64
	MaxQueryChars          int
	MaxTopK                int
	RatePerKeyPerMinute    int // 0: no limit
	RatePerTenantPerMinute int // 0: no limit
	JobMaxAttempts         int
	StoreQueryText         bool
}

// DefaultLimits mirrors the documented defaults.
func DefaultLimits() Limits {
	return Limits{MaxUploadBytes: 50 << 20, MaxQueryChars: 4000, MaxTopK: 50, JobMaxAttempts: 3}
}

// Deps is everything the use cases need. bootstrap builds it.
type Deps struct {
	Repository     ports.KnowledgeRepository
	VectorIndex    ports.VectorIndex
	LexicalIndexes map[string]ports.LexicalIndex // retriever name ("lexical", "fuzzy", "bm25") -> index
	ObjectStorage  ports.ObjectStorage
	JobQueue       ports.JobQueue
	AuditLog       ports.AuditLog
	Parsers        []ports.DocumentParser
	Normalizer     ports.TextNormalizer
	Chunker        ports.Chunker
	Fusion         ports.FusionStrategy
	Prompts        ports.PromptRegistry
	Embeddings     func(domain.EmbeddingsConfig) (ports.EmbeddingProvider, error)
	LLMs           func(domain.GenerationConfig) (ports.LLMProvider, error)
	Rerankers      func(domain.RerankConfig) (ports.Reranker, error) // nil: reranking not configured
	Cache          ports.Cache                                       // nil: no cache
	RateLimiter    ports.RateLimiter                                 // nil: no request limit applies
	Tenants        ports.TenantDirectory                             // nil: no quota applies
	Tracer         ports.Tracer
	Limits         Limits
	DefaultConfig  map[string]any // server default for new knowledge bases (partial)
}

// ParserFor returns the parser of a MIME type, or nil.
func (d *Deps) ParserFor(mimeType string) ports.DocumentParser {
	for _, p := range d.Parsers {
		if slices.Contains(p.MimeTypes(), mimeType) {
			return p
		}
	}
	return nil
}

// SupportedMimeTypes lists the MIME types some parser accepts.
func (d *Deps) SupportedMimeTypes() []string {
	var out []string
	for _, p := range d.Parsers {
		for _, m := range p.MimeTypes() {
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	slices.Sort(out)
	return out
}

// audit records an event. A failure is returned for logging only: callers ignore it on purpose.
func (d *Deps) audit(ctx context.Context, tc domain.TenantContext, action, outcome, resourceType, resourceID string, details map[string]any) error {
	principal := tc.PrincipalID
	return d.AuditLog.Record(ctx, tc, domain.AuditEvent{
		TenantID: tc.TenantID, PrincipalID: &principal, Interface: tc.Interface,
		Action: action, Outcome: outcome, ResourceType: resourceType, ResourceID: resourceID,
		Details: details, TraceID: tc.TraceID,
	})
}

// ---------------------------------------------------------------- tracing

type noopSpan struct{}

func (noopSpan) SetAttribute(string, any)        {}
func (noopSpan) AddEvent(string, map[string]any) {}
func (noopSpan) End()                            {}

// NoopTracer does nothing.
type NoopTracer struct{}

func (NoopTracer) Start(ctx context.Context, _ string, _ map[string]any) (context.Context, ports.Span) {
	return ctx, noopSpan{}
}
func (NoopTracer) TraceID(context.Context) string { return "" }

// UseCases groups every use case. Interfaces (REST, MCP, CLI, worker) depend on it.
type UseCases struct {
	Deps           *Deps
	KnowledgeBases *KnowledgeBases
	Ingestion      *Ingestion
	Documents      *Documents
	Search         *Search
	Answer         *AnswerQuery
	Admin          *Admin
	Limits         *RequestLimits
}

// New builds the use cases over the dependencies.
func New(d *Deps) *UseCases {
	if d.Tracer == nil {
		d.Tracer = NoopTracer{}
	}
	search := &Search{deps: d}
	return &UseCases{
		Deps:           d,
		KnowledgeBases: &KnowledgeBases{deps: d},
		Ingestion:      &Ingestion{deps: d},
		Documents:      &Documents{deps: d},
		Search:         search,
		Answer:         &AnswerQuery{deps: d, search: search},
		Admin:          &Admin{deps: d},
		Limits:         &RequestLimits{deps: d},
	}
}

// traceID returns the id of the active trace, or the trace id of the request.
func (d *Deps) traceID(ctx context.Context, tc domain.TenantContext) string {
	if id := d.Tracer.TraceID(ctx); id != "" {
		return id
	}
	return tc.TraceID
}
