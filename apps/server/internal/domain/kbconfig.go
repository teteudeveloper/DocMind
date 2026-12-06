package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
)

// Allowed values of the knowledge base configuration.
var (
	ChunkStrategies = []string{"tokens", "recursive", "markdown", "sentence"}
	RetrieverNames  = []string{RetrieverDense, RetrieverLexical, RetrieverFuzzy, RetrieverBM25}
	QueryTransforms = []string{"none", "rewrite", "multi_query", "hyde"}
	FusionNames     = []string{"rrf", "weighted"}
	Languages       = []string{"pt", "en"}
)

type ChunkingConfig struct {
	Strategy      string `json:"strategy"`
	MaxTokens     int    `json:"max_tokens"`
	OverlapTokens int    `json:"overlap_tokens"`
	Tokenizer     string `json:"tokenizer"`
}

type EmbeddingsConfig struct {
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Dimension int    `json:"dimension"`
	BatchSize int    `json:"batch_size"`
}

// CacheKey identifies the provider instance built from this configuration.
func (c EmbeddingsConfig) CacheKey() string {
	return fmt.Sprintf("%s|%s|%d", c.Provider, c.Model, c.Dimension)
}

type FusionConfig struct {
	Strategy string             `json:"strategy"`
	K        float64            `json:"k"`
	Weights  map[string]float64 `json:"weights"`
}

