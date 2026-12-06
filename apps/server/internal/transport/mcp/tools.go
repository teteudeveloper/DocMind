package mcp

import (
	"context"
	"time"

	"docmind/server/internal/domain"
	"docmind/server/internal/usecase"
)

type toolHandler func(ctx context.Context, s *Server, tc domain.TenantContext, args object) (object, error)

// toolSpec is one tool: its contract, minimum role, rate-limit group and handler.
type toolSpec struct {
	name, description string
	input, output     object
	role              domain.Role
	group             Group
	idempotent        bool
	handler           toolHandler
}

func (t toolSpec) describe() object {
	return object{
		"name": t.name, "description": t.description, "inputSchema": t.input, "outputSchema": t.output,
		"annotations": object{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": t.idempotent, "openWorldHint": false},
	}
}

func resourceURI(slug string, documentID domain.ID) string {
	return "docmind://kb/" + slug + "/documents/" + documentID.String()
}

func iso(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format(time.RFC3339Nano)
}

func nilIfEmpty(m map[string]any) any {
	if len(m) == 0 {
		return nil
	}
	return m
}

func traceOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func argString(args object, key string) string {
	s, _ := args[key].(string)
	return s
}

func argInt(args object, key string, fallback int) int {
	if f, ok := args[key].(float64); ok {
		return int(f)
	}
	return fallback
}

func argBool(args object, key string) *bool {
	if b, ok := args[key].(bool); ok {
		return &b
	}
	return nil
}

func argUUID(args object, key string) (domain.ID, error) {
	id, err := domain.ParseID(argString(args, key), key)
	if err != nil {
		return domain.ID{}, domain.InvalidArgument("'%s' must be a UUID.", key)
	}
	return id, nil
}

func listKnowledgeBases(ctx context.Context, s *Server, tc domain.TenantContext, _ object) (object, error) {
	items, err := s.uc.KnowledgeBases.List(ctx, tc)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(items))
	for i, it := range items {
		kb := it.KnowledgeBase
		out[i] = object{"slug": kb.Slug, "name": kb.Name, "language": kb.Language(), "document_count": it.DocumentCount, "updated_at": iso(kb.UpdatedAt)}
	}
	return object{"knowledge_bases": out}, nil
}

func search(ctx context.Context, s *Server, tc domain.TenantContext, args object) (object, error) {
	filters, _ := args["filters"].(object)
	res, err := s.uc.Search.Execute(ctx, tc, usecase.SearchInput{
		KnowledgeBase: argString(args, "knowledge_base"), Text: argString(args, "query"),
		TopK: argInt(args, "top_k", 8), Filters: filters, Rerank: argBool(args, "rerank"),
	})
	if err != nil {
		return nil, err
	}
	results := make([]any, len(res.Results))
	for i, r := range res.Results {
		rank := r.Rank
		if rank == 0 {
			rank = i + 1
		}
		c := r.Chunk
		results[i] = object{
			"rank": rank, "score": r.Score, "chunk_id": c.ID.String(), "document_id": c.DocumentID.String(),
			"document_title": c.DocumentTitle, "text": c.Text, "page": c.Page, "section": c.Section,
			"resource_uri": resourceURI(res.KnowledgeBase.Slug, c.DocumentID),
		}
	}
	return object{"results": results, "trace_id": traceOrNil(res.TraceID)}, nil
}

func query(ctx context.Context, s *Server, tc domain.TenantContext, args object) (object, error) {
	slug := argString(args, "knowledge_base")
	filters, _ := args["filters"].(object)
	a, err := s.uc.Answer.Execute(ctx, tc, usecase.QueryInput{
		KnowledgeBase: slug, Question: argString(args, "question"), TopK: argInt(args, "top_k", 0),
		Filters: filters, Language: argString(args, "language"),
	})
	if err != nil {
		return nil, err
	}
	citations := make([]any, len(a.Citations))
	for i, c := range a.Citations {
		citations[i] = object{
			"index": c.Index, "document_id": c.DocumentID.String(), "chunk_id": c.ChunkID.String(),
			"document_title": c.DocumentTitle, "page": c.Page, "resource_uri": resourceURI(slug, c.DocumentID),
		}
	}
	return object{
		"answer": a.Text, "grounded": a.Grounded, "citations": citations, "model": a.Model,
		"prompt_version": a.PromptVersion,
		"usage":          object{"input_tokens": a.Usage.InputTokens, "output_tokens": a.Usage.OutputTokens},
		"trace_id":       traceOrNil(a.TraceID),
	}, nil
}

// documentPayload is the "document" object of the tool and of the document resource.
func documentPayload(v usecase.DocumentView) object {
	d := v.Document
	meta := d.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	var version any
	if v.Version != nil {
		version = v.Version.Version
	}
	out := object{
		"id": d.ID.String(), "title": d.Title, "source_type": d.SourceType, "source_uri": d.SourceURI,
		"mime_type": d.MimeType, "version": version, "metadata": meta, "created_at": iso(d.CreatedAt), "updated_at": iso(d.UpdatedAt),
	}
	if v.Text != nil {
		out["text"], out["truncated"] = *v.Text, v.Truncated
	}
	return out
}

func getDocument(ctx context.Context, s *Server, tc domain.TenantContext, args object) (object, error) {
	id, err := argUUID(args, "document_id")
	if err != nil {
		return nil, err
	}
	include := argBool(args, "include_text")
	v, err := s.uc.Documents.Get(ctx, tc, argString(args, "knowledge_base"), id, include != nil && *include, argInt(args, "max_chars", 20_000))
	if err != nil {
		return nil, err
	}
	return object{"document": documentPayload(v)}, nil
}

func getIngestionStatus(ctx context.Context, s *Server, tc domain.TenantContext, args object) (object, error) {
	id, err := argUUID(args, "job_id")
	if err != nil {
		return nil, err
	}
	j, err := s.uc.Ingestion.Status(ctx, tc, id)
	if err != nil {
		return nil, err
	}
	steps := make([]any, len(j.Steps))
	for i, st := range j.Steps {
		steps[i] = object{"name": st.Name, "status": string(st.Status), "attempt": st.Attempt, "error": nilIfEmpty(st.Error)}
	}
	return object{"job": object{
		"id": j.ID.String(), "kind": string(j.Kind), "status": string(j.Status), "steps": steps,
		"result": nilIfEmpty(j.Result), "error": nilIfEmpty(j.Error),
		"created_at": iso(j.CreatedAt), "started_at": iso(j.StartedAt), "finished_at": iso(j.FinishedAt),
	}}, nil
}
