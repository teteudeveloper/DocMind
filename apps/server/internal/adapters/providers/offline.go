package providers

import (
	"context"
	"encoding/binary"
	"math"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/crypto/blake2b"

	"docmind/server/internal/domain"
	"docmind/server/internal/engine"
	"docmind/server/internal/ports"
)

// HashingEmbeddings is a deterministic, offline embedding provider (feature hashing). It captures
// word overlap only, not meaning. Use it for tests, CI and demos without a model.
type HashingEmbeddings struct {
	ModelName string
	Dim       int
}

// NewHashingEmbeddings returns the provider; empty model means "hashing-v1", dimension 0 means 256.
func NewHashingEmbeddings(model string, dimension int) *HashingEmbeddings {
	if model == "" {
		model = "hashing-v1"
	}
	if dimension <= 0 {
		dimension = 256
	}
	return &HashingEmbeddings{ModelName: model, Dim: dimension}
}

func (h *HashingEmbeddings) Provider() string  { return "hashing" }
func (h *HashingEmbeddings) Model() string     { return h.ModelName }
func (h *HashingEmbeddings) Dimension() int    { return h.Dim }
func (h *HashingEmbeddings) MaxBatchSize() int { return 1024 }

func (h *HashingEmbeddings) embed(text string) []float32 {
	acc := make([]float64, h.Dim)
	for _, term := range engine.Terms(text) {
		hash, _ := blake2b.New(8, nil)
		hash.Write([]byte(term))
		value := binary.BigEndian.Uint64(hash.Sum(nil))
		sign := -1.0
		if value>>63 == 1 {
			sign = 1.0
		}
		acc[value%uint64(h.Dim)] += sign
	}
	var norm float64
	for _, x := range acc {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	out := make([]float32, h.Dim)
	for i, x := range acc {
		if norm > 0 {
			x /= norm
		}
		out[i] = float32(x)
	}
	return out
}

func (h *HashingEmbeddings) EmbedDocuments(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = h.embed(t)
	}
	return out, nil
}

func (h *HashingEmbeddings) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	return h.embed(text), nil
}

var (
	sourceBlock  = regexp.MustCompile(`(?s)<source id="(\d+)"[^>]*>\n(.*?)\n</source>`)
	questionLine = regexp.MustCompile(`(?m)^(?:Pergunta|Question):\s*(.+)$`)
	sentenceRe   = regexp.MustCompile(`[^.!?…]+[.!?…]*`)
)

// stopwords are frequent words that say nothing about the subject of a question.
var stopwords = map[string]bool{
	"que": true, "qual": true, "quais": true, "como": true, "quando": true, "onde": true, "quem": true,
	"das": true, "dos": true, "para": true, "por": true, "com": true, "uma": true, "sobre": true,
	"the": true, "what": true, "which": true, "how": true, "when": true, "where": true, "who": true,
	"and": true, "for": true, "with": true, "about": true, "does": true,
}

// ExtractiveLLM answers without a model. It reads the <source> blocks of the prompt and picks the
// sentences that share the most terms with the question, each with its [n] citation. When the
// question has content terms and no sentence shares one, it answers NotFound (empty by default, so
// the answer use case replies with the template's not-found text). A question without content
// terms gets the first sentence of the first sources. Markdown headings are never used as answers.
// Use it for tests and demos.
type ExtractiveLLM struct {
	MaxSources int
	NotFound   string
}

// NewExtractiveLLM returns the provider with 2 sources.
func NewExtractiveLLM() *ExtractiveLLM { return &ExtractiveLLM{MaxSources: 2} }

func (*ExtractiveLLM) Name() string { return "extractive" }

type candidate struct {
	source   string
	sentence string
	score    int
}

