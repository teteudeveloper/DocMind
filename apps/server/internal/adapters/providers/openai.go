package providers

import (
	"context"
	"sort"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// OpenAIEmbeddings calls POST /embeddings of an OpenAI-compatible API.
type OpenAIEmbeddings struct {
	HTTP           *HTTPClient
	ProviderName   string
	ModelName      string
	Dim            int
	SendDimensions bool // send "dimensions" so larger models return the base's dimension
}

func (e *OpenAIEmbeddings) Provider() string  { return e.ProviderName }
func (e *OpenAIEmbeddings) Model() string     { return e.ModelName }
func (e *OpenAIEmbeddings) Dimension() int    { return e.Dim }
func (e *OpenAIEmbeddings) MaxBatchSize() int { return 256 }

func (e *OpenAIEmbeddings) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	payload := map[string]any{"model": e.ModelName, "input": texts}
	if e.SendDimensions {
		payload["dimensions"] = e.Dim
	}
	var resp struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := e.HTTP.PostJSON(ctx, "/embeddings", payload, &resp); err != nil {
		return nil, err
	}
	sort.SliceStable(resp.Data, func(i, j int) bool { return resp.Data[i].Index < resp.Data[j].Index })
	if len(resp.Data) != len(texts) {
		return nil, domain.InvalidArgument("%s returned a different number of embeddings.", e.ProviderName)
	}
	out := make([][]float32, len(resp.Data))
	for i, d := range resp.Data {
		if len(d.Embedding) != e.Dim {
			return nil, domain.InvalidArgument("Model '%s' returned vectors with a dimension different from %d.", e.ModelName, e.Dim)
		}
		out[i] = d.Embedding
	}
	return out, nil
}

func (e *OpenAIEmbeddings) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	v, err := e.EmbedDocuments(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

// OpenAIChat calls POST /chat/completions of an OpenAI-compatible API.
type OpenAIChat struct {
	HTTP         *HTTPClient
	ProviderName string
}

func (c *OpenAIChat) Name() string { return c.ProviderName }

func chatMessages(messages []domain.Message) []map[string]string {
	out := make([]map[string]string, len(messages))
	for i, m := range messages {
		out[i] = map[string]string{"role": m.Role, "content": m.Content}
	}
	return out
}

func (c *OpenAIChat) payload(messages []domain.Message, p domain.GenerationParams, stream bool) map[string]any {
	payload := map[string]any{
		"model": p.Model, "messages": chatMessages(messages), "temperature": p.Temperature,
		"max_tokens": p.MaxOutputTokens, "stream": stream,
	}
	if len(p.Stop) > 0 {
		payload["stop"] = p.Stop
	}
	if stream {
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	return payload
}

type openAIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func (u *openAIUsage) toDomain() *domain.TokenUsage {
	if u == nil {
		return nil
	}
	return &domain.TokenUsage{InputTokens: u.PromptTokens, OutputTokens: u.CompletionTokens}
}

func (c *OpenAIChat) Generate(ctx context.Context, messages []domain.Message, p domain.GenerationParams) (domain.Generation, error) {
	var resp struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *openAIUsage `json:"usage"`
	}
	if err := c.HTTP.PostJSON(ctx, "/chat/completions", c.payload(messages, p, false), &resp); err != nil {
		return domain.Generation{}, err
	}
	g := domain.Generation{Model: resp.Model}
	if g.Model == "" {
		g.Model = p.Model
	}
	if len(resp.Choices) > 0 {
		g.Text, g.FinishReason = resp.Choices[0].Message.Content, resp.Choices[0].FinishReason
	}
	if u := resp.Usage.toDomain(); u != nil {
		g.Usage = *u
	}
	return g, nil
}

func (c *OpenAIChat) Stream(ctx context.Context, messages []domain.Message, p domain.GenerationParams, emit func(domain.GenerationDelta) error) error {
	return c.HTTP.StreamLines(ctx, "/chat/completions", c.payload(messages, p, true), func(line string) error {
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *openAIUsage `json:"usage"`
		}
		ok, err := ParseSSEData(line, &chunk)
		if err != nil {
			return domain.ProviderUnavailable("%s sent an invalid stream event: %v", c.ProviderName, err)
		}
		if !ok {
			return nil
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				if err := emit(domain.GenerationDelta{Text: ch.Delta.Content}); err != nil {
					return err
				}
			}
		}
		if u := chunk.Usage.toDomain(); u != nil {
			return emit(domain.GenerationDelta{Usage: u})
		}
		return nil
	})
}

var (
	_ ports.EmbeddingProvider = (*OpenAIEmbeddings)(nil)
	_ ports.LLMProvider       = (*OpenAIChat)(nil)
)
