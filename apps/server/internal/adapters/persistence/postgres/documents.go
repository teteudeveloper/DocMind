package postgres

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

func (r *Repository) FindDocument(ctx context.Context, tc domain.TenantContext, kbID domain.ID, externalID string) (*domain.Document, error) {
	var doc *domain.Document
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		d, err := scanDocument(tx.QueryRow(ctx,
			"SELECT "+docColumns+" FROM documents d WHERE d.tenant_id = $1 AND d.knowledge_base_id = $2 AND d.external_id = $3",
			tc.TenantID, kbID, externalID))
		if isNoRows(err) {
			return nil
		}
		if err == nil {
			doc = &d
		}
		return err
	})
	return doc, err
}

func (r *Repository) UpsertDocument(ctx context.Context, tc domain.TenantContext, in ports.UpsertDocumentInput) (domain.Document, error) {
	var doc domain.Document
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM knowledge_bases WHERE tenant_id = $1 AND id = $2)",
			tc.TenantID, in.KnowledgeBaseID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return domain.NotFound("Knowledge base does not exist.")
		}
		var err error
		doc, err = scanDocument(tx.QueryRow(ctx,
			"INSERT INTO documents AS d (id, tenant_id, knowledge_base_id, external_id, source_type, source_uri, title, mime_type, metadata) "+
				"VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) "+
				"ON CONFLICT (knowledge_base_id, external_id) DO UPDATE SET "+
				"source_type = EXCLUDED.source_type, source_uri = EXCLUDED.source_uri, title = EXCLUDED.title, "+
				"mime_type = EXCLUDED.mime_type, metadata = EXCLUDED.metadata, updated_at = now() RETURNING "+docColumns,
			domain.NewID(), tc.TenantID, in.KnowledgeBaseID, in.ExternalID, in.SourceType, in.SourceURI, in.Title, in.MimeType, nonNil(in.Metadata)))
		return err
	})
	return doc, err
}

func (r *Repository) GetDocument(ctx context.Context, tc domain.TenantContext, id domain.ID) (domain.Document, error) {
	var doc domain.Document
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		doc, err = scanDocument(tx.QueryRow(ctx, "SELECT "+docColumns+" FROM documents d WHERE d.tenant_id = $1 AND d.id = $2", tc.TenantID, id))
		return err
	})
	if isNoRows(err) {
		return doc, domain.NotFound("Document does not exist.")
	}
	return doc, err
}

// ListDocuments lists documents newest first. The version is the current (published) one or,
// for a document without a published version yet, its latest version.
func (r *Repository) ListDocuments(ctx context.Context, tc domain.TenantContext, kbID domain.ID, limit, offset int) ([]ports.DocumentListing, error) {
	limit = max(limit, 0)
	offset = max(offset, 0)
	var out []ports.DocumentListing
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			"SELECT "+docColumns+", v.id, v.tenant_id, v.document_id, v.version, v.content_hash, v.storage_key, v.size_bytes, v.status "+
				"FROM documents d LEFT JOIN LATERAL (SELECT * FROM document_versions dv WHERE dv.document_id = d.id "+
				"ORDER BY (dv.id = d.current_version_id) DESC NULLS LAST, dv.version DESC LIMIT 1) v ON true "+
				"WHERE d.tenant_id = $1 AND d.knowledge_base_id = $2 ORDER BY d.created_at DESC, d.id DESC LIMIT $3 OFFSET $4",
			tc.TenantID, kbID, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d domain.Document
			var created, updated time.Time
			var vID, vTenant, vDoc *domain.ID
			var vNum *int
			var vHash, vKey, vStatus *string
			var vSize *int64
			if err := rows.Scan(&d.ID, &d.TenantID, &d.KnowledgeBaseID, &d.Title, &d.MimeType, &d.SourceType, &d.ExternalID,
				&d.SourceURI, &d.CurrentVersionID, &d.Metadata, &created, &updated,
				&vID, &vTenant, &vDoc, &vNum, &vHash, &vKey, &vSize, &vStatus); err != nil {
				return err
			}
			d.Metadata = nonNil(d.Metadata)
			d.CreatedAt, d.UpdatedAt = &created, &updated
			item := ports.DocumentListing{Document: d}
			if vID != nil {
				item.Version = &domain.DocumentVersion{ID: *vID, TenantID: *vTenant, DocumentID: *vDoc, Version: *vNum,
					ContentHash: *vHash, StorageKey: *vKey, SizeBytes: *vSize, Status: domain.VersionStatus(*vStatus)}
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func (r *Repository) RenameDocument(ctx context.Context, tc domain.TenantContext, id domain.ID, title string) (domain.Document, error) {
	title = strings.TrimSpace(title)
	if n := utf8.RuneCountInString(title); n < 1 || n > 500 {
		return domain.Document{}, domain.InvalidArgument("The title must have 1 to 500 characters.")
	}
	var doc domain.Document
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		doc, err = scanDocument(tx.QueryRow(ctx,
			"UPDATE documents AS d SET title = $3, updated_at = now() WHERE d.tenant_id = $1 AND d.id = $2 RETURNING "+docColumns,
			tc.TenantID, id, title))
		return err
	})
	if isNoRows(err) {
		return doc, domain.NotFound("Document does not exist.")
	}
	return doc, err
}

