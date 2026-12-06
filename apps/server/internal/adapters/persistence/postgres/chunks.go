package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
)

func (r *Repository) SaveChunks(ctx context.Context, tc domain.TenantContext, version domain.DocumentVersion, drafts []domain.ChunkDraft, language string) ([]domain.Chunk, error) {
	config := TextSearchConfig(language)
	var out []domain.Chunk
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var kbID domain.ID
		var docMeta map[string]any
		err := tx.QueryRow(ctx, "SELECT knowledge_base_id, metadata FROM documents WHERE tenant_id = $1 AND id = $2",
			tc.TenantID, version.DocumentID).Scan(&kbID, &docMeta)
		if isNoRows(err) {
			return domain.NotFound("Document does not exist.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM chunks WHERE tenant_id = $1 AND document_version_id = $2", tc.TenantID, version.ID); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for _, d := range drafts {
			meta := map[string]any{}
			for k, v := range docMeta {
				meta[k] = v
			}
			for k, v := range d.Metadata {
				meta[k] = v
			}
			batch.Queue("INSERT INTO chunks (id, tenant_id, knowledge_base_id, document_id, document_version_id, ordinal, text, "+
				"token_count, page, start_offset, end_offset, section, metadata, tsv) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,"+
				"to_tsvector($14::text::regconfig, coalesce($12, '') || ' ' || $7))",
				domain.NewID(), tc.TenantID, kbID, version.DocumentID, version.ID, d.Ordinal, d.Text, d.TokenCount,
				d.Page, d.StartOffset, d.EndOffset, d.Section, meta, config)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT "+chunkColumns+" FROM chunks c JOIN documents d ON d.id = c.document_id "+
			"WHERE c.tenant_id = $1 AND c.document_version_id = $2 ORDER BY c.ordinal", tc.TenantID, version.ID)
		if err != nil {
			return err
		}
		out, err = collectChunks(rows)
		return err
	})
	return out, err
}

func (r *Repository) GetChunks(ctx context.Context, tc domain.TenantContext, ids []domain.ID) ([]domain.Chunk, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var found []domain.Chunk
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+chunkColumns+" FROM chunks c JOIN documents d ON d.id = c.document_id "+
			"WHERE c.tenant_id = $1 AND c.id = ANY($2::uuid[])", tc.TenantID, idStrings(ids))
		if err != nil {
			return err
		}
		found, err = collectChunks(rows)
		return err
	})
	if err != nil {
		return nil, err
	}
	byID := make(map[domain.ID]domain.Chunk, len(found))
	for _, c := range found {
		byID[c.ID] = c
	}
	out := make([]domain.Chunk, 0, len(ids))
	for _, id := range ids {
		if c, ok := byID[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *Repository) ListChunks(ctx context.Context, tc domain.TenantContext, versionID domain.ID) ([]domain.Chunk, error) {
	var out []domain.Chunk
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+chunkColumns+" FROM chunks c JOIN documents d ON d.id = c.document_id "+
			"WHERE c.tenant_id = $1 AND c.document_version_id = $2 ORDER BY c.ordinal", tc.TenantID, versionID)
		if err != nil {
			return err
		}
		out, err = collectChunks(rows)
		return err
	})
	return out, err
}
