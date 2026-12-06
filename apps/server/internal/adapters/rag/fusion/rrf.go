// Package fusion holds the fusion strategies of hybrid retrieval.
package fusion

import (
	"docmind/server/internal/domain"
	"docmind/server/internal/engine"
	"docmind/server/internal/ports"
)

// RRF is Reciprocal Rank Fusion. Ties go to the better rank in the earlier retriever list.
type RRF struct {
	K       float64
	Weights map[string]float64 // retriever name -> weight; missing means 1
}

// NewRRF returns RRF with k = 60.
func NewRRF() *RRF { return &RRF{K: 60} }

func (f *RRF) Name() string { return "rrf" }

func (f *RRF) Fuse(results []ports.NamedResults, topK int) ([]domain.ScoredChunk, error) {
	byID := map[string]domain.Chunk{}
	rankings := make([][]string, len(results))
	weights := make([]float64, len(results))
	for i, list := range results {
		ids := make([]string, len(list.Results))
		for j, item := range list.Results {
			id := item.Chunk.ID.String()
			ids[j] = id
			byID[id] = item.Chunk
		}
		rankings[i] = ids
		weights[i] = 1
		if w, ok := f.Weights[list.Retriever]; ok {
			weights[i] = w
		}
	}
	k := f.K
	if k <= 0 {
		k = 60
	}
	fused, err := engine.RRFFuse(rankings, k, weights, topK)
	if err != nil {
		return nil, domain.InvalidArgument("Fusion failed: %v.", err)
	}
	out := make([]domain.ScoredChunk, len(fused))
	for i, item := range fused {
		out[i] = domain.ScoredChunk{Chunk: byID[item.ID], Score: item.Score, Rank: i + 1, Retriever: domain.RetrieverFusion}
	}
	return out, nil
}

var _ ports.FusionStrategy = (*RRF)(nil)
