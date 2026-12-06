package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// Cache lifetimes. The search cache key holds the base epoch: publishing, deleting or reindexing
// bumps it, so an old entry is never read again and needs no sweep.
const (
	EmbeddingCacheTTL = 7 * 24 * time.Hour
	SearchCacheTTL    = 10 * time.Minute
)

// SearchInput is a search request.
type SearchInput struct {
	KnowledgeBase string
	Text          string
	TopK          int
	Filters       map[string]any
	Rerank        *bool // nil: use the configuration of the base
}

// SearchResult is the ranked chunks of a search.
type SearchResult struct {
	KnowledgeBase domain.KnowledgeBase
	Results       []domain.ScoredChunk
	TraceID       string
}

// Search runs retrievers, fusion and optional reranking.
type Search struct{ deps *Deps }

// Execute is the search use case: validate, retrieve, log.
func (u *Search) Execute(ctx context.Context, tc domain.TenantContext, in SearchInput) (SearchResult, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return SearchResult{}, err
	}
	started := time.Now()
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, in.KnowledgeBase)
	if err != nil {
		return SearchResult{}, err
	}
	text, err := u.ValidateText(in.Text)
	if err != nil {
		return SearchResult{}, err
	}
	topK, err := u.ValidateTopK(in.TopK)
	if err != nil {
		return SearchResult{}, err
	}
	filter, err := domain.ParseFilter(in.Filters)
	if err != nil {
		return SearchResult{}, err
	}
	query := domain.Query{Text: text, KnowledgeBaseID: kb.ID, Filters: filter}
	results, err := u.Run(ctx, tc, kb, query, topK, in.Rerank)
	if err != nil {
		return SearchResult{}, err
	}
	u.logQuery(ctx, tc, kb, "search", text, len(results), started, nil)
	return SearchResult{KnowledgeBase: kb, Results: results, TraceID: u.deps.traceID(ctx, tc)}, nil
}

// ValidateText trims the query and checks its length.
func (u *Search) ValidateText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", domain.InvalidArgument("The query must not be empty.")
	}
	if n := len([]rune(text)); n > u.deps.Limits.MaxQueryChars {
		return "", domain.InvalidArgument("The query has %d characters; the limit is %d.", n, u.deps.Limits.MaxQueryChars)
	}
	return text, nil
}

// ValidateTopK checks 1 <= topK <= MaxTopK.
func (u *Search) ValidateTopK(topK int) (int, error) {
	if topK < 1 || topK > u.deps.Limits.MaxTopK {
		return 0, domain.InvalidArgument("top_k must be between 1 and %d.", u.deps.Limits.MaxTopK)
	}
	return topK, nil
}

type retriever struct {
	name    string
	lexical ports.LexicalIndex // nil for dense
}

func (u *Search) retrievers(kb domain.KnowledgeBase) ([]retriever, error) {
	var out []retriever
	for _, name := range kb.Config.Retrieval.Retrievers {
		if name == domain.RetrieverDense {
			out = append(out, retriever{name: name})
			continue
		}
		index, ok := u.deps.LexicalIndexes[name]
		if !ok {
			return nil, domain.InvalidArgument("Retriever '%s' is not configured on this server.", name)
		}
		out = append(out, retriever{name: name, lexical: index})
	}
	return out, nil
}

// Run retrieves, fuses and reranks. It uses the result cache when one is configured.
func (u *Search) Run(ctx context.Context, tc domain.TenantContext, kb domain.KnowledgeBase, query domain.Query, topK int, rerank *bool) ([]domain.ScoredChunk, error) {
	cfg := kb.Config.Retrieval
	useRerank := cfg.Rerank.Enabled
	if rerank != nil {
		useRerank = *rerank
	}
	if useRerank && u.deps.Rerankers == nil {
		return nil, domain.InvalidArgument("Reranking is not configured on this server.")
	}
	retrievers, err := u.retrievers(kb)
	if err != nil {
		return nil, err
	}
	cacheKey := searchCacheKey(kb, query, topK, useRerank)
	if cached, ok := u.cacheGet(ctx, tc, cacheKey); ok {
		return cached, nil
	}

	lists := make([]ports.NamedResults, len(retrievers))
	errs := make([]error, len(retrievers))
	var wg sync.WaitGroup
	for i, r := range retrievers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := u.retrieve(ctx, tc, kb, query, r, cfg.TopKPerRetriever)
			lists[i], errs[i] = ports.NamedResults{Retriever: r.name, Results: res}, err
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}

	candidates := topK
	if useRerank {
		candidates = max(topK, cfg.Rerank.Candidates)
	}
	_, span := u.deps.Tracer.Start(ctx, "fusion", map[string]any{"docmind.retrievers": len(retrievers)})
	fused, err := u.deps.Fusion.Fuse(lists, candidates)
	span.End()
	if err != nil {
		return nil, err
	}
	if useRerank && len(fused) > 0 {
		reranker, err := u.deps.Rerankers(cfg.Rerank)
		if err != nil {
			return nil, err
		}
		rctx, span := u.deps.Tracer.Start(ctx, "rerank", map[string]any{"docmind.candidates": len(fused)})
		fused, err = reranker.Rerank(rctx, query.Text, fused, min(topK, cfg.Rerank.TopN))
		span.End()
		if err != nil {
			return nil, err
		}
	}
	if len(fused) > topK {
		fused = fused[:topK]
	}
	u.cachePut(ctx, tc, cacheKey, fused)
	return fused, nil
}

