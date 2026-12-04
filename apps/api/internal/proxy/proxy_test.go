package proxy

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func upstream(t *testing.T, name string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream", name)
		w.Header().Set("X-Seen-Path", r.URL.Path)
		w.Header().Set("X-Seen-Auth", r.Header.Get("Authorization"))
		w.Header().Set("X-Seen-Server", r.Header.Get(HeaderServer))
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(s.Close)
	return s
}

func newProxy(t *testing.T, def string, allowed ...string) http.Handler {
	t.Helper()
	u, _ := url.Parse(def)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return http.StripPrefix("/api", New(u, allowed, log))
}

func do(h http.Handler, path string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestForwardsToDefaultWithoutPrefix(t *testing.T) {
	api := upstream(t, "default")
	w := do(newProxy(t, api.URL), "/api/v1/knowledge-bases", map[string]string{"Authorization": "Bearer k"})
	if w.Code != 200 || w.Header().Get("X-Upstream") != "default" {
		t.Fatalf("status %d upstream %q", w.Code, w.Header().Get("X-Upstream"))
	}
	if got := w.Header().Get("X-Seen-Path"); got != "/v1/knowledge-bases" {
		t.Fatalf("caminho repassado %q", got)
	}
	if got := w.Header().Get("X-Seen-Auth"); got != "Bearer k" {
		t.Fatalf("Authorization repassado %q", got)
	}
}

func TestRoutesByHeaderAndStripsIt(t *testing.T) {
	def, other := upstream(t, "default"), upstream(t, "other")
	w := do(newProxy(t, def.URL, other.URL), "/api/health/live", map[string]string{HeaderServer: other.URL})
	if w.Header().Get("X-Upstream") != "other" {
		t.Fatalf("foi para %q", w.Header().Get("X-Upstream"))
	}
	if w.Header().Get("X-Seen-Server") != "" {
		t.Fatal("o cabeçalho X-Vrag-Server não deveria chegar à API")
	}
}

func TestRejectsOtherServersWithoutAllowList(t *testing.T) {
	def, other := upstream(t, "default"), upstream(t, "other")
	h := newProxy(t, def.URL)
	for _, s := range []string{other.URL, "http://169.254.169.254", "http://127.0.0.1:22"} {
		if w := do(h, "/api/x", map[string]string{HeaderServer: s}); w.Code != http.StatusBadRequest {
			t.Fatalf("%s sem lista de permitidos: status %d", s, w.Code)
		}
	}
	if w := do(h, "/api/x", map[string]string{HeaderServer: def.URL}); w.Code != 200 {
		t.Fatalf("o servidor padrão sempre é permitido: status %d", w.Code)
	}
}

func TestAllowList(t *testing.T) {
	def, other := upstream(t, "default"), upstream(t, "other")
	h := newProxy(t, def.URL, "http://somente-este:1")
	if w := do(h, "/api/x", map[string]string{HeaderServer: other.URL}); w.Code != http.StatusBadRequest {
		t.Fatalf("servidor fora da lista: status %d", w.Code)
	}
	if w := do(h, "/api/x", map[string]string{HeaderServer: def.URL}); w.Code != 200 {
		t.Fatalf("o servidor padrão sempre é permitido: status %d", w.Code)
	}
	if w := do(h, "/api/x", map[string]string{HeaderServer: "http://x/../etc"}); w.Code != http.StatusBadRequest {
		t.Fatalf("endereço inválido: status %d", w.Code)
	}
}

func TestRejectsOversizedBody(t *testing.T) {
	api := upstream(t, "default")
	r := httptest.NewRequest(http.MethodPost, "/api/v1/knowledge-bases/kb/documents", strings.NewReader("x"))
	r.ContentLength = MaxBody + 1
	w := httptest.NewRecorder()
	newProxy(t, api.URL).ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", w.Code)
	}
}

func TestBadGatewayAsProblemJSON(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	w := do(newProxy(t, down.URL), "/api/health/live", nil)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Header().Get("Content-Type"), "problem+json") {
		t.Fatalf("status %d content-type %q", w.Code, w.Header().Get("Content-Type"))
	}
}

// O primeiro evento do SSE precisa chegar antes de a API terminar a resposta.
func TestStreamsSSEWithoutBuffering(t *testing.T) {
	release := make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: delta\ndata: {\"text\":\"Olá\"}\n\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, "event: done\ndata: {}\n\n")
	}))
	defer api.Close()
	defer close(release)

	front := httptest.NewServer(newProxy(t, api.URL))
	defer front.Close()
	res, err := http.Get(front.URL + "/api/v1/knowledge-bases/kb/query")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	first := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(res.Body).ReadString('\n')
		first <- line
	}()
	select {
	case line := <-first:
		if line != "event: delta\n" {
			t.Fatalf("primeira linha %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("o evento ficou preso no proxy (sem flush)")
	}
}
