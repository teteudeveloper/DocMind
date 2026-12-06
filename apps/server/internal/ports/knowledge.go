package ports

import (
	"context"

	"docmind/server/internal/domain"
)

type UpsertDocumentInput struct {
	KnowledgeBaseID domain.ID
	Title           string
	MimeType        string
	SourceType      string
	ExternalID      *string
	SourceURI       *string
	Metadata        domain.Metadata
}

type CreateVersionInput struct {
	DocumentID  domain.ID
	ContentHash string
	StorageKey  string
	SizeBytes   int64
}

// DocumentListing is one document as listed in a knowledge base, with its current version.
type DocumentListing struct {
	Document domain.Document
	Version  *domain.DocumentVersion
}

// KnowledgeRepository stores knowledge bases, documents, versions and chunks.
type KnowledgeRepository interface {
	CreateKnowledgeBase(ctx context.Context, tc TC, slug, name string, cfg domain.KnowledgeBaseConfig) (domain.KnowledgeBase, error)
	GetKnowledgeBase(ctx context.Context, tc TC, slug string) (domain.KnowledgeBase, error)
	GetKnowledgeBaseByID(ctx context.Context, tc TC, id domain.ID) (domain.KnowledgeBase, error)
	ListKnowledgeBases(ctx context.Context, tc TC) ([]domain.KnowledgeBase, error)
	// RenameKnowledgeBase changes the display name of a base. The slug does not change.
	RenameKnowledgeBase(ctx context.Context, tc TC, id domain.ID, name string) (domain.KnowledgeBase, error)
	// DeleteKnowledgeBase deletes (or previews) a base with its documents, versions, chunks, vectors,
	// jobs and embedding space. Stored objects and the vector index are the caller's job.
	DeleteKnowledgeBase(ctx context.Context, tc TC, id domain.ID, dryRun bool) (domain.KnowledgeBaseDeletionReport, error)
	CountDocuments(ctx context.Context, tc TC, kbID domain.ID) (int, error)
	// GetUsage counts the documents of the tenant and the bytes of its versions in indexing or published.
	GetUsage(ctx context.Context, tc TC) (domain.TenantUsage, error)
	GetEmbeddingSpace(ctx context.Context, tc TC, id domain.ID) (domain.EmbeddingSpace, error)

	UpsertDocument(ctx context.Context, tc TC, in UpsertDocumentInput) (domain.Document, error)
	GetDocument(ctx context.Context, tc TC, id domain.ID) (domain.Document, error)
	// FindDocument returns the document of the base with this external id, or nil.
	FindDocument(ctx context.Context, tc TC, kbID domain.ID, externalID string) (*domain.Document, error)
	// ListDocuments lists the documents of a base, newest first.
	ListDocuments(ctx context.Context, tc TC, kbID domain.ID, limit, offset int) ([]DocumentListing, error)
	// RenameDocument changes the title of a document.
	RenameDocument(ctx context.Context, tc TC, id domain.ID, title string) (domain.Document, error)

	CreateVersion(ctx context.Context, tc TC, in CreateVersionInput) (domain.DocumentVersion, error)
	GetVersion(ctx context.Context, tc TC, id domain.ID) (domain.DocumentVersion, error)
	GetCurrentVersion(ctx context.Context, tc TC, documentID domain.ID) (*domain.DocumentVersion, error)
	MarkVersionFailed(ctx context.Context, tc TC, versionID domain.ID) error

	SaveChunks(ctx context.Context, tc TC, version domain.DocumentVersion, drafts []domain.ChunkDraft, language string) ([]domain.Chunk, error)
	// GetChunks returns the chunks in the order of ids, skipping missing ones.
	GetChunks(ctx context.Context, tc TC, ids []domain.ID) ([]domain.Chunk, error)
	ListChunks(ctx context.Context, tc TC, versionID domain.ID) ([]domain.Chunk, error)

	// PublishVersion atomically makes the version visible, hides the previous one and bumps the KB epoch.
	PublishVersion(ctx context.Context, tc TC, versionID domain.ID) error
	// DeleteDocument deletes (or previews) a document. It returns the report and the object keys.
	DeleteDocument(ctx context.Context, tc TC, id domain.ID, dryRun bool) (domain.DeletionReport, []string, error)
}

type VectorItem struct {
	ChunkID domain.ID
	Vector  []float32
}

// VectorIndex stores and searches chunk embeddings per embedding space.
type VectorIndex interface {
	EnsureSpace(ctx context.Context, tc TC, space domain.EmbeddingSpace) error
	// DropSpace removes the index of an embedding space that no longer exists.
	DropSpace(ctx context.Context, tc TC, spaceID domain.ID) error
	Upsert(ctx context.Context, tc TC, space domain.EmbeddingSpace, kbID domain.ID, items []VectorItem) error
	Search(ctx context.Context, tc TC, space domain.EmbeddingSpace, kbID domain.ID, vector []float32, topK int, filter *domain.Filter, efSearch int) ([]domain.ChunkHit, error)
	// Count returns how many of the given chunks have a vector in the space.
	Count(ctx context.Context, tc TC, space domain.EmbeddingSpace, chunkIDs []domain.ID) (int, error)
}

// LexicalIndex is a full-text index over published chunks.
type LexicalIndex interface {
	Name() string
	Search(ctx context.Context, tc TC, kbID domain.ID, text string, topK int, filter *domain.Filter, language string) ([]domain.ChunkHit, error)
}
