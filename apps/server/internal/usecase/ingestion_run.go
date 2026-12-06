package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

type stepError struct {
	step  string
	cause error
}

func (e *stepError) Error() string { return e.step + ": " + e.cause.Error() }
func (e *stepError) Unwrap() error { return e.cause }

// Run executes the ingestion pipeline for a claimed job and records the outcome on the queue.
// It returns an error only when the queue itself fails.
func (u *Ingestion) Run(ctx context.Context, claimed ports.ClaimedJob) error {
	tc, job := claimed.TC, claimed.Job
	var result map[string]any
	var err error
	if job.Kind != domain.JobIngest {
		err = &stepError{"dispatch", domain.InvalidArgument("Job kind '%s' is not supported yet.", job.Kind)}
	} else {
		result, err = u.ingest(ctx, tc, job)
	}
	if err == nil {
		return u.deps.JobQueue.Complete(ctx, tc, job.ID, result)
	}
	var se *stepError
	if !errors.As(err, &se) {
		se = &stepError{"prepare", err}
	}
	retry := domain.HasKind(se.cause, "ProviderUnavailable")
	info := map[string]any{"step": se.step, "code": string(domain.CodeInternal), "message": "Unexpected error."}
	if de, ok := domain.AsError(se.cause); ok {
		info["code"], info["message"] = string(de.Code), de.Message
	}
	if vid := job.InputString("version_id"); vid != "" && !retry {
		if id, perr := domain.ParseID(vid, "version_id"); perr == nil {
			_ = u.deps.Repository.MarkVersionFailed(ctx, tc, id)
		}
	}
	return u.deps.JobQueue.Fail(ctx, tc, job.ID, info, retry, u.deps.Limits.JobMaxAttempts)
}

func (u *Ingestion) step(ctx context.Context, tc domain.TenantContext, job domain.IngestionJob, name string, docID domain.ID, fn func(context.Context) error) error {
	ctx, span := u.deps.Tracer.Start(ctx, "ingestion."+name, map[string]any{"docmind.job_id": job.ID.String()})
	defer span.End()
	started := time.Now().UTC()
	step := domain.IngestionStep{Name: name, Status: domain.JobRunning, Attempt: job.Attempt, DocumentID: &docID, StartedAt: &started}
	if err := u.deps.JobQueue.RecordStep(ctx, tc, job.ID, step); err != nil {
		return &stepError{name, err}
	}
	if err := fn(ctx); err != nil {
		finished := time.Now().UTC()
		msg := "Unexpected error."
		if de, ok := domain.AsError(err); ok {
			msg = de.Message
		} else {
			msg = fmt.Sprintf("%T: %v", err, err)
		}
		step.Status, step.Error, step.FinishedAt = domain.JobFailed, map[string]any{"message": msg}, &finished
		_ = u.deps.JobQueue.RecordStep(ctx, tc, job.ID, step)
		return &stepError{name, err}
	}
	finished := time.Now().UTC()
	step.Status, step.FinishedAt = domain.JobSucceeded, &finished
	if err := u.deps.JobQueue.RecordStep(ctx, tc, job.ID, step); err != nil {
		return &stepError{name, err}
	}
	return nil
}