func (r *Repository) CreateVersion(ctx context.Context, tc domain.TenantContext, in ports.CreateVersionInput) (domain.DocumentVersion, error) {
	var v domain.DocumentVersion
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var one int
		err := tx.QueryRow(ctx, "SELECT 1 FROM documents WHERE tenant_id = $1 AND id = $2 FOR UPDATE", tc.TenantID, in.DocumentID).Scan(&one)
		if isNoRows(err) {
			return domain.NotFound("Document does not exist.")
		}
		if err != nil {
			return err
		}
		v, err = scanVersion(tx.QueryRow(ctx,
			"INSERT INTO document_versions (id, tenant_id, document_id, version, content_hash, storage_key, size_bytes) "+
				"SELECT $1, $2, $3, coalesce(max(version), 0) + 1, $4, $5, $6 FROM document_versions WHERE document_id = $3 "+
				"RETURNING "+versionColumns,
			domain.NewID(), tc.TenantID, in.DocumentID, in.ContentHash, in.StorageKey, in.SizeBytes))
		return err
	})
	return v, err
}

func (r *Repository) GetVersion(ctx context.Context, tc domain.TenantContext, id domain.ID) (domain.DocumentVersion, error) {
	var v domain.DocumentVersion
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		v, err = scanVersion(tx.QueryRow(ctx, "SELECT "+versionColumns+" FROM document_versions WHERE tenant_id = $1 AND id = $2", tc.TenantID, id))
		return err
	})
	if isNoRows(err) {
		return v, domain.NotFound("Document version does not exist.")
	}
	return v, err
}

func (r *Repository) GetCurrentVersion(ctx context.Context, tc domain.TenantContext, documentID domain.ID) (*domain.DocumentVersion, error) {
	var out *domain.DocumentVersion
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		v, err := scanVersion(tx.QueryRow(ctx,
			"SELECT v.id, v.tenant_id, v.document_id, v.version, v.content_hash, v.storage_key, v.size_bytes, v.status "+
				"FROM documents d JOIN document_versions v ON v.id = d.current_version_id WHERE d.tenant_id = $1 AND d.id = $2",
			tc.TenantID, documentID))
		if isNoRows(err) {
			return nil
		}
		if err == nil {
			out = &v
		}
		return err
	})
	return out, err
}

func (r *Repository) MarkVersionFailed(ctx context.Context, tc domain.TenantContext, versionID domain.ID) error {
	return r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE document_versions SET status = 'failed' WHERE tenant_id = $1 AND id = $2", tc.TenantID, versionID)
		return err
	})
}
