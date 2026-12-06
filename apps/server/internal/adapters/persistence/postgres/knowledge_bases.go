package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
)

func (r *Repository) CreateKnowledgeBase(ctx context.Context, tc domain.TenantContext, slug, name string, cfg domain.KnowledgeBaseConfig) (domain.KnowledgeBase, error) {
	var kb domain.KnowledgeBase
	spaceID, kbID := domain.NewID(), domain.NewID()
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			"INSERT INTO embedding_spaces (id, tenant_id, provider, model, dimension, version) VALUES ($1, $2, $3, $4, $5, 1)",
			spaceID, tc.TenantID, cfg.Embeddings.Provider, cfg.Embeddings.Model, cfg.Embeddings.Dimension); err != nil {
			return err
		}
		var err error
		kb, err = scanKB(tx.QueryRow(ctx,
			"INSERT INTO knowledge_bases (id, tenant_id, slug, name, language, config, active_embedding_space_id) "+
				"VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING "+kbColumns,
			kbID, tc.TenantID, slug, name, cfg.Language, cfg, spaceID))
		return err
	})
	if isUniqueViolation(err) {
		return kb, domain.Conflict("Knowledge base '%s' already exists.", slug)
	}
	return kb, err
}

func (r *Repository) GetKnowledgeBase(ctx context.Context, tc domain.TenantContext, slug string) (domain.KnowledgeBase, error) {
	var kb domain.KnowledgeBase
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		kb, err = scanKB(tx.QueryRow(ctx, "SELECT "+kbColumns+" FROM knowledge_bases WHERE tenant_id = $1 AND slug = $2", tc.TenantID, slug))
		return err
	})
	if isNoRows(err) {
		return kb, domain.NotFound("Knowledge base '%s' does not exist.", slug)
	}
	return kb, err
}

func (r *Repository) GetKnowledgeBaseByID(ctx context.Context, tc domain.TenantContext, id domain.ID) (domain.KnowledgeBase, error) {
	var kb domain.KnowledgeBase
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		kb, err = scanKB(tx.QueryRow(ctx, "SELECT "+kbColumns+" FROM knowledge_bases WHERE tenant_id = $1 AND id = $2", tc.TenantID, id))
		return err
	})
	if isNoRows(err) {
		return kb, domain.NotFound("Knowledge base does not exist.")
	}
	return kb, err
}

func (r *Repository) ListKnowledgeBases(ctx context.Context, tc domain.TenantContext) ([]domain.KnowledgeBase, error) {
	var out []domain.KnowledgeBase
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT "+kbColumns+" FROM knowledge_bases WHERE tenant_id = $1 ORDER BY slug", tc.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			kb, err := scanKB(rows)
			if err != nil {
				return err
			}
			out = append(out, kb)
		}
		return rows.Err()
	})
	return out, err
}

func (r *Repository) CountDocuments(ctx context.Context, tc domain.TenantContext, kbID domain.ID) (int, error) {
	var n int
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM documents WHERE tenant_id = $1 AND knowledge_base_id = $2", tc.TenantID, kbID).Scan(&n)
	})
	return n, err
}

func (r *Repository) GetUsage(ctx context.Context, tc domain.TenantContext) (domain.TenantUsage, error) {
	var u domain.TenantUsage
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM documents WHERE tenant_id = $1", tc.TenantID).Scan(&u.Documents); err != nil {
			return err
		}
		return tx.QueryRow(ctx,
			"SELECT COALESCE(sum(size_bytes), 0)::bigint FROM document_versions WHERE tenant_id = $1 AND status IN ('indexing', 'published')",
			tc.TenantID).Scan(&u.Bytes)
	})
	return u, err
}

func (r *Repository) GetEmbeddingSpace(ctx context.Context, tc domain.TenantContext, id domain.ID) (domain.EmbeddingSpace, error) {
	var s domain.EmbeddingSpace
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var distance, status string
		err := tx.QueryRow(ctx,
			"SELECT id, tenant_id, provider, model, dimension, version, distance, status FROM embedding_spaces WHERE tenant_id = $1 AND id = $2",
			tc.TenantID, id).Scan(&s.ID, &s.TenantID, &s.Provider, &s.Model, &s.Dimension, &s.Version, &distance, &status)
		s.Distance, s.Status = domain.Distance(distance), domain.SpaceStatus(status)
		return err
	})
	if isNoRows(err) {
		return s, domain.NotFound("Embedding space does not exist.")
	}
	return s, err
}

func (r *Repository) RenameKnowledgeBase(ctx context.Context, tc domain.TenantContext, id domain.ID, name string) (domain.KnowledgeBase, error) {
	var kb domain.KnowledgeBase
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		kb, err = scanKB(tx.QueryRow(ctx,
			"UPDATE knowledge_bases SET name = $3, updated_at = now() WHERE tenant_id = $1 AND id = $2 RETURNING "+kbColumns,
			tc.TenantID, id, name))
		return err
	})
	if isNoRows(err) {
		return kb, domain.NotFound("Knowledge base does not exist.")
	}
	return kb, err
}

func (r *Repository) DeleteKnowledgeBase(ctx context.Context, tc domain.TenantContext, id domain.ID, dryRun bool) (domain.KnowledgeBaseDeletionReport, error) {
	report := domain.KnowledgeBaseDeletionReport{KnowledgeBaseID: id, Executed: !dryRun}
	err := r.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var spaceID domain.ID
		err := tx.QueryRow(ctx, "SELECT active_embedding_space_id FROM knowledge_bases WHERE tenant_id = $1 AND id = $2 FOR UPDATE",
			tc.TenantID, id).Scan(&spaceID)
		if isNoRows(err) {
			return domain.NotFound("Knowledge base does not exist.")
		}
		if err != nil {
			return err
		}
		counts := []struct {
			sql string
			out *int
		}{
			{"SELECT count(*) FROM documents WHERE knowledge_base_id = $1", &report.Documents},
			{"SELECT count(*) FROM document_versions v JOIN documents d ON d.id = v.document_id WHERE d.knowledge_base_id = $1", &report.Versions},
			{"SELECT count(*) FROM chunks WHERE knowledge_base_id = $1", &report.Chunks},
			{"SELECT count(*) FROM chunk_embeddings e JOIN chunks c ON c.id = e.chunk_id WHERE c.knowledge_base_id = $1", &report.Embeddings},
		}
		for _, c := range counts {
			if err := tx.QueryRow(ctx, c.sql, id).Scan(c.out); err != nil {
				return err
			}
		}
		if dryRun {
			return nil
		}
		// Documents, versions, chunks, vectors and jobs go with the base (ON DELETE CASCADE).
		if _, err := tx.Exec(ctx, "DELETE FROM knowledge_bases WHERE id = $1", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM embedding_spaces WHERE id = $1 AND NOT EXISTS "+
			"(SELECT 1 FROM knowledge_bases WHERE active_embedding_space_id = $1)", spaceID)
		return err
	})
	return report, err
}
