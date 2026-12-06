package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
)

func (r *Repository) PublishVersion(ctx context.Context, tc domain.TenantContext, versionID domain.ID) error {
	return r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var documentID domain.ID
		err := tx.QueryRow(ctx, "SELECT document_id FROM document_versions WHERE tenant_id = $1 AND id = $2", tc.TenantID, versionID).Scan(&documentID)
		if isNoRows(err) {
			return domain.NotFound("Document version does not exist.")
		}
		if err != nil {
			return err
		}
		var docID, kbID domain.ID
		var old *domain.ID
		if err := tx.QueryRow(ctx, "SELECT id, current_version_id, knowledge_base_id FROM documents WHERE tenant_id = $1 AND id = $2 FOR UPDATE",
			tc.TenantID, documentID).Scan(&docID, &old, &kbID); err != nil {
			return err
		}
		type stmt struct {
			sql  string
			args []any
		}
		var stmts []stmt
		if old != nil && *old != versionID {
			stmts = append(stmts,
				stmt{"UPDATE chunks SET is_published = false WHERE document_version_id = $1", []any{*old}},
				stmt{"UPDATE document_versions SET status = 'superseded' WHERE id = $1", []any{*old}})
		}
		stmts = append(stmts,
			stmt{"UPDATE chunks SET is_published = true WHERE document_version_id = $1", []any{versionID}},
			stmt{"UPDATE document_versions SET status = 'published', published_at = now() WHERE id = $1", []any{versionID}},
			stmt{"UPDATE documents SET current_version_id = $1, updated_at = now() WHERE id = $2", []any{versionID, docID}},
			stmt{"UPDATE knowledge_bases SET epoch = epoch + 1, updated_at = now() WHERE id = $1", []any{kbID}})
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Repository) DeleteDocument(ctx context.Context, tc domain.TenantContext, id domain.ID, dryRun bool) (domain.DeletionReport, []string, error) {
	var keys []string
	var chunks, embeddings int
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var kbID domain.ID
		err := tx.QueryRow(ctx, "SELECT knowledge_base_id FROM documents WHERE tenant_id = $1 AND id = $2 FOR UPDATE", tc.TenantID, id).Scan(&kbID)
		if isNoRows(err) {
			return domain.NotFound("Document does not exist.")
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT storage_key FROM document_versions WHERE document_id = $1", id)
		if err != nil {
			return err
		}
		keys, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM chunks WHERE document_id = $1", id).Scan(&chunks); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM chunk_embeddings e JOIN chunks c ON c.id = e.chunk_id WHERE c.document_id = $1",
			id).Scan(&embeddings); err != nil {
			return err
		}
		if dryRun {
			return nil
		}
		if _, err := tx.Exec(ctx, "DELETE FROM documents WHERE id = $1", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE knowledge_bases SET epoch = epoch + 1 WHERE id = $1", kbID)
		return err
	})
	if err != nil {
		return domain.DeletionReport{}, nil, err
	}
	return domain.DeletionReport{DocumentID: id, Versions: len(keys), Chunks: chunks, Embeddings: embeddings,
		StoredObjects: len(keys), Executed: !dryRun}, keys, nil
}