func (e *ExtractiveLLM) answer(messages []domain.Message) string {
	var parts []string
	for _, m := range messages {
		if m.Role == domain.MessageUser {
			parts = append(parts, m.Content)
		}
	}
	prompt := strings.Join(parts, "\n")
	question := ""
	if all := questionLine.FindAllStringSubmatch(prompt, -1); len(all) > 0 {
		question = all[len(all)-1][1]
	}
	keys := questionKeys(question)

	var firsts, scored []candidate
	for _, match := range sourceBlock.FindAllStringSubmatch(prompt, -1) {
		sentences := sourceSentences(match[2])
		if len(sentences) == 0 {
			continue
		}
		firsts = append(firsts, candidate{source: match[1], sentence: sentences[0]})
		best := candidate{source: match[1]}
		for _, s := range sentences {
			if score := overlap(keys, s); score > best.score {
				best.sentence, best.score = s, score
			}
		}
		if best.score > 0 {
			scored = append(scored, best)
		}
	}

	picked := firsts
	if len(keys) > 0 && len(scored) == 0 {
		picked = nil // the question has a subject and no source talks about it
	}
	if len(scored) > 0 {
		// Stable sort keeps the retrieval order between sentences with the same score.
		sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })
		top := scored[0].score
		picked = nil
		for _, c := range scored {
			if c.score*2 >= top { // drop sentences much weaker than the best one
				picked = append(picked, c)
			}
		}
	}
	var out []string
	for _, c := range picked {
		if len(out) == e.MaxSources {
			break
		}
		out = append(out, c.sentence+" ["+c.source+"]")
	}
	if len(out) == 0 {
		return e.NotFound
	}
	return strings.Join(out, " ")
}

// sourceSentences splits a source into sentences, skipping Markdown headings.
func sourceSentences(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, s := range sentenceRe.FindAllString(line, -1) {
			s = strings.Join(strings.Fields(s), " ")
			if r := []rune(s); len(r) > 300 {
				s = string(r[:300])
			}
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// questionKeys returns the distinct content terms of the question, cut to a 5-rune stem so that
// "reembolso" also matches "reembolsadas".
func questionKeys(question string) []string {
	seen := map[string]bool{}
	var keys []string
	for _, t := range engine.Terms(question) {
		if len([]rune(t)) < 3 || stopwords[t] {
			continue
		}
		if k := stem(t); !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	return keys
}

func stem(term string) string {
	if r := []rune(term); len(r) > 5 {
		return string(r[:5])
	}
	return term
}

// overlap counts how many question keys appear in the sentence.
func overlap(keys []string, sentence string) int {
	if len(keys) == 0 {
		return 0
	}
	have := map[string]bool{}
	for _, t := range engine.Terms(sentence) {
		have[stem(t)] = true
	}
	n := 0
	for _, k := range keys {
		if have[k] {
			n++
		}
	}
	return n
}

func (e *ExtractiveLLM) Generate(_ context.Context, messages []domain.Message, _ domain.GenerationParams) (domain.Generation, error) {
	text := e.answer(messages)
	contents := make([]string, len(messages))
	for i, m := range messages {
		contents[i] = m.Content
	}
	input := 0
	for _, n := range engine.CountTokensBatch(contents) {
		input += n
	}
	usage := domain.TokenUsage{InputTokens: input, OutputTokens: engine.CountTokens(text)}
	return domain.Generation{Text: text, Model: "extractive", Usage: usage, FinishReason: "stop"}, nil
}

func (e *ExtractiveLLM) Stream(ctx context.Context, messages []domain.Message, p domain.GenerationParams, emit func(domain.GenerationDelta) error) error {
	g, _ := e.Generate(ctx, messages, p)
	words := strings.Split(g.Text, " ")
	for i, w := range words {
		d := domain.GenerationDelta{Text: w + " "}
		if i == len(words)-1 {
			d = domain.GenerationDelta{Text: w, Usage: &g.Usage}
		}
		if err := emit(d); err != nil {
			return err
		}
	}
	return nil
}

var (
	_ ports.EmbeddingProvider = (*HashingEmbeddings)(nil)
	_ ports.LLMProvider       = (*ExtractiveLLM)(nil)
)
