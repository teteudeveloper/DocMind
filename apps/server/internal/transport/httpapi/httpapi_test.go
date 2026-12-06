package httpapi_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"docmind/server/internal/domain"
	"docmind/server/internal/testkit"
	"docmind/server/internal/transport/httpapi"
	"docmind/server/internal/worker"
)

type client struct {
	t   *testing.T
	srv *httptest.Server
	key string
}

func (c *client) do(method, path string, body io.Reader, contentType string) *http.Response {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.srv.URL+path, body)
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.srv.Client().Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (c *client) json(method, path string, in any, wantStatus int, out any) {
	c.t.Helper()
	var body io.Reader
	if in != nil {
		data, _ := json.Marshal(in)
		body = bytes.NewReader(data)
	}
	resp := c.do(method, path, body, "application/json")
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("decode %s: %v", data, err)
		}
	}
}

func setup(t *testing.T) (*testkit.Env, *client) {
	e := testkit.New(t)
	h := httpapi.New(httpapi.Options{UseCases: e.Runtime.UseCases, Tenants: e.Runtime.Tenants, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return e, &client{t: t, srv: srv, key: e.Key}
}

func TestHealthAndAuth(t *testing.T) {
	_, c := setup(t)
	var live map[string]string
	c.json("GET", "/api/health/live", nil, 200, &live)
	if live["status"] != "ok" || live["native_backend"] == "" {
		t.Fatalf("live = %v", live)
	}
	anon := &client{t: t, srv: c.srv}
	resp := anon.do("GET", "/v1/knowledge-bases", nil, "")
	if resp.StatusCode != 401 || resp.Header.Get("WWW-Authenticate") != "Bearer" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("status %d headers %v", resp.StatusCode, resp.Header)
	}
	bad := &client{t: t, srv: c.srv, key: "dm_000000000000_wrong"}
	var p map[string]any
	bad.json("GET", "/api/v1/knowledge-bases", nil, 401, &p)
	if p["code"] != "unauthenticated" {
		t.Fatalf("problem = %v", p)
	}
}

func TestFullFlow(t *testing.T) {
	e, c := setup(t)
	var kb map[string]any
	c.json("POST", "/api/v1/knowledge-bases", map[string]any{"slug": "rh", "name": "RH"}, 201, &kb)
	if kb["language"] != "pt" || kb["config"] == nil {
		t.Fatalf("kb = %v", kb)
	}
	c.json("POST", "/v1/knowledge-bases", map[string]any{"slug": "rh", "name": "RH"}, 409, nil)
	c.json("POST", "/v1/knowledge-bases", map[string]any{"slug": "x", "name": "X", "extra": 1}, 422, nil)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "manual.md")
	fw.Write([]byte("# Férias\n\nCada colaborador tem direito a trinta dias de férias por ano.\n"))
	mw.WriteField("metadata", `{"area":"rh"}`)
	mw.Close()
	resp := c.do("POST", "/api/v1/knowledge-bases/rh/documents", &buf, mw.FormDataContentType())
	var ingest struct {
		Job        struct{ ID, Status string }
		DocumentID string `json:"document_id"`
	}
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 202 {
		t.Fatalf("ingest: %d %s", resp.StatusCode, data)
	}
	json.Unmarshal(data, &ingest)
	if _, err := worker.New(e.Runtime.UseCases, nil, worker.Options{}).RunUntilIdle(t.Context()); err != nil {
		t.Fatal(err)
	}
	var job map[string]any
	c.json("GET", "/api/v1/jobs/"+ingest.Job.ID, nil, 200, &job)
	if job["status"] != "succeeded" {
		t.Fatalf("job = %v", job)
	}

	var docs []map[string]any
	c.json("GET", "/api/v1/knowledge-bases/rh/documents?limit=10&offset=0", nil, 200, &docs)
	if len(docs) != 1 || docs[0]["status"] != "published" {
		t.Fatalf("docs = %v", docs)
	}
	var renamed map[string]any
	c.json("PATCH", "/api/v1/knowledge-bases/rh/documents/"+ingest.DocumentID, map[string]any{"title": "Política de férias"}, 200, &renamed)
	if renamed["title"] != "Política de férias" {
		t.Fatalf("renamed = %v", renamed)
	}
	var doc map[string]any
	c.json("GET", "/api/v1/knowledge-bases/rh/documents/"+ingest.DocumentID+"?include_text=true", nil, 200, &doc)
	if !strings.Contains(doc["text"].(string), "trinta dias") {
		t.Fatalf("doc = %v", doc)
	}

	var found struct{ Results []map[string]any }
	c.json("POST", "/api/v1/knowledge-bases/rh/search", map[string]any{"query": "dias de férias", "top_k": 3, "filters": map[string]any{"area": "rh"}}, 200, &found)
	if len(found.Results) == 0 || found.Results[0]["rank"].(float64) != 1 {
		t.Fatalf("search = %v", found)
	}

	var ans map[string]any
	c.json("POST", "/api/v1/knowledge-bases/rh/query", map[string]any{"question": "Quantos dias de férias?"}, 200, &ans)
	if ans["grounded"] != true || len(ans["citations"].([]any)) == 0 {
		t.Fatalf("answer = %v", ans)
	}

	body, _ := json.Marshal(map[string]any{"question": "Quantos dias de férias?", "stream": true})
	sresp := c.do("POST", "/api/v1/knowledge-bases/rh/query", bytes.NewReader(body), "application/json")
	if !strings.HasPrefix(sresp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("content type %q", sresp.Header.Get("Content-Type"))
	}
	var events []string
	sc := bufio.NewScanner(sresp.Body)
	for sc.Scan() {
		if ev, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			events = append(events, ev)
		}
	}
	if len(events) < 3 || events[0] != "delta" || events[len(events)-2] != "citations" || events[len(events)-1] != "done" {
		t.Fatalf("events = %v", events)
	}
	// An unknown base fails before the stream starts: a normal problem response.
	c.json("POST", "/api/v1/knowledge-bases/nope/query", map[string]any{"question": "x", "stream": true}, 404, nil)

	var usage map[string]any
	c.json("GET", "/api/v1/usage", nil, 200, &usage)
	if usage["documents"].(float64) != 1 {
		t.Fatalf("usage = %v", usage)
	}
	var events2 []map[string]any
	c.json("GET", "/api/v1/audit-events?limit=5", nil, 200, &events2)
	if len(events2) == 0 {
		t.Fatal("no audit events")
	}

	var preview map[string]any
	c.json("DELETE", "/api/v1/knowledge-bases/rh/documents/"+ingest.DocumentID, nil, 200, &preview)
	if preview["executed"] != false {
		t.Fatalf("preview = %v", preview)
	}
	c.json("DELETE", "/api/v1/knowledge-bases/rh/documents/"+ingest.DocumentID+"?confirm=true", nil, 200, &preview)
	if preview["executed"] != true {
		t.Fatalf("delete = %v", preview)
	}
}

