package usecase

import (
	"context"
	"regexp"
	"strings"
	"time"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

var (
	citationRE = regexp.MustCompile(`\[(\d{1,3})\]`)
	spacesRE   = regexp.MustCompile(`[ \t]{2,}`)
)

// QueryInput is a question to a knowledge base.
type QueryInput struct {
	KnowledgeBase string
	Question      string
	TopK          int // 0: rerank.top_n of the base
	Filters       map[string]any
	Language      string // "": the language of the base
}

// AnswerEvent is streamed by AnswerQuery.Stream: a text delta, or the final answer.
type AnswerEvent struct {
	Delta    string
	Final    *domain.Answer
	Replaced bool // the final text differs from the streamed text
}

// AnswerQuery answers questions with citations.
type AnswerQuery struct {
	deps   *Deps
	search *Search
}

type prepared struct {
	kb       domain.KnowledgeBase
	query    domain.Query
	context  []domain.ScoredChunk
	template ports.PromptTemplate
	messages []domain.Message
	params   domain.GenerationParams
	started  time.Time
}

// Execute returns the final answer.
func (u *AnswerQuery) Execute(ctx context.Context, tc domain.TenantContext, in QueryInput) (domain.Answer, error) {
	var final *domain.Answer
	err := u.run(ctx, tc, in, false, func(e AnswerEvent) error {
		if e.Final != nil {
			final = e.Final
		}
		return nil
	})
	if err != nil {
		return domain.Answer{}, err
	}
	return *final, nil
}

// Stream emits text deltas and then the final answer. Validation errors are returned before the
// first emit, so an interface can still answer with an HTTP error.
func (u *AnswerQuery) Stream(ctx context.Context, tc domain.TenantContext, in QueryInput, emit func(AnswerEvent) error) error {
	return u.run(ctx, tc, in, true, emit)
}

// NormalizeLanguage maps pt-BR and friends to the prompt languages.
func NormalizeLanguage(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "pt", "pt-br", "pt_br":
		return "pt"
	case "en", "en-us", "en-gb":
		return "en"
	}
	return strings.ToLower(strings.TrimSpace(lang))
}

func (u *AnswerQuery) prepare(ctx context.Context, tc domain.TenantContext, in QueryInput) (prepared, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return prepared{}, err
	}
	started := time.Now()
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, in.KnowledgeBase)
	if err != nil {
		return prepared{}, err
	}
	cfg := kb.Config
	lang := NormalizeLanguage(in.Language)
	if lang == "" {
		lang = cfg.Language
	}
	text, err := u.search.ValidateText(in.Question)
	if err != nil {
		return prepared{}, err
	}
	filter, err := domain.ParseFilter(in.Filters)
	if err != nil {
		return prepared{}, err
	}
	topK := in.TopK
	if topK == 0 {
		topK = cfg.Retrieval.Rerank.TopN
	}
	if topK, err = u.search.ValidateTopK(topK); err != nil {
		return prepared{}, err
	}
	query := domain.Query{Text: text, KnowledgeBaseID: kb.ID, Filters: filter, Language: lang}
	actx, span := u.deps.Tracer.Start(ctx, "query_analysis", map[string]any{"docmind.language": lang})
	results, err := u.search.Run(actx, tc, kb, query, topK, nil)
	span.End()
	if err != nil {
		return prepared{}, err
	}
	context := AssembleContext(results, cfg.Generation.MaxContextTokens)
	tpl, err := u.deps.Prompts.Get(ctx, cfg.Generation.Prompt, lang, "")
	if err != nil {
		return prepared{}, err
	}
	messages := []domain.Message{
		{Role: domain.MessageSystem, Content: tpl.System},
		{Role: domain.MessageUser, Content: RenderUser(tpl, FormatSources(context), query.Text)},
	}
	params := domain.GenerationParams{Model: cfg.Generation.Model, Temperature: cfg.Generation.Temperature, MaxOutputTokens: cfg.Generation.MaxOutputTokens}
	return prepared{kb, query, context, tpl, messages, params, started}, nil
}

func (u *AnswerQuery) run(ctx context.Context, tc domain.TenantContext, in QueryInput, streaming bool, emit func(AnswerEvent) error) error {
	p, err := u.prepare(ctx, tc, in)
	if err != nil {
		return err
	}
	gen := p.kb.Config.Generation
	var usage domain.TokenUsage
	model := gen.Model
	var rawText string
	if len(p.context) == 0 {
		rawText = p.template.NotFoundAnswer
		if streaming {
			if err := emit(AnswerEvent{Delta: rawText}); err != nil {
				return err
			}
		}
	} else {
		llm, err := u.deps.LLMs(gen)
		if err != nil {
			return err
		}
		gctx, span := u.deps.Tracer.Start(ctx, "llm_generation", map[string]any{"gen_ai.request.model": gen.Model, "docmind.adapter": llm.Name()})
		if streaming {
			var b strings.Builder
			err = llm.Stream(gctx, p.messages, p.params, func(d domain.GenerationDelta) error {
				if d.Usage != nil {
					usage = *d.Usage
				}
				if d.Text == "" {
					return nil
				}
				b.WriteString(d.Text)
				return emit(AnswerEvent{Delta: d.Text})
			})
			rawText = b.String()
		} else {
			var g domain.Generation
			g, err = llm.Generate(gctx, p.messages, p.params)
			rawText, usage = g.Text, g.Usage
			if g.Model != "" {
				model = g.Model
			}
		}
		span.End()
		if err != nil {
			return err
		}
	}
	_, span := u.deps.Tracer.Start(ctx, "response_validation", nil)
	v := ValidateAnswer(rawText, p.context, p.template, gen.RequireCitations)
	span.SetAttribute("docmind.grounded", v.Grounded)
	if len(v.RemovedIndexes) > 0 {
		span.AddEvent("citations.removed", map[string]any{"count": len(v.RemovedIndexes)})
	}
	span.End()
	answer := domain.Answer{
		Text: v.Text, Citations: v.Citations, Grounded: v.Grounded,
		PromptName: p.template.Name, PromptVersion: p.template.Version,
		Model: model, Usage: usage, TraceID: u.deps.traceID(ctx, tc),
	}
	grounded := answer.Grounded
	u.search.logQuery(ctx, tc, p.kb, "query", p.query.Text, len(p.context), p.started, &grounded)
	return emit(AnswerEvent{Final: &answer, Replaced: v.Text != rawText})
}
