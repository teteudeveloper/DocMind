package bootstrap

import (
	"sync"

	"docmind/server/internal/adapters/providers"
	"docmind/server/internal/domain"
	"docmind/server/internal/platform/config"
	"docmind/server/internal/ports"
)

// Providers builds model adapters from knowledge base configurations. It shares one HTTP client
// per provider and one adapter per configuration.
type Providers struct {
	cfg        config.Providers
	mu         sync.Mutex
	clients    map[string]*providers.HTTPClient
	embeddings map[string]ports.EmbeddingProvider
	llms       map[string]ports.LLMProvider
}

// NewProviders returns the provider registry.
func NewProviders(cfg config.Providers) *Providers {
	return &Providers{
		cfg: cfg, clients: map[string]*providers.HTTPClient{},
		embeddings: map[string]ports.EmbeddingProvider{}, llms: map[string]ports.LLMProvider{},
	}
}

// Names lists every provider name the registry knows, by kind.
func (p *Providers) Names() (embeddings, llms []string) {
	embeddings = []string{"ollama", "hashing"}
	llms = []string{"ollama", "extractive"}
	for name := range p.cfg.Compatible {
		embeddings = append(embeddings, name)
		llms = append(llms, name)
	}
	return embeddings, llms
}

// client returns the shared HTTP client of a provider. The caller holds p.mu.
func (p *Providers) client(name string) (*providers.HTTPClient, error) {
	if c, ok := p.clients[name]; ok {
		return c, nil
	}
	var c *providers.HTTPClient
	if name == "ollama" {
		c = providers.NewHTTPClient("ollama", p.cfg.Ollama.BaseURL, nil, p.cfg.Ollama.Timeout, p.cfg.Retries)
	} else if cc, ok := p.cfg.Compatible[name]; ok {
		headers := map[string]string{}
		if cc.APIKey != "" {
			headers["Authorization"] = "Bearer " + cc.APIKey
		}
		c = providers.NewHTTPClient(name, cc.BaseURL, headers, cc.Timeout, p.cfg.Retries)
	} else {
		return nil, domain.InvalidArgument("Provider '%s' is not configured.", name)
	}
	p.clients[name] = c
	return c, nil
}

// Embeddings returns the embedding provider of a configuration.
func (p *Providers) Embeddings(cfg domain.EmbeddingsConfig) (ports.EmbeddingProvider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := cfg.CacheKey()
	if e, ok := p.embeddings[key]; ok {
		return e, nil
	}
	var e ports.EmbeddingProvider
	switch cfg.Provider {
	case "hashing":
		e = providers.NewHashingEmbeddings(cfg.Model, cfg.Dimension)
	case "ollama":
		c, err := p.client("ollama")
		if err != nil {
			return nil, err
		}
		e = &providers.OllamaEmbeddings{HTTP: c, ModelName: cfg.Model, Dim: cfg.Dimension}
	default:
		c, err := p.client(cfg.Provider)
		if err != nil {
			return nil, err
		}
		e = &providers.OpenAIEmbeddings{
			HTTP: c, ProviderName: cfg.Provider, ModelName: cfg.Model, Dim: cfg.Dimension,
			SendDimensions: p.cfg.Compatible[cfg.Provider].EmbeddingDimensions,
		}
	}
	p.embeddings[key] = e
	return e, nil
}

// LLM returns the language model provider of a configuration.
func (p *Providers) LLM(cfg domain.GenerationConfig) (ports.LLMProvider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := cfg.CacheKey()
	if l, ok := p.llms[key]; ok {
		return l, nil
	}
	var l ports.LLMProvider
	switch cfg.Provider {
	case "extractive":
		l = providers.NewExtractiveLLM()
	case "ollama":
		c, err := p.client("ollama")
		if err != nil {
			return nil, err
		}
		l = &providers.OllamaChat{HTTP: c, Think: p.cfg.Ollama.Think}
	default:
		c, err := p.client(cfg.Provider)
		if err != nil {
			return nil, err
		}
		l = &providers.OpenAIChat{HTTP: c, ProviderName: cfg.Provider}
	}
	p.llms[key] = l
	return l, nil
}
