// Package mcp is the Model Context Protocol server of DocMind: JSON-RPC 2.0 over stdio and over
// stateless Streamable HTTP.
//
// Every call goes through the same steps: find the caller, check the role, validate the input,
// apply the rate limits, run the use case, record the audit event, build the result. A tool
// error is a result with isError true and the structured error as JSON text. A resource or
// prompt error is a JSON-RPC error with the same structure in data.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
	"docmind/server/internal/usecase"
)

// Name is the server name sent in initialize.
const Name = "docmind"

// Version is the server version sent in initialize. The build sets it.
var Version = "dev"

// Instructions tell the client how to use the server.
const Instructions = "Servidor de conhecimento (RAG). Use `docmind_list_knowledge_bases` para ver as bases. " +
	"Use `docmind_search` para ler as fontes ou `docmind_query` para receber uma resposta com " +
	"citações. Se `grounded` é false, não complete a resposta com conhecimento próprio sem " +
	"avisar o usuário."

// Protocol versions the server speaks, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// JSON-RPC error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

// Server handles MCP requests over the use cases.
type Server struct {
	uc      *usecase.UseCases
	tenants ports.TenantDirectory
	log     *slog.Logger
	tools   []toolSpec
}

// NewServer returns the MCP server.
func NewServer(uc *usecase.UseCases, tenants ports.TenantDirectory, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{uc: uc, tenants: tenants, log: log, tools: readTools()}
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// clientInfo is the name and version the client sent in initialize, for the audit.
type clientInfo struct{ Name, Version *string }

func (c clientInfo) name() any {
	if c.Name == nil {
		return nil
	}
	return *c.Name
}

func (c clientInfo) version() any {
	if c.Version == nil {
		return nil
	}
	return *c.Version
}

// session is the state of one connection. Stateless HTTP uses a new one per request.
type session struct {
	tc     domain.TenantContext
	client clientInfo
}

// handleMessage processes one JSON-RPC message (or batch) and returns the encoded reply, or
// nil when there is nothing to send (notifications and responses).
func (s *Server) handleMessage(ctx context.Context, sess *session, raw []byte) []byte {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(raw, &batch); err != nil || len(batch) == 0 {
			return encode(errorResponse(nil, codeInvalidRequest, "Invalid request.", nil))
		}
		var out []json.RawMessage
		for _, m := range batch {
			if r := s.handleOne(ctx, sess, m); r != nil {
				out = append(out, encode(r))
			}
		}
		if len(out) == 0 {
			return nil
		}
		data, _ := json.Marshal(out)
		return data
	}
	if r := s.handleOne(ctx, sess, raw); r != nil {
		return encode(r)
	}
	return nil
}

func encode(r *response) []byte {
	data, err := json.Marshal(r)
	if err != nil {
		data, _ = json.Marshal(errorResponse(r.ID, codeInternal, "Could not encode the response.", nil))
	}
	return data
}

func errorResponse(id json.RawMessage, code int, msg string, data any) *response {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return &response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg, Data: data}}
}

func (s *Server) handleOne(ctx context.Context, sess *session, raw json.RawMessage) *response {
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		return errorResponse(nil, codeParseError, "Parse error.", nil)
	}
	if req.Method == "" {
		return nil // a response from the client, or garbage without an id: nothing to answer
	}
	notification := len(req.ID) == 0
	if req.JSONRPC != "2.0" {
		if notification {
			return nil
		}
		return errorResponse(req.ID, codeInvalidRequest, "Invalid request: jsonrpc must be \"2.0\".", nil)
	}
	result, rerr := s.dispatch(ctx, sess, req)
	if notification {
		return nil
	}
	if rerr != nil {
		return &response{JSONRPC: "2.0", ID: req.ID, Error: rerr}
	}
	if result == nil {
		result = object{}
	}
	return &response{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func decodeParams(raw json.RawMessage, out any) *rpcError {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("Invalid params: %v.", err)}
	}
	return nil
}

func (s *Server) dispatch(ctx context.Context, sess *session, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    *string `json:"name"`
				Version *string `json:"version"`
			} `json:"clientInfo"`
		}
		if e := decodeParams(req.Params, &p); e != nil {
			return nil, e
		}
		sess.client = clientInfo{Name: p.ClientInfo.Name, Version: p.ClientInfo.Version}
		version := protocolVersions[0]
		if slices.Contains(protocolVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		return object{
			"protocolVersion": version,
			"capabilities": object{
				"tools":     object{"listChanged": false},
				"resources": object{"subscribe": false, "listChanged": false},
				"prompts":   object{"listChanged": false},
			},
			"serverInfo":   object{"name": Name, "version": Version},
			"instructions": Instructions,
		}, nil
	case "ping":
		return object{}, nil
	case "notifications/initialized", "notifications/cancelled", "notifications/progress", "notifications/roots/list_changed":
		return nil, nil
	case "tools/list":
		tools := []any{}
		for _, t := range s.tools {
			if sess.tc.Has(t.role) {
				tools = append(tools, t.describe())
			}
		}
		return object{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string `json:"name"`
			Arguments object `json:"arguments"`
		}
		if e := decodeParams(req.Params, &p); e != nil {
			return nil, e
		}
		return s.callTool(ctx, sess, p.Name, p.Arguments)
	case "resources/list":
		tc := sess.tc
		if err := tc.Require(domain.RoleReader); err != nil {
			return nil, s.rpcError(err, tc.TraceID)
		}
		if err := s.enforceLimits(ctx, tc, GroupLight); err != nil {
			return nil, s.rpcError(err, tc.TraceID)
		}
		items, err := s.listResources(ctx, tc)
		if err != nil {
			return nil, s.rpcError(err, tc.TraceID)
		}
		return object{"resources": items}, nil
	case "resources/templates/list":
		if err := sess.tc.Require(domain.RoleReader); err != nil {
			return nil, s.rpcError(err, sess.tc.TraceID)
		}
		return object{"resourceTemplates": resourceTemplates()}, nil
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if e := decodeParams(req.Params, &p); e != nil {
			return nil, e
		}
		return s.readResourceCall(ctx, sess, p.URI)
	case "prompts/list":
		if err := sess.tc.Require(domain.RoleReader); err != nil {
			return nil, s.rpcError(err, sess.tc.TraceID)
		}
		return object{"prompts": listPrompts()}, nil
	case "prompts/get":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if e := decodeParams(req.Params, &p); e != nil {
			return nil, e
		}
		return s.getPromptCall(ctx, sess, p.Name, p.Arguments)
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "Method not found: " + req.Method}
}

