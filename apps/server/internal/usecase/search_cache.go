package usecase

import (
	"context"
	"encoding/json"

	"docmind/server/internal/domain"
)

type cachedHit struct {
	ID        string  `json:"id"`
	Score     float64 `json:"score"`
	Retriever string  `json:"retriever"`
}

func searchCacheKey(kb domain.KnowledgeBase, q domain.Query, topK int, rerank bool) string {
	spec := map[string]any{
		"text": q.Text, "language": q.Language, "filters": q.Filters.String(),
		"top_k": topK, "rerank": rerank, "retrieval": kb.Config.Retrieval,
	}
	raw, _ := json.Marshal(spec) // map keys are sorted by encoding/json
	return "search:" + kb.ID.String() + ":" + itoa(kb.Epoch) + ":" + sha256Hex(string(raw))
}

func (u *Search) cacheGet(ctx context.Context, tc domain.TenantContext, key string) ([]domain.ScoredChunk, bool) {
	if u.deps.Cache == nil {
		return nil, false
	}
	raw, ok := u.deps.Cache.Get(ctx, tc, key)
	if !ok {
		return nil, false
	}
	var entries []cachedHit
	if json.Unmarshal(raw, &entries) != nil {
		return nil, false
	}
	ids := make([]domain.ID, 0, len(entries))
	for _, e := range entries {
		id, err := domain.ParseID(e.ID, "id")
		if err != nil {
			return nil, false
		}
		ids = append(ids, id)
	}
	chunks, err := u.deps.Repository.GetChunks(ctx, tc, ids)
	if err != nil || len(chunks) != len(ids) {
		return nil, false
	}
	out := make([]domain.ScoredChunk, len(entries))
	for i, e := range entries {
		out[i] = domain.ScoredChunk{Chunk: chunks[i], Score: e.Score, Rank: i + 1, Retriever: e.Retriever}
	}
	return out, true
}

func (u *Search) cachePut(ctx context.Context, tc domain.TenantContext, key string, results []domain.ScoredChunk) {
	if u.deps.Cache == nil {
		return
	}
	entries := make([]cachedHit, len(results))
	for i, r := range results {
		entries[i] = cachedHit{r.Chunk.ID.String(), r.Score, r.Retriever}
	}
	if raw, err := json.Marshal(entries); err == nil {
		u.deps.Cache.Set(ctx, tc, key, raw, SearchCacheTTL)
	}
}