func (u *Ingestion) ingest(ctx context.Context, tc domain.TenantContext, job domain.IngestionJob) (map[string]any, error) {
	d, repo := u.deps, u.deps.Repository
	documentID, err := domain.ParseID(job.InputString("document_id"), "document_id")
	if err != nil {
		return nil, err
	}
	versionID, err := domain.ParseID(job.InputString("version_id"), "version_id")
	if err != nil {
		return nil, err
	}
	mimeType := job.InputString("mime_type")
	if job.KnowledgeBaseID == nil {
		return nil, domain.InvalidArgument("The job has no knowledge base.")
	}
	kb, err := repo.GetKnowledgeBaseByID(ctx, tc, *job.KnowledgeBaseID)
	if err != nil {
		return nil, err
	}
	doc, err := repo.GetDocument(ctx, tc, documentID)
	if err != nil {
		return nil, err
	}
	version, err := repo.GetVersion(ctx, tc, versionID)
	if err != nil {
		return nil, err
	}
	if version.DocumentID != documentID {
		return nil, domain.NotFound("Document version does not exist.")
	}

	var parsed, normalized domain.ParsedDocument
	var chunks []domain.Chunk
	var vectors [][]float32
	var space domain.EmbeddingSpace

	if err := u.step(ctx, tc, job, StepExtract, documentID, func(ctx context.Context) error {
		parser := d.ParserFor(mimeType)
		if parser == nil {
			return domain.InvalidArgument("No parser is configured for '%s'.", mimeType)
		}
		data, err := d.ObjectStorage.Get(ctx, tc, version.StorageKey)
		if err != nil {
			return err
		}
		filename := job.InputString("filename")
		if filename == "" {
			filename = doc.Title
		}
		parsed, err = parser.Parse(ctx, domain.RawDocument{Filename: filename, MimeType: mimeType, Data: data})
		return err
	}); err != nil {
		return nil, err
	}
	if err := u.step(ctx, tc, job, StepNormalize, documentID, func(context.Context) error {
		normalized = NormalizeParsed(parsed, d.Normalizer)
		if normalized.Text == "" {
			return domain.InvalidArgument("The document has no text.")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := u.step(ctx, tc, job, StepChunk, documentID, func(ctx context.Context) error {
		cfg := kb.Config.Chunking
		drafts, err := d.Chunker.Split(normalized, ports.ChunkingParams{Strategy: cfg.Strategy, MaxTokens: cfg.MaxTokens, OverlapTokens: cfg.OverlapTokens})
		if err != nil {
			return domain.InvalidArgument("Chunking failed: %v.", err)
		}
		if chunks, err = repo.SaveChunks(ctx, tc, version, drafts, kb.Language()); err != nil {
			return err
		}
		return d.ObjectStorage.Put(ctx, tc, TextKey(kb.ID, documentID, version.ContentHash), []byte(normalized.Text), domain.MimeMarkdown)
	}); err != nil {
		return nil, err
	}
	if err := u.step(ctx, tc, job, StepEmbed, documentID, func(ctx context.Context) error {
		vectors, err = u.embed(ctx, kb, doc, chunks)
		return err
	}); err != nil {
		return nil, err
	}
	if err := u.step(ctx, tc, job, StepIndexVectors, documentID, func(ctx context.Context) error {
		if space, err = repo.GetEmbeddingSpace(ctx, tc, kb.ActiveEmbeddingSpaceID); err != nil {
			return err
		}
		items := make([]ports.VectorItem, len(chunks))
		for i, c := range chunks {
			items[i] = ports.VectorItem{ChunkID: c.ID, Vector: vectors[i]}
		}
		return d.VectorIndex.Upsert(ctx, tc, space, kb.ID, items)
	}); err != nil {
		return nil, err
	}
	if err := u.step(ctx, tc, job, StepValidateIndexes, documentID, func(ctx context.Context) error {
		ids := make([]domain.ID, len(chunks))
		for i, c := range chunks {
			ids[i] = c.ID
		}
		indexed, err := d.VectorIndex.Count(ctx, tc, space, ids)
		if err != nil {
			return err
		}
		if indexed != len(chunks) {
			return domain.InvalidArgument("%d vectors for %d chunks.", indexed, len(chunks))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := u.step(ctx, tc, job, StepPublish, documentID, func(ctx context.Context) error {
		return repo.PublishVersion(ctx, tc, version.ID)
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"document_id": documentID.String(), "version_id": version.ID.String(),
		"version": version.Version, "chunks": len(chunks), "skipped": false,
	}, nil
}

func (u *Ingestion) embed(ctx context.Context, kb domain.KnowledgeBase, doc domain.Document, chunks []domain.Chunk) ([][]float32, error) {
	provider, err := u.deps.Embeddings(kb.Config.Embeddings)
	if err != nil {
		return nil, err
	}
	batch := max(1, min(kb.Config.Embeddings.BatchSize, provider.MaxBatchSize()))
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = doc.Title + "\n\n" + c.Text
	}
	vectors := make([][]float32, 0, len(texts))
	for i := 0; i < len(texts); i += batch {
		part, err := provider.EmbedDocuments(ctx, texts[i:min(i+batch, len(texts))])
		if err != nil {
			return nil, err
		}
		vectors = append(vectors, part...)
	}
	if len(vectors) != len(texts) {
		return nil, domain.InvalidArgument("The embedding provider returned %d vectors for %d texts.", len(vectors), len(texts))
	}
	for _, v := range vectors {
		if len(v) != provider.Dimension() {
			return nil, domain.InvalidArgument("The embedding provider returned vectors of the wrong size.")
		}
	}
	return vectors, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