// rpcError maps an error of a resource or prompt to a JSON-RPC error with the structured error in data.
func (s *Server) rpcError(err error, traceID string) *rpcError {
	body := errorOf(err, traceID)
	if body.Code == "internal" {
		s.log.Error("unexpected error in the MCP server", "error", err.Error())
	}
	code := codeInvalidParams
	switch body.Code {
	case "forbidden":
		code = codeInvalidRequest
	case "rate_limited", "quota_exceeded", "unavailable", "internal":
		code = codeInternal
	}
	return &rpcError{Code: code, Message: body.Message, Data: body}
}

func textContent(v any) []any {
	data, _ := json.Marshal(v)
	return []any{object{"type": "text", "text": string(data)}}
}

func (s *Server) callTool(ctx context.Context, sess *session, name string, args object) (any, *rpcError) {
	idx := slices.IndexFunc(s.tools, func(t toolSpec) bool { return t.name == name })
	if idx < 0 {
		return nil, &rpcError{Code: codeInvalidParams, Message: "Unknown tool: " + name}
	}
	spec := s.tools[idx]
	if args == nil {
		args = object{}
	}
	tc := sess.tc
	resourceID := argString(args, "knowledge_base")
	payload, err := func() (object, error) {
		if err := tc.Require(spec.role); err != nil {
			return nil, err
		}
		if msg := validate(spec.input, args); msg != "" {
			return nil, domain.InvalidArgument("%s", msg)
		}
		if err := s.enforceLimits(ctx, tc, spec.group); err != nil {
			return nil, err
		}
		return spec.handler(ctx, s, tc, args)
	}()
	if err != nil {
		body := errorOf(err, tc.TraceID)
		if body.Code == "internal" {
			s.log.Error("MCP tool failed unexpectedly", "tool", spec.name, "error", err.Error())
		}
		s.audit(ctx, tc, "mcp.tool_call", spec.name, outcomeOf(err), args, sess.client, body.Code, resourceID)
		// No structuredContent: the error is not an output of the tool, and clients check
		// structuredContent against the outputSchema.
		return object{"content": textContent(object{"error": body}), "isError": true}, nil
	}
	s.audit(ctx, tc, "mcp.tool_call", spec.name, domain.OutcomeSuccess, args, sess.client, "", resourceID)
	return object{"content": textContent(payload), "structuredContent": payload, "isError": false}, nil
}

func (s *Server) readResourceCall(ctx context.Context, sess *session, uri string) (any, *rpcError) {
	tc := sess.tc
	content, err := func() (object, error) {
		if err := tc.Require(domain.RoleReader); err != nil {
			return nil, err
		}
		if err := s.enforceLimits(ctx, tc, GroupLight); err != nil {
			return nil, err
		}
		return s.readResource(ctx, tc, uri)
	}()
	args := object{"uri": uri}
	if err != nil {
		if domain.HasCode(err, domain.CodeNotFound) {
			err = domain.NotFound(notFoundMessage) // the same message for every missing resource
		}
		s.audit(ctx, tc, "mcp.resource_read", templateOf(uri), outcomeOf(err), args, sess.client, errorOf(err, "").Code, "")
		return nil, s.rpcError(err, tc.TraceID)
	}
	s.audit(ctx, tc, "mcp.resource_read", templateOf(uri), domain.OutcomeSuccess, args, sess.client, "", "")
	data, _ := json.Marshal(content)
	return object{"contents": []any{object{"uri": uri, "mimeType": jsonMime, "text": string(data)}}}, nil
}

func (s *Server) getPromptCall(ctx context.Context, sess *session, name string, values map[string]string) (any, *rpcError) {
	tc := sess.tc
	args := object{}
	for k, v := range values {
		args[k] = v
	}
	result, err := func() (object, error) {
		if err := tc.Require(domain.RoleReader); err != nil {
			return nil, err
		}
		if err := s.enforceLimits(ctx, tc, GroupLight); err != nil {
			return nil, err
		}
		return getPrompt(name, values)
	}()
	if err != nil {
		s.audit(ctx, tc, "mcp.prompt_get", name, outcomeOf(err), args, sess.client, errorOf(err, "").Code, "")
		return nil, s.rpcError(err, tc.TraceID)
	}
	s.audit(ctx, tc, "mcp.prompt_get", name, domain.OutcomeSuccess, args, sess.client, "", "")
	return result, nil
}