func TestReaderCannotWrite(t *testing.T) {
	e, c := setup(t)
	_, key, _ := e.AddTenant(t, "acme", domain.RoleReader)
	reader := &client{t: t, srv: c.srv, key: key}
	var p map[string]any
	reader.json("POST", "/v1/knowledge-bases", map[string]any{"slug": "rh", "name": "RH"}, 403, &p)
	if p["code"] != "forbidden" {
		t.Fatalf("problem = %v", p)
	}
}

func TestRenameAndDeleteKnowledgeBase(t *testing.T) {
	e, c := setup(t)
	c.json("POST", "/api/v1/knowledge-bases", map[string]any{"slug": "rh", "name": "RH"}, 201, nil)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "manual.md")
	fw.Write([]byte("# Férias\n\nCada colaborador tem direito a trinta dias de férias por ano.\n"))
	mw.Close()
	if resp := c.do("POST", "/api/v1/knowledge-bases/rh/documents", &buf, mw.FormDataContentType()); resp.StatusCode != 202 {
		t.Fatalf("ingest: %d", resp.StatusCode)
	}
	if _, err := worker.New(e.Runtime.UseCases, nil, worker.Options{}).RunUntilIdle(t.Context()); err != nil {
		t.Fatal(err)
	}

	var kb map[string]any
	c.json("PATCH", "/api/v1/knowledge-bases/rh", map[string]any{"name": "  Recursos Humanos  "}, 200, &kb)
	if kb["name"] != "Recursos Humanos" || kb["slug"] != "rh" || kb["document_count"].(float64) != 1 {
		t.Fatalf("renamed = %v", kb)
	}
	c.json("PATCH", "/api/v1/knowledge-bases/rh", map[string]any{"name": "   "}, 422, nil)
	c.json("PATCH", "/api/v1/knowledge-bases/nope", map[string]any{"name": "X"}, 404, nil)

	var report map[string]any
	c.json("DELETE", "/api/v1/knowledge-bases/rh", nil, 200, &report)
	will := report["will_delete"].(map[string]any)
	if report["executed"] != false || will["documents"].(float64) != 1 || will["chunks"].(float64) < 1 {
		t.Fatalf("preview = %v", report)
	}
	c.json("GET", "/api/v1/knowledge-bases/rh", nil, 200, nil) // the preview deletes nothing

	c.json("DELETE", "/api/v1/knowledge-bases/rh?confirm=true", nil, 200, &report)
	if report["executed"] != true {
		t.Fatalf("delete = %v", report)
	}
	c.json("GET", "/api/v1/knowledge-bases/rh", nil, 404, nil)
	c.json("POST", "/api/v1/knowledge-bases/rh/search", map[string]any{"query": "férias"}, 404, nil)
	var usage map[string]any
	c.json("GET", "/api/v1/usage", nil, 200, &usage)
	if usage["documents"].(float64) != 0 {
		t.Fatalf("usage = %v", usage)
	}
	// The slug is free again, and the new base starts empty.
	c.json("POST", "/api/v1/knowledge-bases", map[string]any{"slug": "rh", "name": "RH"}, 201, &kb)
	if kb["document_count"].(float64) != 0 {
		t.Fatalf("recreated = %v", kb)
	}
	var found struct{ Results []map[string]any }
	c.json("POST", "/api/v1/knowledge-bases/rh/search", map[string]any{"query": "férias"}, 200, &found)
	if len(found.Results) != 0 {
		t.Fatalf("old chunks still found: %v", found)
	}
}

func TestWriterCannotRenameOrDeleteKnowledgeBase(t *testing.T) {
	e, c := setup(t)
	_, key, _ := e.AddTenant(t, "acme", domain.RoleWriter)
	writer := &client{t: t, srv: c.srv, key: key}
	writer.json("PATCH", "/api/v1/knowledge-bases/rh", map[string]any{"name": "X"}, 403, nil)
	writer.json("DELETE", "/api/v1/knowledge-bases/rh?confirm=true", nil, 403, nil)
}
