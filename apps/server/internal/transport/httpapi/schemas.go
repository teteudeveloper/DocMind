package httpapi

import (
	"time"

	"docmind/server/internal/domain"
	"docmind/server/internal/usecase"
)

// The JSON shapes of the REST API v1. They match the schemas the web client expects.

type knowledgeBaseCreate struct {
	Slug   string         `json:"slug"`
	Name   string         `json:"name"`
	Config map[string]any `json:"config"`
}

type knowledgeBaseOut struct {
	ID            domain.ID                  `json:"id"`
	Slug          string                     `json:"slug"`
	Name          string                     `json:"name"`
	Language      string                     `json:"language"`
	DocumentCount int                        `json:"document_count"`
	Config        domain.KnowledgeBaseConfig `json:"config"`
}

func knowledgeBaseOf(s usecase.KnowledgeBaseSummary) knowledgeBaseOut {
	kb := s.KnowledgeBase
	return knowledgeBaseOut{ID: kb.ID, Slug: kb.Slug, Name: kb.Name, Language: kb.Language(), DocumentCount: s.DocumentCount, Config: kb.Config}
}

type stepOut struct {
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Attempt    int            `json:"attempt"`
	Error      map[string]any `json:"error"`
	StartedAt  *time.Time     `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at"`
}

type jobOut struct {
	ID              domain.ID      `json:"id"`
	Kind            string         `json:"kind"`
	Status          string         `json:"status"`
	KnowledgeBaseID *domain.ID     `json:"knowledge_base_id"`
	Input           map[string]any `json:"input"`
	Result          map[string]any `json:"result"`
	Error           map[string]any `json:"error"`
	Attempt         int            `json:"attempt"`
	Steps           []stepOut      `json:"steps"`
	CreatedAt       *time.Time     `json:"created_at"`
	StartedAt       *time.Time     `json:"started_at"`
	FinishedAt      *time.Time     `json:"finished_at"`
}

func nilIfEmpty(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	return m
}

func jobOf(j domain.IngestionJob) jobOut {
	steps := make([]stepOut, len(j.Steps))
	for i, s := range j.Steps {
		steps[i] = stepOut{Name: s.Name, Status: string(s.Status), Attempt: s.Attempt, Error: nilIfEmpty(s.Error), StartedAt: s.StartedAt, FinishedAt: s.FinishedAt}
	}
	input := j.Input
	if input == nil {
		input = map[string]any{}
	}
	return jobOut{
		ID: j.ID, Kind: string(j.Kind), Status: string(j.Status), KnowledgeBaseID: j.KnowledgeBaseID, Input: input,
		Result: nilIfEmpty(j.Result), Error: nilIfEmpty(j.Error), Attempt: j.Attempt, Steps: steps,
		CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
	}
}

type ingestOut struct {
	Job        jobOut    `json:"job"`
	DocumentID domain.ID `json:"document_id"`
	Skipped    bool      `json:"skipped"`
}

type documentOut struct {
	ID         domain.ID      `json:"id"`
	Title      string         `json:"title"`
	MimeType   string         `json:"mime_type"`
	SourceType string         `json:"source_type"`
	SourceURI  *string        `json:"source_uri"`
	ExternalID *string        `json:"external_id"`
	Metadata   map[string]any `json:"metadata"`
	Version    *int           `json:"version"`
	Status     *string        `json:"status"`
	CreatedAt  *time.Time     `json:"created_at"`
	UpdatedAt  *time.Time     `json:"updated_at"`
	Text       *string        `json:"text"`
	Truncated  bool           `json:"truncated"`
}

func documentOf(d domain.Document, v *domain.DocumentVersion, text *string, truncated bool) documentOut {
	out := documentOut{
		ID: d.ID, Title: d.Title, MimeType: d.MimeType, SourceType: d.SourceType, SourceURI: d.SourceURI,
		ExternalID: d.ExternalID, Metadata: d.Metadata, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		Text: text, Truncated: truncated,
	}
	if out.Metadata == nil {
		out.Metadata = map[string]any{}
	}
	if v != nil {
		status := string(v.Status)
		out.Version, out.Status = &v.Version, &status
	}
	return out
}

type documentRename struct {
	Title string `json:"title"`
}

type deletionOut struct {
	Executed   bool           `json:"executed"`
	DocumentID domain.ID      `json:"document_id"`
	WillDelete map[string]int `json:"will_delete"`
}

func deletionOf(r domain.DeletionReport) deletionOut {
	return deletionOut{Executed: r.Executed, DocumentID: r.DocumentID, WillDelete: map[string]int{
		"versions": r.Versions, "chunks": r.Chunks, "embeddings": r.Embeddings, "stored_objects": r.StoredObjects,
	}}
}

type knowledgeBaseRename struct {
	Name string `json:"name"`
}

type knowledgeBaseDeletionOut struct {
	Executed        bool           `json:"executed"`
	KnowledgeBaseID domain.ID      `json:"knowledge_base_id"`
	WillDelete      map[string]int `json:"will_delete"`
}

func knowledgeBaseDeletionOf(r domain.KnowledgeBaseDeletionReport) knowledgeBaseDeletionOut {
	return knowledgeBaseDeletionOut{Executed: r.Executed, KnowledgeBaseID: r.KnowledgeBaseID, WillDelete: map[string]int{
		"documents": r.Documents, "versions": r.Versions, "chunks": r.Chunks, "embeddings": r.Embeddings,
	}}
}

