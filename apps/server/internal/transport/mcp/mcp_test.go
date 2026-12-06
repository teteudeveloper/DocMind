package mcp_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"docmind/server/internal/domain"
	"docmind/server/internal/testkit"
	"docmind/server/internal/transport/mcp"
	"docmind/server/internal/usecase"
	"docmind/server/internal/worker"
)

const manual = "# Férias\n\nCada colaborador tem direito a trinta dias de férias por ano.\n\n" +
	"## Reembolso\n\nDespesas de viagem são reembolsadas em até dez dias úteis.\n"

type fixture struct {
	env   *testkit.Env
	srv   *mcp.Server
	http  *httptest.Server
	docID domain.ID
	jobID domain.ID
}

func setup(t *testing.T) *fixture {
	t.Helper()
	e := testkit.New(t)
	uc := e.Runtime.UseCases
	ctx := context.Background()
	if _, err := uc.KnowledgeBases.Create(ctx, e.TC, "rh", "RH", nil); err != nil {
		t.Fatal(err)
	}
	res, err := uc.Ingestion.Submit(ctx, e.TC, usecase.SubmitInput{KnowledgeBase: "rh", Raw: domain.RawDocument{Filename: "manual.md", Data: []byte(manual)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.New(uc, nil, worker.Options{}).RunUntilIdle(ctx); err != nil {
		t.Fatal(err)
	}
	s := mcp.NewServer(uc, e.Runtime.Tenants, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := httptest.NewServer(s.HTTPHandler())
	t.Cleanup(h.Close)
	return &fixture{env: e, srv: s, http: h, docID: res.Document.ID, jobID: res.Job.ID}
}

type rpcResponse struct {
	ID     json.RawMessage `json:"id"`
	Result map[string]any  `json:"result"`
	Error  *struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	} `json:"error"`
}

func (f *fixture) post(t *testing.T, key string, body string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("POST", f.http.URL+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := f.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

var nextID = 0

func (f *fixture) call(t *testing.T, method string, params any) rpcResponse {
	t.Helper()
	nextID++
	msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": method, "params": params})
	resp, data := f.post(t, f.env.Key, string(msg))
	if resp.StatusCode != 200 {
		t.Fatalf("%s: status %d: %s", method, resp.StatusCode, data)
	}
	var out rpcResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return out
}

func (f *fixture) tool(t *testing.T, name string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	r := f.call(t, "tools/call", map[string]any{"name": name, "arguments": args})
	if r.Error != nil {
		t.Fatalf("%s: rpc error %+v", name, r.Error)
	}
	isError := r.Result["isError"].(bool)
	if isError {
		var payload map[string]any
		text := r.Result["content"].([]any)[0].(map[string]any)["text"].(string)
		json.Unmarshal([]byte(text), &payload)
		return payload, true
	}
	return r.Result["structuredContent"].(map[string]any), false
}

func TestInitializeAndLists(t *testing.T) {
	f := setup(t)
	r := f.call(t, "initialize", map[string]any{"protocolVersion": "2025-03-26", "clientInfo": map[string]any{"name": "test", "version": "1"}})
	if r.Result["protocolVersion"] != "2025-03-26" || r.Result["serverInfo"].(map[string]any)["name"] != "docmind" {
		t.Fatalf("initialize = %v", r.Result)
	}
	resp, _ := f.post(t, f.env.Key, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if resp.StatusCode != 202 {
		t.Fatalf("notification status %d", resp.StatusCode)
	}
	tools := f.call(t, "tools/list", nil).Result["tools"].([]any)
	var names []string
	for _, tl := range tools {
		m := tl.(map[string]any)
		names = append(names, m["name"].(string))
		if m["inputSchema"] == nil || m["annotations"].(map[string]any)["readOnlyHint"] != true {
			t.Fatalf("tool %v", m)
		}
	}
	want := "docmind_list_knowledge_bases,docmind_search,docmind_query,docmind_get_document,docmind_get_ingestion_status"
	if strings.Join(names, ",") != want {
		t.Fatalf("tools = %v", names)
	}
	if res := f.call(t, "resources/list", nil).Result["resources"].([]any); len(res) != 1 || res[0].(map[string]any)["uri"] != "docmind://kb/rh" {
		t.Fatalf("resources = %v", res)
	}
	if tpl := f.call(t, "resources/templates/list", nil).Result["resourceTemplates"].([]any); len(tpl) != 2 {
		t.Fatalf("templates = %v", tpl)
	}
	if p := f.call(t, "prompts/list", nil).Result["prompts"].([]any); len(p) != 2 {
		t.Fatalf("prompts = %v", p)
	}
	got := f.call(t, "prompts/get", map[string]any{"name": "docmind_answer_with_citations", "arguments": map[string]string{"knowledge_base": "rh", "question": "Férias?"}})
	if got.Error != nil || !strings.Contains(got.Result["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string), "docmind_search") {
		t.Fatalf("prompt = %+v", got)
	}
	bad := f.call(t, "prompts/get", map[string]any{"name": "docmind_answer_with_citations", "arguments": map[string]string{"knowledge_base": "rh"}})
	if bad.Error == nil || bad.Error.Code != -32602 || bad.Error.Data["code"] != "invalid_argument" {
		t.Fatalf("missing argument = %+v", bad)
	}
	if r := f.call(t, "nope", nil); r.Error == nil || r.Error.Code != -32601 {
		t.Fatalf("unknown method = %+v", r)
	}
}

func TestTools(t *testing.T) {
	f := setup(t)
	kbs, isErr := f.tool(t, "docmind_list_knowledge_bases", map[string]any{})
	if isErr || len(kbs["knowledge_bases"].([]any)) != 1 {
		t.Fatalf("list = %v", kbs)
	}
	found, isErr := f.tool(t, "docmind_search", map[string]any{"knowledge_base": "rh", "query": "reembolso de despesas de viagem", "top_k": 3})
	results := found["results"].([]any)
	if isErr || len(results) == 0 {
		t.Fatalf("search = %v", found)
	}
	first := results[0].(map[string]any)
	if !strings.HasPrefix(first["resource_uri"].(string), "docmind://kb/rh/documents/") || first["rank"].(float64) != 1 {
		t.Fatalf("hit = %v", first)
	}
	ans, isErr := f.tool(t, "docmind_query", map[string]any{"knowledge_base": "rh", "question": "Quantos dias de férias por ano?", "language": "pt-BR"})
	if isErr || ans["grounded"] != true || len(ans["citations"].([]any)) == 0 {
		t.Fatalf("query = %v", ans)
	}
	doc, isErr := f.tool(t, "docmind_get_document", map[string]any{"knowledge_base": "rh", "document_id": f.docID.String(), "include_text": true})
	if isErr || !strings.Contains(doc["document"].(map[string]any)["text"].(string), "trinta dias") {
		t.Fatalf("document = %v", doc)
	}
	job, isErr := f.tool(t, "docmind_get_ingestion_status", map[string]any{"job_id": f.jobID.String()})
	if isErr || job["job"].(map[string]any)["status"] != "succeeded" {
		t.Fatalf("job = %v", job)
	}

	// Errors are tool results with isError and the structured error.
	e, isErr := f.tool(t, "docmind_search", map[string]any{"knowledge_base": "rh"})
	if !isErr || e["error"].(map[string]any)["code"] != "invalid_argument" || !strings.Contains(e["error"].(map[string]any)["message"].(string), "'query' is a required property") {
		t.Fatalf("validation = %v", e)
	}
	e, _ = f.tool(t, "docmind_search", map[string]any{"knowledge_base": "rh", "query": "x", "top_k": 0})
	if msg := e["error"].(map[string]any)["message"]; msg != "top_k: 0 is less than the minimum of 1" {
		t.Fatalf("minimum = %v", msg)
	}
	e, _ = f.tool(t, "docmind_search", map[string]any{"knowledge_base": "rh", "query": "x", "tenant_id": "x"})
	if !strings.HasPrefix(e["error"].(map[string]any)["message"].(string), "Additional properties are not allowed") {
		t.Fatalf("additional = %v", e)
	}
	e, _ = f.tool(t, "docmind_get_document", map[string]any{"knowledge_base": "nope", "document_id": f.docID.String()})
	if e["error"].(map[string]any)["code"] != "not_found" || e["error"].(map[string]any)["retryable"] != false {
		t.Fatalf("not found = %v", e)
	}
	if r := f.call(t, "tools/call", map[string]any{"name": "nope"}); r.Error == nil || r.Error.Code != -32602 {
		t.Fatalf("unknown tool = %+v", r)
	}

	// Audit hashes the query text.
	events, err := f.env.Runtime.UseCases.Admin.AuditEvents(context.Background(), f.env.TC, portsFilter("mcp.tool_call"))
	if err != nil || len(events) == 0 {
		t.Fatalf("audit: %v %v", events, err)
	}
	for _, ev := range events {
		args := ev.Details["arguments"].(map[string]any)
		if _, leaked := args["query"]; leaked {
			t.Fatalf("query stored in clear: %v", args)
		}
		if _, leaked := args["question"]; leaked {
			t.Fatalf("question stored in clear: %v", args)
		}
	}
}

func TestResources(t *testing.T) {
	f := setup(t)
	r := f.call(t, "resources/read", map[string]any{"uri": "docmind://kb/rh/documents/" + f.docID.String()})
	if r.Error != nil {
		t.Fatalf("read: %+v", r.Error)
	}
	c := r.Result["contents"].([]any)[0].(map[string]any)
	if c["mimeType"] != "application/json" || !strings.Contains(c["text"].(string), "trinta dias") {
		t.Fatalf("contents = %v", c)
	}
	kb := f.call(t, "resources/read", map[string]any{"uri": "docmind://kb/rh"})
	if !strings.Contains(kb.Result["contents"].([]any)[0].(map[string]any)["text"].(string), `"document_count":1`) {
		t.Fatalf("kb = %v", kb.Result)
	}
	// Another tenant's resource fails like a missing one.
	_, key, _ := f.env.AddTenant(t, "globex", domain.RoleAdmin)
	msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "resources/read", "params": map[string]any{"uri": "docmind://kb/rh"}})
	_, data := f.post(t, key, string(msg))
	var other rpcResponse
	json.Unmarshal(data, &other)
	if other.Error == nil || other.Error.Message != "The resource does not exist." || other.Error.Data["code"] != "not_found" {
		t.Fatalf("other tenant = %s", data)
	}
}

func TestHTTPAuthAndMethod(t *testing.T) {
	f := setup(t)
	resp, data := f.post(t, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if resp.StatusCode != 401 || resp.Header.Get("WWW-Authenticate") != "Bearer" || !strings.Contains(string(data), "unauthenticated") {
		t.Fatalf("no key: %d %s", resp.StatusCode, data)
	}
	resp, _ = f.post(t, "dm_000000000000_bad", `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if resp.StatusCode != 401 {
		t.Fatalf("bad key: %d", resp.StatusCode)
	}
	get, err := f.http.Client().Get(f.http.URL + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	get.Body.Close()
	if get.StatusCode != 405 {
		t.Fatalf("GET status %d", get.StatusCode)
	}
	resp, data = f.post(t, f.env.Key, `{not json`)
	if resp.StatusCode != 200 || !strings.Contains(string(data), "-32700") {
		t.Fatalf("parse error: %d %s", resp.StatusCode, data)
	}
}

func TestRateLimitErrorShape(t *testing.T) {
	f := setup(t)
	var last map[string]any
	limited := false
	for i := 0; i < mcp.GroupLimits[mcp.GroupGeneration]+1; i++ {
		payload, isErr := f.tool(t, "docmind_query", map[string]any{"knowledge_base": "rh", "question": "Férias?"})
		if isErr {
			last, limited = payload["error"].(map[string]any), true
			break
		}
	}
	if !limited || last["code"] != "rate_limited" || last["retryable"] != true || last["trace_id"] == nil {
		t.Fatalf("rate limit = %v", last)
	}
	if !strings.Contains(last["message"].(string), "20 requests per minute") {
		t.Fatalf("message = %v", last["message"])
	}
}

func TestStdio(t *testing.T) {
	f := setup(t)
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"cli"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"docmind_search","arguments":{"knowledge_base":"rh","query":"férias"}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := f.srv.ServeStdio(context.Background(), strings.NewReader(in), &out, f.env.TC); err != nil {
		t.Fatal(err)
	}
	var lines []rpcResponse
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		var r rpcResponse
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("line %s: %v", sc.Text(), err)
		}
		lines = append(lines, r)
	}
	if len(lines) != 2 || string(lines[1].ID) != "2" || lines[1].Result["isError"] != false {
		t.Fatalf("stdio = %+v", lines)
	}
	events, _ := f.env.Runtime.UseCases.Admin.AuditEvents(context.Background(), f.env.TC, portsFilter("mcp.tool_call"))
	if len(events) == 0 || events[0].Details["client"].(map[string]any)["name"] != "cli" || events[0].Interface != domain.InterfaceMCP {
		t.Fatalf("audit = %+v", events)
	}
}
