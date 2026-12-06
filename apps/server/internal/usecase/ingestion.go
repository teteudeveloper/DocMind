package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// Ingestion step names, in pipeline order.
const (
	StepExtract         = "extract"
	StepNormalize       = "normalize"
	StepChunk           = "chunk"
	StepEmbed           = "embed"
	StepIndexVectors    = "index_vectors"
	StepValidateIndexes = "validate_indexes"
	StepPublish         = "publish"
)

// SubmitInput is one document to ingest.
type SubmitInput struct {
	KnowledgeBase string
	Raw           domain.RawDocument
	Title         string
	ExternalID    string
}

// SubmitResult is the job and document of a submission. Skipped means the content is unchanged.
type SubmitResult struct {
	Job      domain.IngestionJob
	Document domain.Document
	Skipped  bool
}

// Ingestion holds the ingestion use cases.
type Ingestion struct{ deps *Deps }

// Submit validates and stores a document, then enqueues the ingestion job (status pending).
func (u *Ingestion) Submit(ctx context.Context, tc domain.TenantContext, in SubmitInput) (SubmitResult, error) {
	if err := tc.Require(domain.RoleWriter); err != nil {
		return SubmitResult{}, err
	}
	repo := u.deps.Repository
	kb, err := repo.GetKnowledgeBase(ctx, tc, in.KnowledgeBase)
	if err != nil {
		return SubmitResult{}, err
	}
	raw := in.Raw
	if len(raw.Data) == 0 {
		return SubmitResult{}, domain.InvalidArgument("The file is empty.")
	}
	if limit := u.deps.Limits.MaxUploadBytes; int64(len(raw.Data)) > limit {
		return SubmitResult{}, domain.QuotaExceeded("The file has %d bytes; the limit is %d bytes.", len(raw.Data), limit)
	}
	mimeType, err := domain.ResolveMimeType(raw.Filename, raw.MimeType, raw.Data)
	if err != nil {
		return SubmitResult{}, err
	}
	if u.deps.ParserFor(mimeType) == nil {
		return SubmitResult{}, domain.InvalidArgument("No parser is configured for '%s'.", mimeType)
	}

	sum := sha256.Sum256(raw.Data)
	contentHash := hex.EncodeToString(sum[:])
	var existing *domain.Document
	if in.ExternalID != "" {
		if existing, err = repo.FindDocument(ctx, tc, kb.ID, in.ExternalID); err != nil {
			return SubmitResult{}, err
		}
	}
	unchanged := false
	if existing != nil {
		v, err := repo.GetCurrentVersion(ctx, tc, existing.ID)
		if err != nil {
			return SubmitResult{}, err
		}
		unchanged = v != nil && v.ContentHash == contentHash
	}
	if !unchanged {
		if err := u.enforceQuotas(ctx, tc, existing == nil, int64(len(raw.Data)), raw.Filename); err != nil {
			return SubmitResult{}, err
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = raw.Filename
	}
	if r := []rune(title); len(r) > 500 {
		title = string(r[:500])
	}
	sourceType := raw.SourceType
	if sourceType == "" {
		sourceType = domain.SourceUpload
	}
	doc, err := repo.UpsertDocument(ctx, tc, ports.UpsertDocumentInput{
		KnowledgeBaseID: kb.ID, Title: title, MimeType: mimeType, SourceType: sourceType,
		ExternalID: optional(in.ExternalID), SourceURI: optional(raw.SourceURI), Metadata: orEmpty(raw.Metadata),
	})
	if err != nil {
		return SubmitResult{}, err
	}
	current, err := repo.GetCurrentVersion(ctx, tc, doc.ID)
	if err != nil {
		return SubmitResult{}, err
	}
	kbID := kb.ID
	if current != nil && current.ContentHash == contentHash {
		job, err := u.deps.JobQueue.Enqueue(ctx, tc, ports.EnqueueInput{
			Kind: domain.JobIngest, KnowledgeBaseID: &kbID,
			Input: map[string]any{"document_id": doc.ID.String(), "filename": raw.Filename},
		})
		if err != nil {
			return SubmitResult{}, err
		}
		result := map[string]any{"document_id": doc.ID.String(), "skipped": true, "reason": "unchanged"}
		if err := u.deps.JobQueue.Complete(ctx, tc, job.ID, result); err != nil {
			return SubmitResult{}, err
		}
		if job, err = u.deps.JobQueue.Get(ctx, tc, job.ID); err != nil {
			return SubmitResult{}, err
		}
		return SubmitResult{Job: job, Document: doc, Skipped: true}, nil
	}

	key := OriginalKey(kb.ID, doc.ID, contentHash)
	if err := u.deps.ObjectStorage.Put(ctx, tc, key, raw.Data, mimeType); err != nil {
		return SubmitResult{}, err
	}
	version, err := repo.CreateVersion(ctx, tc, ports.CreateVersionInput{
		DocumentID: doc.ID, ContentHash: contentHash, StorageKey: key, SizeBytes: int64(len(raw.Data)),
	})
	if err != nil {
		return SubmitResult{}, err
	}
	job, err := u.deps.JobQueue.Enqueue(ctx, tc, ports.EnqueueInput{
		Kind: domain.JobIngest, KnowledgeBaseID: &kbID,
		Input: map[string]any{
			"document_id": doc.ID.String(), "version_id": version.ID.String(),
			"filename": raw.Filename, "mime_type": mimeType,
		},
	})
	if err != nil {
		return SubmitResult{}, err
	}
	_ = u.deps.audit(ctx, tc, "document.ingest", domain.OutcomeSuccess, "document", doc.ID.String(),
		map[string]any{"job_id": job.ID.String(), "version": version.Version})
	return SubmitResult{Job: job, Document: doc, Skipped: false}, nil
}

func (u *Ingestion) enforceQuotas(ctx context.Context, tc domain.TenantContext, newDocument bool, added int64, filename string) error {
	if u.deps.Tenants == nil {
		return nil
	}
	quotas, err := u.deps.Tenants.GetQuotas(ctx, tc.TenantID)
	if err != nil {
		return err
	}
	if quotas.Documents == nil && quotas.Bytes == nil {
		return nil
	}
	usage, err := u.deps.Repository.GetUsage(ctx, tc)
	if err != nil {
		return err
	}
	if err := quotas.CheckSubmit(usage, newDocument, added); err != nil {
		_ = u.deps.audit(ctx, tc, "document.ingest", domain.OutcomeDenied, "document", "", map[string]any{
			"reason": "quota_exceeded", "filename": filename, "documents": usage.Documents,
			"bytes": usage.Bytes, "added_bytes": added,
		})
		return err
	}
	return nil
}

// Status returns an ingestion job of the tenant.
func (u *Ingestion) Status(ctx context.Context, tc domain.TenantContext, jobID domain.ID) (domain.IngestionJob, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return domain.IngestionJob{}, err
	}
	return u.deps.JobQueue.Get(ctx, tc, jobID)
}
