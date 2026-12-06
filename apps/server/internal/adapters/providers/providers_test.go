package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"docmind/server/internal/domain"
)

func client(t *testing.T, h http.HandlerFunc) *HTTPClient {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewHTTPClient("test", srv.URL, map[string]string{"Authorization": "Bearer k"}, 5*time.Second, 2)
	c.Backoff = time.Millisecond
	return c
}

func TestOpenAIEmbeddingsSortsAndValidates(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("path %s auth %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["dimensions"] == nil {
			t.Errorf("dimensions not sent: %v", body)
		}
		fmt.Fprint(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
	})
	e := &OpenAIEmbeddings{HTTP: c, ProviderName: "openai", ModelName: "m", Dim: 2, SendDimensions: true}
	v, err := e.EmbedDocuments(context.Background(), []string{"a", "b"})
	if err != nil || v[0][0] != 1 || v[1][1] != 1 {
		t.Fatalf("v = %v, err = %v", v, err)
	}
	e.Dim = 3
	if _, err := e.EmbedDocuments(context.Background(), []string{"a", "b"}); !domain.HasKind(err, "InvalidArgument") {
		t.Fatalf("wrong dimension accepted: %v", err)
	}
}

func TestRetriesThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `{"embeddings":[[1,2]]}`)
	})
	e := &OllamaEmbeddings{HTTP: c, ModelName: "bge-m3", Dim: 2}
	if _, err := e.EmbedQuery(context.Background(), "x"); err != nil || calls.Load() != 3 {
		t.Fatalf("err = %v, calls = %d", err, calls.Load())
	}
}

func TestErrorMapping(t *testing.T) {
	status := 400
	c := client(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); fmt.Fprint(w, "bad model") })
	chat := &OpenAIChat{HTTP: c, ProviderName: "openai"}
	_, err := chat.Generate(context.Background(), nil, domain.GenerationParams{Model: "m"})
	if !domain.HasKind(err, "InvalidArgument") || !strings.Contains(err.Error(), "bad model") {
		t.Fatalf("400: %v", err)
	}
	status = 401
	_, err = chat.Generate(context.Background(), nil, domain.GenerationParams{Model: "m"})
	if !domain.HasKind(err, "ProviderUnavailable") {
		t.Fatalf("401: %v", err)
	}
}

func TestOpenAIStream(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] != true || body["stream_options"] == nil {
			t.Errorf("payload = %v", body)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Olá\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\" mundo\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	var text strings.Builder
	var usage *domain.TokenUsage
	err := (&OpenAIChat{HTTP: c, ProviderName: "openai"}).Stream(context.Background(), nil, domain.GenerationParams{Model: "m"}, func(d domain.GenerationDelta) error {
		text.WriteString(d.Text)
		if d.Usage != nil {
			usage = d.Usage
		}
		return nil
	})
	if err != nil || text.String() != "Olá mundo" || usage == nil || usage.OutputTokens != 2 {
		t.Fatalf("text %q usage %v err %v", text.String(), usage, err)
	}
}

func TestOllamaStream(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"message":{"content":"a"},"done":false}`)
		fmt.Fprintln(w, `{"message":{"content":"b"},"done":true,"prompt_eval_count":5,"eval_count":2}`)
		fmt.Fprintln(w, `{"message":{"content":"ignored"},"done":false}`)
	})
	var text strings.Builder
	var usage *domain.TokenUsage
	err := (&OllamaChat{HTTP: c}).Stream(context.Background(), nil, domain.GenerationParams{Model: "m"}, func(d domain.GenerationDelta) error {
		text.WriteString(d.Text)
		if d.Usage != nil {
			usage = d.Usage
		}
		return nil
	})
	if err != nil || text.String() != "ab" || usage == nil || usage.InputTokens != 5 {
		t.Fatalf("text %q usage %v err %v", text.String(), usage, err)
	}
}

func TestHashingEmbeddings(t *testing.T) {
	h := NewHashingEmbeddings("", 0)
	a, _ := h.EmbedQuery(context.Background(), "Ação rápida")
	b, _ := h.EmbedQuery(context.Background(), "acao RAPIDA")
	if len(a) != 256 {
		t.Fatalf("dimension %d", len(a))
	}
	var norm, dot float64
	for i := range a {
		norm += float64(a[i] * a[i])
		dot += float64(a[i] * b[i])
	}
	if norm < 0.999 || norm > 1.001 || dot < 0.999 {
		t.Fatalf("norm %f dot %f: accents and case must not matter", norm, dot)
	}
}

func TestExtractiveLLM(t *testing.T) {
	prompt := "Fontes:\n\n<source id=\"1\" document=\"a\">\nPrimeira frase. Segunda frase.\n</source>\n\n<source id=\"2\" document=\"b\">\nOutra fonte aqui!\n</source>\n\nPergunta: x"
	g, err := NewExtractiveLLM().Generate(context.Background(), []domain.Message{{Role: domain.MessageUser, Content: prompt}}, domain.GenerationParams{})
	if err != nil || g.Text != "Primeira frase. [1] Outra fonte aqui! [2]" {
		t.Fatalf("text %q err %v", g.Text, err)
	}
}

func TestExtractiveLLMPicksRelevantSentence(t *testing.T) {
	prompt := "Fontes:\n\n<source id=\"1\" document=\"rh\">\n# Manual de RH\n\n## Férias\nCada colaborador tem 30 dias de férias por ano.\n\n" +
		"## Reembolso\nDespesas de viagem são reembolsadas em até 10 dias úteis.\n</source>\n\n" +
		"<source id=\"2\" document=\"viagens\">\n# Política de viagens\nPassagens devem ser compradas com 15 dias de antecedência.\n</source>\n\n" +
		"Pergunta: Qual é o prazo de reembolso das despesas de viagem?"
	g, err := NewExtractiveLLM().Generate(context.Background(), []domain.Message{{Role: domain.MessageUser, Content: prompt}}, domain.GenerationParams{})
	want := "Despesas de viagem são reembolsadas em até 10 dias úteis. [1]"
	if err != nil || g.Text != want {
		t.Fatalf("text %q err %v, want %q", g.Text, err, want)
	}
}

func TestExtractiveLLMOffTopicQuestion(t *testing.T) {
	prompt := "Fontes:\n\n<source id=\"1\" document=\"rh\">\nCada colaborador tem 30 dias de férias por ano.\n</source>\n\nPergunta: Qual a capital da Austrália?"
	g, err := NewExtractiveLLM().Generate(context.Background(), []domain.Message{{Role: domain.MessageUser, Content: prompt}}, domain.GenerationParams{})
	if err != nil || g.Text != "" {
		t.Fatalf("text %q err %v, want empty (not found)", g.Text, err)
	}
}
