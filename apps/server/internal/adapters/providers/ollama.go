package providers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// OllamaEmbeddings calls POST /api/embed.
type OllamaEmbeddings struct {
	HTTP      *HTTPClient
	ModelName string
	Dim       int
}

func (e *OllamaEmbeddings) Provider() string  { return "ollama" }
func (e *OllamaEmbeddings) Model() string     { return e.ModelName }
func (e *OllamaEmbeddings) Dimension() int    { return e.Dim }
func (e *OllamaEmbeddings) MaxBatchSize() int { return 64 }

func (e *OllamaEmbeddings) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	var resp struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := e.HTTP.PostJSON(ctx, "/api/embed", map[string]any{"model": e.ModelName, "input": texts}, &resp); err != nil {
		return nil, err
	}
	if len(resp.Embeddings) != len(texts) {
		return nil, domain.InvalidArgument("Ollama returned a different number of embeddings.")
	}
	for _, v := range resp.Embeddings {
		if len(v) != e.Dim {
			return nil, domain.InvalidArgument("Model '%s' returned %d dimensions; the knowledge base expects %d.", e.ModelName, len(v), e.Dim)
		}
	}
	return resp.Embeddings, nil
}

func (e *OllamaEmbeddings) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	v, err := e.EmbedDocuments(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

// OllamaChat calls POST /api/chat. Think, when set, turns the reasoning of thinking models on or off.
type OllamaChat struct {
	HTTP  *HTTPClient
	Think *bool
}

func (c *OllamaChat) Name() string { return "ollama" }

func (c *OllamaChat) payload(messages []domain.Message, p domain.GenerationParams, stream bool) map[string]any {
	options := map[string]any{"temperature": p.Temperature, "num_predict": p.MaxOutputTokens}
	if len(p.Stop) > 0 {
		options["stop"] = p.Stop
	}
	payload := map[string]any{"model": p.Model, "messages": chatMessages(messages), "stream": stream, "options": options}
	if c.Think != nil {
		payload["think"] = *c.Think
	}
	return payload
}

type ollamaChatResponse struct {
	Model   string `json:"model"`
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Done            bool   `json:"done"`
	DoneReason      string `json:"done_reason"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
}

func (r ollamaChatResponse) usage() domain.TokenUsage {
	return domain.TokenUsage{InputTokens: r.PromptEvalCount, OutputTokens: r.EvalCount}
}

func (c *OllamaChat) Generate(ctx context.Context, messages []domain.Message, p domain.GenerationParams) (domain.Generation, error) {
	var resp ollamaChatResponse
	if err := c.HTTP.PostJSON(ctx, "/api/chat", c.payload(messages, p, false), &resp); err != nil {
		return domain.Generation{}, err
	}
	model := resp.Model
	if model == "" {
		model = p.Model
	}
	return domain.Generation{Text: resp.Message.Content, Model: model, Usage: resp.usage(), FinishReason: resp.DoneReason}, nil
}

func (c *OllamaChat) Stream(ctx context.Context, messages []domain.Message, p domain.GenerationParams, emit func(domain.GenerationDelta) error) error {
	err := c.HTTP.StreamLines(ctx, "/api/chat", c.payload(messages, p, true), func(line string) error {
		if strings.TrimSpace(line) == "" {
			return nil
		}
		var resp ollamaChatResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			return domain.ProviderUnavailable("Ollama sent an invalid stream line: %v", err)
		}
		if resp.Done {
			u := resp.usage()
			if err := emit(domain.GenerationDelta{Text: resp.Message.Content, Usage: &u}); err != nil {
				return err
			}
			return errStop
		}
		if resp.Message.Content != "" {
			return emit(domain.GenerationDelta{Text: resp.Message.Content})
		}
		return nil
	})
	if errors.Is(err, errStop) {
		return nil
	}
	return err
}

var (
	_ ports.EmbeddingProvider = (*OllamaEmbeddings)(nil)
	_ ports.LLMProvider       = (*OllamaChat)(nil)
)
