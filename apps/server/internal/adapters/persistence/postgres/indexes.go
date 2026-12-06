package postgres

import (
	"context"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

var (
	_ ports.VectorIndex  = (*VectorIndex)(nil)
	_ ports.LexicalIndex = (*LexicalIndex)(nil)
)

var distanceOperator = map[domain.Distance]string{
	domain.DistanceCosine: "<=>",
	domain.DistanceL2:     "<->",
	domain.DistanceDot:    "<#>",
}

// vectorType returns vector(N) up to 2000 dimensions and halfvec(N) above (HNSW limit).
func vectorType(dimension int) (string, error) {
	if dimension < 1 || dimension > 4000 {
		return "", domain.InvalidArgument("Unsupported vector dimension %d.", dimension)
	}
	if dimension <= 2000 {
		return fmt.Sprintf("vector(%d)", dimension), nil
	}
	return fmt.Sprintf("halfvec(%d)", dimension), nil
}

func scoreSQL(distance domain.Distance, expression string) string {
	if distance == domain.DistanceCosine {
		return "1 - (" + expression + ")"
	}
	return "-(" + expression + ")" // L2: smaller is better; DOT: <#> is the negative inner product
}

// VectorIndex is the pgvector VectorIndex.
type VectorIndex struct{ db *DB }

func NewVectorIndex(db *DB) *VectorIndex { return &VectorIndex{db: db} }

func (v *VectorIndex) EnsureSpace(ctx context.Context, tc domain.TenantContext, space domain.EmbeddingSpace) error {
	distance := space.Distance
	if distance == "" {
		distance = domain.DistanceCosine
	}
	return v.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT docmind_ensure_space_index($1, $2, $3)", space.ID, space.Dimension, string(distance))
		return err
	})
}

func (v *VectorIndex) Upsert(ctx context.Context, tc domain.TenantContext, space domain.EmbeddingSpace, kbID domain.ID, items []ports.VectorItem) error {
	for _, it := range items {
		if len(it.Vector) != space.Dimension {
			return domain.InvalidArgument("Vector has %d dimensions; the space has %d.", len(it.Vector), space.Dimension)
		}
	}
	return v.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		for _, it := range items {
			batch.Queue("INSERT INTO chunk_embeddings (chunk_id, embedding_space_id, tenant_id, knowledge_base_id, embedding) "+
				"VALUES ($1, $2, $3, $4, $5::vector) ON CONFLICT (chunk_id, embedding_space_id) DO UPDATE SET embedding = EXCLUDED.embedding",
				it.ChunkID, space.ID, tc.TenantID, kbID, pgvector.NewVector(it.Vector))
		}
		return tx.SendBatch(ctx, batch).Close()
	})
}

func (v *VectorIndex) Search(ctx context.Context, tc domain.TenantContext, space domain.EmbeddingSpace, kbID domain.ID, vector []float32, topK int, filter *domain.Filter, efSearch int) ([]domain.ChunkHit, error) {
	if len(vector) != space.Dimension {
		return nil, domain.InvalidArgument("The query vector has the wrong dimension.")
	}
	vtype, err := vectorType(space.Dimension)
	if err != nil {
		return nil, err
	}
	distance := space.Distance
	if distance == "" {
		distance = domain.DistanceCosine
	}
	op, ok := distanceOperator[distance]
	if !ok {
		return nil, domain.InvalidArgument("Unsupported distance '%s'.", distance)
	}
	distExpr := fmt.Sprintf("(e.embedding::%s) %s $1::vector::%s", vtype, op, vtype)
	params := &sqlParams{start: 5}
	where, err := filterSQL(filter, params, "c.metadata")
	if err != nil {
		return nil, err
	}
	topK = max(topK, 0)
	query := fmt.Sprintf("SELECT e.chunk_id, %s AS score FROM chunk_embeddings e JOIN chunks c ON c.id = e.chunk_id "+
		"WHERE e.embedding_space_id = $2 AND e.knowledge_base_id = $3 AND e.tenant_id = $4 AND c.is_published AND %s "+
		"ORDER BY %s LIMIT %d", scoreSQL(distance, distExpr), where, distExpr, topK)
	args := append([]any{pgvector.NewVector(vector), space.ID, kbID, tc.TenantID}, params.values...)
	var hits []domain.ChunkHit
	err = v.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL hnsw.ef_search = %d", max(efSearch, topK, 1))); err != nil {
			return err
		}
		if filter != nil {
			if _, err := tx.Exec(ctx, "SET LOCAL hnsw.iterative_scan = relaxed_order"); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		hits, err = collectHits(rows)
		return err
	})
	// relaxed_order may return slightly unordered rows.
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits, err
}

func (v *VectorIndex) Count(ctx context.Context, tc domain.TenantContext, space domain.EmbeddingSpace, chunkIDs []domain.ID) (int, error) {
	var n int
	err := v.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM chunk_embeddings WHERE embedding_space_id = $1 AND chunk_id = ANY($2::uuid[])",
			space.ID, idStrings(chunkIDs)).Scan(&n)
	})
	return n, err
}

func collectHits(rows pgx.Rows) ([]domain.ChunkHit, error) {
	defer rows.Close()
	var hits []domain.ChunkHit
	for rows.Next() {
		var h domain.ChunkHit
		if err := rows.Scan(&h.ChunkID, &h.Score); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// LexicalIndex is full-text search with unaccent and stemming. Query terms combine with OR.
type LexicalIndex struct{ db *DB }

func NewLexicalIndex(db *DB) *LexicalIndex { return &LexicalIndex{db: db} }

func (l *LexicalIndex) Name() string { return "tsvector" }

func (l *LexicalIndex) Search(ctx context.Context, tc domain.TenantContext, kbID domain.ID, text string, topK int, filter *domain.Filter, language string) ([]domain.ChunkHit, error) {
	params := &sqlParams{start: 5}
	where, err := filterSQL(filter, params, "c.metadata")
	if err != nil {
		return nil, err
	}
	// The query text goes through the same configuration as the chunks (stemming, unaccent);
	// its lexemes are then OR-ed in a 'simple' tsquery.
	query := fmt.Sprintf("WITH q AS (SELECT to_tsquery('simple', array_to_string(ARRAY("+
		"SELECT quote_literal(l) FROM unnest(tsvector_to_array(to_tsvector($1::text::regconfig, $2))) AS l), ' | ')) AS query) "+
		"SELECT c.id AS chunk_id, ts_rank_cd(c.tsv, q.query)::float8 AS score FROM chunks c, q "+
		"WHERE q.query::text <> '' AND c.knowledge_base_id = $3 AND c.tenant_id = $4 "+
		"AND c.is_published AND c.tsv @@ q.query AND %s ORDER BY score DESC, c.id LIMIT %d", where, max(topK, 0))
	args := append([]any{TextSearchConfig(language), text, kbID, tc.TenantID}, params.values...)
	var hits []domain.ChunkHit
	err = l.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		hits, err = collectHits(rows)
		return err
	})
	return hits, err
}

func (v *VectorIndex) DropSpace(ctx context.Context, tc domain.TenantContext, spaceID domain.ID) error {
	return v.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT docmind_drop_space_index($1)", spaceID)
		return err
	})
}