type searchIn struct {
	Query   string         `json:"query"`
	TopK    *int           `json:"top_k"`
	Filters map[string]any `json:"filters"`
	Rerank  *bool          `json:"rerank"`
}

type searchHit struct {
	Rank          int            `json:"rank"`
	Score         float64        `json:"score"`
	ChunkID       domain.ID      `json:"chunk_id"`
	DocumentID    domain.ID      `json:"document_id"`
	DocumentTitle string         `json:"document_title"`
	Text          string         `json:"text"`
	Page          *int           `json:"page"`
	Section       *string        `json:"section"`
	Metadata      map[string]any `json:"metadata"`
}

type searchOut struct {
	Results []searchHit `json:"results"`
	TraceID *string     `json:"trace_id"`
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func searchOf(r usecase.SearchResult) searchOut {
	hits := make([]searchHit, len(r.Results))
	for i, item := range r.Results {
		c := item.Chunk
		meta := c.Metadata
		if meta == nil {
			meta = map[string]any{}
		}
		hits[i] = searchHit{
			Rank: i + 1, Score: item.Score, ChunkID: c.ID, DocumentID: c.DocumentID, DocumentTitle: c.DocumentTitle,
			Text: c.Text, Page: c.Page, Section: c.Section, Metadata: meta,
		}
	}
	return searchOut{Results: hits, TraceID: optionalString(r.TraceID)}
}

type queryIn struct {
	Question string         `json:"question"`
	TopK     *int           `json:"top_k"`
	Filters  map[string]any `json:"filters"`
	Language *string        `json:"language"`
	Stream   bool           `json:"stream"`
}

type citationOut struct {
	Index         int       `json:"index"`
	DocumentID    domain.ID `json:"document_id"`
	ChunkID       domain.ID `json:"chunk_id"`
	DocumentTitle string    `json:"document_title"`
	Page          *int      `json:"page"`
	StartOffset   int       `json:"start_offset"`
	EndOffset     int       `json:"end_offset"`
}

type usageOut struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type answerOut struct {
	Answer        string   `json:"answer"`
	Grounded      bool     `json:"grounded"`
	Model         string   `json:"model"`
	PromptName    string   `json:"prompt_name"`
	PromptVersion string   `json:"prompt_version"`
	Usage         usageOut `json:"usage"`
	TraceID       *string  `json:"trace_id"`
}

func citationsOf(cs []domain.Citation) []citationOut {
	out := make([]citationOut, len(cs))
	for i, c := range cs {
		out[i] = citationOut{Index: c.Index, DocumentID: c.DocumentID, ChunkID: c.ChunkID, DocumentTitle: c.DocumentTitle, Page: c.Page, StartOffset: c.StartOffset, EndOffset: c.EndOffset}
	}
	return out
}

// answerOf returns the answer without citations (the SSE "done" event sends them apart).
func answerOf(a domain.Answer) answerOut {
	out := answerOut{
		Answer: a.Text, Grounded: a.Grounded, Model: a.Model, PromptName: a.PromptName, PromptVersion: a.PromptVersion,
		Usage: usageOut{a.Usage.InputTokens, a.Usage.OutputTokens}, TraceID: optionalString(a.TraceID),
	}
	return out
}

// answerWithCitations always has the "citations" field, even when empty.
type answerWithCitations struct {
	answerOut
	Citations []citationOut `json:"citations"`
}

type quotasOut struct {
	Documents      *int64 `json:"documents"`
	Bytes          *int64 `json:"bytes"`
	RequestsPerDay *int64 `json:"requests_per_day"`
}

type tenantUsageOut struct {
	Documents     int       `json:"documents"`
	Bytes         int64     `json:"bytes"`
	RequestsToday int       `json:"requests_today"`
	Quotas        quotasOut `json:"quotas"`
}

func usageOf(v usecase.UsageView) tenantUsageOut {
	return tenantUsageOut{
		Documents: v.Usage.Documents, Bytes: v.Usage.Bytes, RequestsToday: v.Usage.RequestsToday,
		Quotas: quotasOut{v.Quotas.Documents, v.Quotas.Bytes, v.Quotas.RequestsPerDay},
	}
}

type auditEventOut struct {
	Action       string         `json:"action"`
	Outcome      string         `json:"outcome"`
	Interface    string         `json:"interface"`
	PrincipalID  *domain.ID     `json:"principal_id"`
	ResourceType *string        `json:"resource_type"`
	ResourceID   *string        `json:"resource_id"`
	Details      map[string]any `json:"details"`
	TraceID      *string        `json:"trace_id"`
	CreatedAt    *time.Time     `json:"created_at"`
}

func auditEventOf(e domain.AuditEvent) auditEventOut {
	details := e.Details
	if details == nil {
		details = map[string]any{}
	}
	return auditEventOut{
		Action: e.Action, Outcome: e.Outcome, Interface: string(e.Interface), PrincipalID: e.PrincipalID,
		ResourceType: optionalString(e.ResourceType), ResourceID: optionalString(e.ResourceID), Details: details,
		TraceID: optionalString(e.TraceID), CreatedAt: e.CreatedAt,
	}
}
