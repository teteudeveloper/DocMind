package memory

import (
	"context"
	"math"
	"sort"

	"docmind/server/internal/domain"
	"docmind/server/internal/engine"
	"docmind/server/internal/ports"
)

// VectorIndex is a brute-force cosine index over published chunks.
type VectorIndex struct{ s *Store }

func (v *VectorIndex) EnsureSpace(_ context.Context, tc domain.TenantContext, space domain.EmbeddingSpace) error {
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	d := v.s.tenant(tc.TenantID)
	if _, ok := d.vectors[space.ID]; !ok {
		d.vectors[space.ID] = map[domain.ID][]float32{}
	}
	return nil
}

func (v *VectorIndex) Upsert(_ context.Context, tc domain.TenantContext, space domain.EmbeddingSpace, _ domain.ID, items []ports.VectorItem) error {
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	d := v.s.tenant(tc.TenantID)
	vectors, ok := d.vectors[space.ID]
	if !ok {
		vectors = map[domain.ID][]float32{}
		d.vectors[space.ID] = vectors
	}
	for _, it := range items {
		if len(it.Vector) != space.Dimension {
			return domain.InvalidArgument("Vector has %d dimensions; the space has %d.", len(it.Vector), space.Dimension)
		}
		vectors[it.ChunkID] = append([]float32(nil), it.Vector...)
	}
	return nil
}

func (v *VectorIndex) Search(_ context.Context, tc domain.TenantContext, space domain.EmbeddingSpace, kbID domain.ID, vector []float32, topK int, filter *domain.Filter, _ int) ([]domain.ChunkHit, error) {
	if len(vector) != space.Dimension {
		return nil, domain.InvalidArgument("The query vector has the wrong dimension.")
	}
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	d := v.s.tenant(tc.TenantID)
	hits := make([]domain.ChunkHit, 0)
	for cid, stored := range d.vectors[space.ID] {
		c, ok := d.chunks[cid]
		if !ok || !d.published[cid] || c.KnowledgeBaseID != kbID || !filter.Matches(c.Metadata) {
			continue
		}
		hits = append(hits, domain.ChunkHit{ChunkID: cid, Score: cosine(vector, stored)})
	}
	return topHits(hits, topK), nil
}

func (v *VectorIndex) Count(_ context.Context, tc domain.TenantContext, space domain.EmbeddingSpace, chunkIDs []domain.ID) (int, error) {
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	vectors := v.s.tenant(tc.TenantID).vectors[space.ID]
	n := 0
	for _, id := range chunkIDs {
		if _, ok := vectors[id]; ok {
			n++
		}
	}
	return n, nil
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func topHits(hits []domain.ChunkHit, topK int) []domain.ChunkHit {
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ChunkID.String() < hits[j].ChunkID.String()
	})
	if topK >= 0 && len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

// LexicalIndex is BM25 (k1 = 1.2, b = 0.75) over published chunks.
type LexicalIndex struct{ s *Store }

func (*LexicalIndex) Name() string { return "memory-bm25" }

func (l *LexicalIndex) Search(_ context.Context, tc domain.TenantContext, kbID domain.ID, text string, topK int, filter *domain.Filter, _ string) ([]domain.ChunkHit, error) {
	query := map[string]bool{}
	for _, t := range engine.Terms(text) {
		query[t] = true
	}
	l.s.mu.Lock()
	var corpus []domain.Chunk
	d := l.s.tenant(tc.TenantID)
	for cid, c := range d.chunks {
		if d.published[cid] && c.KnowledgeBaseID == kbID {
			corpus = append(corpus, c)
		}
	}
	l.s.mu.Unlock()
	if len(corpus) == 0 || len(query) == 0 {
		return []domain.ChunkHit{}, nil
	}
	tfs := make([]map[string]int, len(corpus))
	lengths := make([]int, len(corpus))
	total := 0
	df := map[string]int{}
	for i, c := range corpus {
		tf := map[string]int{}
		for _, t := range engine.Terms(c.Text) {
			tf[t]++
			lengths[i]++
		}
		total += lengths[i]
		for t := range query {
			if tf[t] > 0 {
				df[t]++
			}
		}
		tfs[i] = tf
	}
	avg := float64(total) / float64(len(corpus))
	if avg == 0 {
		avg = 1
	}
	n := float64(len(corpus))
	hits := make([]domain.ChunkHit, 0)
	for i, c := range corpus {
		if !filter.Matches(c.Metadata) {
			continue
		}
		score := 0.0
		for t := range query {
			freq := float64(tfs[i][t])
			if freq == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(df[t])+0.5)/(float64(df[t])+0.5))
			score += idf * freq * 2.2 / (freq + 1.2*(0.25+0.75*float64(lengths[i])/avg))
		}
		if score > 0 {
			hits = append(hits, domain.ChunkHit{ChunkID: c.ID, Score: score})
		}
	}
	return topHits(hits, topK), nil
}

var (
	_ ports.VectorIndex  = (*VectorIndex)(nil)
	_ ports.LexicalIndex = (*LexicalIndex)(nil)
)

func (v *VectorIndex) DropSpace(_ context.Context, tc domain.TenantContext, spaceID domain.ID) error {
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	delete(v.s.tenant(tc.TenantID).vectors, spaceID)
	return nil
}
