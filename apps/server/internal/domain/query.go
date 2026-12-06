package domain

// Query is a search request against one knowledge base.
type Query struct {
	Text            string
	KnowledgeBaseID ID
	Filters         *Filter
	Language        string
}

type Citation struct {
	Index         int
	DocumentID    ID
	ChunkID       ID
	DocumentTitle string
	Page          *int
	StartOffset   int
	EndOffset     int
}

type TokenUsage struct {
	InputTokens  int
	OutputTokens int
}

func (u TokenUsage) Add(o TokenUsage) TokenUsage {
	return TokenUsage{u.InputTokens + o.InputTokens, u.OutputTokens + o.OutputTokens}
}

type Answer struct {
	Text          string
	Citations     []Citation
	Grounded      bool
	PromptName    string
	PromptVersion string
	Model         string
	Usage         TokenUsage
	TraceID       string
}

// Message roles sent to an LLM.
const (
	MessageSystem    = "system"
	MessageUser      = "user"
	MessageAssistant = "assistant"
)

type Message struct {
	Role    string
	Content string
}

type GenerationParams struct {
	Model           string
	Temperature     float64
	MaxOutputTokens int
	Stop            []string
}

type Generation struct {
	Text         string
	Model        string
	Usage        TokenUsage
	FinishReason string
}

// GenerationDelta is one piece of a streamed generation. Usage is set in the last delta when the
// provider reports it.
type GenerationDelta struct {
	Text  string
	Usage *TokenUsage
}
