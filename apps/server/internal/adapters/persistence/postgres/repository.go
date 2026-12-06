package postgres

import (
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

var _ ports.KnowledgeRepository = (*Repository)(nil)

// TextSearchConfig maps a language to its text search configuration.
func TextSearchConfig(language string) string {
	switch strings.ToLower(strings.SplitN(language, "-", 2)[0]) {
	case "pt":
		return "docmind_pt"
	case "en":
		return "docmind_en"
	}
	return "simple"
}

const (
	kbColumns  = "id, tenant_id, slug, name, config, active_embedding_space_id, epoch, updated_at"
	docColumns = "d.id, d.tenant_id, d.knowledge_base_id, d.title, d.mime_type, d.source_type, d.external_id, " +
		"d.source_uri, d.current_version_id, d.metadata, d.created_at, d.updated_at"
	versionColumns = "id, tenant_id, document_id, version, content_hash, storage_key, size_bytes, status"
	chunkColumns   = "c.id, c.tenant_id, c.knowledge_base_id, c.document_id, c.document_version_id, c.ordinal, " +
		"c.text, c.token_count, c.start_offset, c.end_offset, c.page, c.section, c.metadata, d.title AS document_title"
)

func scanKB(row pgx.Row) (domain.KnowledgeBase, error) {
	var kb domain.KnowledgeBase
	var raw []byte
	var updated time.Time
	if err := row.Scan(&kb.ID, &kb.TenantID, &kb.Slug, &kb.Name, &raw, &kb.ActiveEmbeddingSpaceID, &kb.Epoch, &updated); err != nil {
		return kb, err
	}
	cfg, err := domain.DecodeKnowledgeBaseConfig(raw)
	if err != nil {
		return kb, err
	}
	kb.Config = cfg
	kb.UpdatedAt = &updated
	return kb, nil
}

func scanDocument(row pgx.Row) (domain.Document, error) {
	var d domain.Document
	var created, updated time.Time
	err := row.Scan(&d.ID, &d.TenantID, &d.KnowledgeBaseID, &d.Title, &d.MimeType, &d.SourceType, &d.ExternalID,
		&d.SourceURI, &d.CurrentVersionID, &d.Metadata, &created, &updated)
	d.Metadata = nonNil(d.Metadata)
	d.CreatedAt, d.UpdatedAt = &created, &updated
	return d, err
}

func scanVersion(row pgx.Row) (domain.DocumentVersion, error) {
	var v domain.DocumentVersion
	var status string
	err := row.Scan(&v.ID, &v.TenantID, &v.DocumentID, &v.Version, &v.ContentHash, &v.StorageKey, &v.SizeBytes, &status)
	v.Status = domain.VersionStatus(status)
	return v, err
}

func scanChunk(row pgx.Row) (domain.Chunk, error) {
	var c domain.Chunk
	err := row.Scan(&c.ID, &c.TenantID, &c.KnowledgeBaseID, &c.DocumentID, &c.DocumentVersionID, &c.Ordinal,
		&c.Text, &c.TokenCount, &c.StartOffset, &c.EndOffset, &c.Page, &c.Section, &c.Metadata, &c.DocumentTitle)
	c.Metadata = nonNil(c.Metadata)
	return c, err
}

func collectChunks(rows pgx.Rows) ([]domain.Chunk, error) {
	defer rows.Close()
	var out []domain.Chunk
	for rows.Next() {
		c, err := scanChunk(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Repository is the PostgreSQL KnowledgeRepository.
type Repository struct{ db *DB }

func NewRepository(db *DB) *Repository { return &Repository{db: db} }