func (u *Search) retrieve(ctx context.Context, tc domain.TenantContext, kb domain.KnowledgeBase, q domain.Query, r retriever, topK int) ([]domain.ScoredChunk, error) {
	ctx, span := u.deps.Tracer.Start(ctx, "retrieval."+r.name, map[string]any{"docmind.top_k": topK})
	defer span.End()
	var hits []domain.ChunkHit
	if r.lexical == nil {
		space, err := u.deps.Repository.GetEmbeddingSpace(ctx, tc, kb.ActiveEmbeddingSpaceID)
		if err != nil {
			return nil, err
		}
		vector, err := u.embedQuery(ctx, tc, kb, space.ID, q.Text)
		if err != nil {
			return nil, err
		}
		if hits, err = u.deps.VectorIndex.Search(ctx, tc, space, kb.ID, vector, topK, q.Filters, kb.Config.Retrieval.HNSWEfSearch); err != nil {
			return nil, err
		}
	} else {
		language := q.Language
		if language == "" {
			language = kb.Language()
		}
		var err error
		if hits, err = r.lexical.Search(ctx, tc, kb.ID, q.Text, topK, q.Filters, language); err != nil {
			return nil, err
		}
	}
	return u.load(ctx, tc, hits, r.name)
}

func (u *Search) load(ctx context.Context, tc domain.TenantContext, hits []domain.ChunkHit, retrieverName string) ([]domain.ScoredChunk, error) {
	ids := make([]domain.ID, len(hits))
	for i, h := range hits {
		ids[i] = h.ChunkID
	}
	chunks, err := u.deps.Repository.GetChunks(ctx, tc, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[domain.ID]domain.Chunk, len(chunks))
	for _, c := range chunks {
		byID[c.ID] = c
	}
	out := make([]domain.ScoredChunk, 0, len(hits))
	for _, h := range hits {
		if c, ok := byID[h.ChunkID]; ok {
			out = append(out, domain.ScoredChunk{Chunk: c, Score: h.Score, Rank: len(out) + 1, Retriever: retrieverName})
		}
	}
	return out, nil
}

func (u *Search) embedQuery(ctx context.Context, tc domain.TenantContext, kb domain.KnowledgeBase, spaceID domain.ID, text string) ([]float32, error) {
	key := "emb:" + spaceID.String() + ":" + sha256Hex(text)
	if u.deps.Cache != nil {
		if raw, ok := u.deps.Cache.Get(ctx, tc, key); ok {
			var v []float32
			if json.Unmarshal(raw, &v) == nil {
				return v, nil
			}
		}
	}
	provider, err := u.deps.Embeddings(kb.Config.Embeddings)
	if err != nil {
		return nil, err
	}
	vector, err := provider.EmbedQuery(ctx, text)
	if err != nil {
		return nil, err
	}
	if u.deps.Cache != nil {
		if raw, err := json.Marshal(vector); err == nil {
			u.deps.Cache.Set(ctx, tc, key, raw, EmbeddingCacheTTL)
		}
	}
	return vector, nil
}

func (u *Search) logQuery(ctx context.Context, tc domain.TenantContext, kb domain.KnowledgeBase, mode, text string, count int, started time.Time, grounded *bool) {
	sum := sha256.Sum256([]byte(text))
	kbID, principal := kb.ID, tc.PrincipalID
	entry := domain.QueryLogEntry{
		Interface: tc.Interface, Mode: mode, QueryHash: sum[:], ResultCount: count,
		LatencyMS: int(time.Since(started).Milliseconds()), KnowledgeBaseID: &kbID,
		PrincipalID: &principal, Grounded: grounded, TraceID: u.deps.traceID(ctx, tc),
	}
	if u.deps.Limits.StoreQueryText {
		entry.QueryText = &text
	}
	_ = u.deps.AuditLog.RecordQuery(ctx, tc, entry)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func itoa(n int64) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}