type RerankConfig struct {
	Enabled    bool   `json:"enabled"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Candidates int    `json:"candidates"`
	TopN       int    `json:"top_n"`
}

type RetrievalConfig struct {
	Retrievers       []string     `json:"retrievers"`
	TopKPerRetriever int          `json:"top_k_per_retriever"`
	Fusion           FusionConfig `json:"fusion"`
	Rerank           RerankConfig `json:"rerank"`
	QueryTransform   string       `json:"query_transform"`
	HNSWEfSearch     int          `json:"hnsw_ef_search"`
}

type GenerationConfig struct {
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	Temperature      float64 `json:"temperature"`
	MaxContextTokens int     `json:"max_context_tokens"`
	MaxOutputTokens  int     `json:"max_output_tokens"`
	Prompt           string  `json:"prompt"`
	RequireCitations bool    `json:"require_citations"`
}

// CacheKey identifies the provider instance built from this configuration.
func (c GenerationConfig) CacheKey() string { return c.Provider }

// KnowledgeBaseConfig is the per-base configuration: language, chunking, embeddings, retrieval
// and generation.
type KnowledgeBaseConfig struct {
	Language   string           `json:"language"`
	Chunking   ChunkingConfig   `json:"chunking"`
	Embeddings EmbeddingsConfig `json:"embeddings"`
	Retrieval  RetrievalConfig  `json:"retrieval"`
	Generation GenerationConfig `json:"generation"`
}

// DefaultKnowledgeBaseConfig returns the built-in defaults.
func DefaultKnowledgeBaseConfig() KnowledgeBaseConfig {
	return KnowledgeBaseConfig{
		Language:   "pt",
		Chunking:   ChunkingConfig{Strategy: "markdown", MaxTokens: 512, OverlapTokens: 64, Tokenizer: "BAAI/bge-m3"},
		Embeddings: EmbeddingsConfig{Provider: "ollama", Model: "bge-m3", Dimension: 1024, BatchSize: 32},
		Retrieval: RetrievalConfig{
			Retrievers:       []string{RetrieverDense, RetrieverLexical},
			TopKPerRetriever: 50,
			Fusion:           FusionConfig{Strategy: "rrf", K: 60, Weights: map[string]float64{}},
			Rerank:           RerankConfig{Provider: "sentence-transformers", Model: "BAAI/bge-reranker-v2-m3", Candidates: 50, TopN: 8},
			QueryTransform:   "none",
			HNSWEfSearch:     100,
		},
		Generation: GenerationConfig{
			Provider: "ollama", Model: "qwen3:8b", Temperature: 0.1, MaxContextTokens: 6000,
			MaxOutputTokens: 1024, Prompt: "answer_with_citations", RequireCitations: true,
		},
	}
}

// Validate checks every range and allowed value.
func (c KnowledgeBaseConfig) Validate() error {
	var problems []string
	check := func(ok bool, format string, args ...any) {
		if !ok {
			problems = append(problems, fmt.Sprintf(format, args...))
		}
	}
	check(slices.Contains(Languages, c.Language), "language must be one of %v", Languages)
	ch := c.Chunking
	check(slices.Contains(ChunkStrategies, ch.Strategy), "chunking.strategy must be one of %v", ChunkStrategies)
	check(ch.MaxTokens >= 16 && ch.MaxTokens <= 8192, "chunking.max_tokens must be between 16 and 8192")
	check(ch.OverlapTokens >= 0, "chunking.overlap_tokens must be 0 or more")
	check(ch.OverlapTokens < ch.MaxTokens, "chunking.overlap_tokens must be smaller than max_tokens")
	em := c.Embeddings
	check(em.Provider != "", "embeddings.provider must not be empty")
	check(em.Model != "", "embeddings.model must not be empty")
	check(em.Dimension >= 1 && em.Dimension <= 4000, "embeddings.dimension must be between 1 and 4000")
	check(em.BatchSize >= 1 && em.BatchSize <= 2048, "embeddings.batch_size must be between 1 and 2048")
	r := c.Retrieval
	check(len(r.Retrievers) > 0, "retrieval.retrievers needs at least one retriever")
	for _, name := range r.Retrievers {
		check(slices.Contains(RetrieverNames, name), "retrieval.retrievers: unknown retriever '%s'", name)
	}
	check(r.TopKPerRetriever >= 1 && r.TopKPerRetriever <= 1000, "retrieval.top_k_per_retriever must be between 1 and 1000")
	check(slices.Contains(FusionNames, r.Fusion.Strategy), "retrieval.fusion.strategy must be one of %v", FusionNames)
	check(r.Fusion.K > 0, "retrieval.fusion.k must be greater than 0")
	check(r.Rerank.Candidates >= 1 && r.Rerank.Candidates <= 500, "retrieval.rerank.candidates must be between 1 and 500")
	check(r.Rerank.TopN >= 1 && r.Rerank.TopN <= 100, "retrieval.rerank.top_n must be between 1 and 100")
	check(slices.Contains(QueryTransforms, r.QueryTransform), "retrieval.query_transform must be one of %v", QueryTransforms)
	check(r.HNSWEfSearch >= 1 && r.HNSWEfSearch <= 1000, "retrieval.hnsw_ef_search must be between 1 and 1000")
	g := c.Generation
	check(g.Provider != "", "generation.provider must not be empty")
	check(g.Model != "", "generation.model must not be empty")
	check(g.Temperature >= 0 && g.Temperature <= 2, "generation.temperature must be between 0 and 2")
	check(g.MaxContextTokens >= 256, "generation.max_context_tokens must be 256 or more")
	check(g.MaxOutputTokens >= 16, "generation.max_output_tokens must be 16 or more")
	check(g.Prompt != "", "generation.prompt must not be empty")
	if len(problems) > 0 {
		return InvalidArgument("Invalid knowledge base configuration: %s.", joinProblems(problems))
	}
	return nil
}

func joinProblems(p []string) string {
	var b bytes.Buffer
	for i, s := range p {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(s)
	}
	return b.String()
}

// ReindexMode is what a configuration change requires.
type ReindexMode string

const (
	ReindexNone       ReindexMode = "none"
	ReindexEmbeddings ReindexMode = "embeddings"
	ReindexFull       ReindexMode = "full"
)

// RequiresReindex returns the reindex mode a change from c to next requires.
func (c KnowledgeBaseConfig) RequiresReindex(next KnowledgeBaseConfig) ReindexMode {
	if c.Chunking != next.Chunking || c.Language != next.Language {
		return ReindexFull
	}
	a, b := c.Embeddings, next.Embeddings
	a.BatchSize, b.BatchSize = 0, 0
	if a != b {
		return ReindexEmbeddings
	}
	return ReindexNone
}

// ResolveKnowledgeBaseConfig merges the server default and a partial override over the built-in
// defaults, rejects unknown fields and validates the result.
func ResolveKnowledgeBaseConfig(serverDefault, override map[string]any) (KnowledgeBaseConfig, error) {
	base, err := toMap(DefaultKnowledgeBaseConfig())
	if err != nil {
		return KnowledgeBaseConfig{}, err
	}
	merged := DeepMerge(DeepMerge(base, serverDefault), override)
	raw, err := json.Marshal(merged)
	if err != nil {
		return KnowledgeBaseConfig{}, InvalidArgument("Invalid knowledge base configuration: %v.", err)
	}
	return DecodeKnowledgeBaseConfig(raw)
}

// DecodeKnowledgeBaseConfig decodes a full configuration (as stored) and validates it.
func DecodeKnowledgeBaseConfig(raw []byte) (KnowledgeBaseConfig, error) {
	cfg := DefaultKnowledgeBaseConfig()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return KnowledgeBaseConfig{}, InvalidArgument("Invalid knowledge base configuration: %v.", err)
	}
	if cfg.Retrieval.Fusion.Weights == nil {
		cfg.Retrieval.Fusion.Weights = map[string]float64{}
	}
	if err := cfg.Validate(); err != nil {
		return KnowledgeBaseConfig{}, err
	}
	return cfg, nil
}

func toMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	return out, json.Unmarshal(raw, &out)
}

// DeepMerge returns base with override applied. Nested objects merge; other values replace.
func DeepMerge(base, override map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(override))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		ov, okO := v.(map[string]any)
		bv, okB := out[k].(map[string]any)
		if okO && okB {
			out[k] = DeepMerge(bv, ov)
		} else {
			out[k] = v
		}
	}
	return out
}

// Equal reports whether two configurations are identical.
func (c KnowledgeBaseConfig) Equal(o KnowledgeBaseConfig) bool { return reflect.DeepEqual(c, o) }
