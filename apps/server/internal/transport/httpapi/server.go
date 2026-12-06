// Package httpapi is the REST API v1 of DocMind and the endpoints the web client needs.
//
// Routes are served under /v1 and, for the web client behind the same origin, under /api/v1.
// Health checks are at /health/live and /health/ready (also under /api).
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/engine"
	"docmind/server/internal/platform/httpx"
	"docmind/server/internal/ports"
	"docmind/server/internal/usecase"
)

// Version is the server version reported by /health/live. The build sets it.
var Version = "dev"

const (
	maxJSONBody = 1 << 20
	// maxUploadOverhead leaves room for the multipart envelope and the form fields.
	maxUploadOverhead = 5 << 20
)

// Options configure the server.
type Options struct {
	UseCases *usecase.UseCases
	Tenants  ports.TenantDirectory
	Logger   *slog.Logger
	Ready    func(context.Context) []string // names of failed readiness checks
	MCP      http.Handler                   // optional, mounted at /mcp
}

type server struct {
	uc      *usecase.UseCases
	tenants ports.TenantDirectory
	log     *slog.Logger
	ready   func(context.Context) []string
}

// New returns the HTTP handler with every route and middleware.
func New(o Options) http.Handler {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Ready == nil {
		o.Ready = func(context.Context) []string { return nil }
	}
	s := &server{uc: o.UseCases, tenants: o.Tenants, log: o.Logger, ready: o.Ready}

	api := http.NewServeMux()
	api.HandleFunc("GET /health/live", s.live)
	api.HandleFunc("GET /health/ready", s.readyz)
	api.HandleFunc("GET /v1/knowledge-bases", s.auth(s.listKnowledgeBases))
	api.HandleFunc("POST /v1/knowledge-bases", s.auth(s.createKnowledgeBase))
	api.HandleFunc("GET /v1/knowledge-bases/{kb}", s.auth(s.getKnowledgeBase))
	api.HandleFunc("PATCH /v1/knowledge-bases/{kb}", s.auth(s.renameKnowledgeBase))
	api.HandleFunc("DELETE /v1/knowledge-bases/{kb}", s.auth(s.deleteKnowledgeBase))
	api.HandleFunc("GET /v1/knowledge-bases/{kb}/documents", s.auth(s.listDocuments))
	api.HandleFunc("POST /v1/knowledge-bases/{kb}/documents", s.auth(s.ingestDocument))
	api.HandleFunc("GET /v1/knowledge-bases/{kb}/documents/{id}", s.auth(s.getDocument))
	api.HandleFunc("PATCH /v1/knowledge-bases/{kb}/documents/{id}", s.auth(s.renameDocument))
	api.HandleFunc("DELETE /v1/knowledge-bases/{kb}/documents/{id}", s.auth(s.deleteDocument))
	api.HandleFunc("POST /v1/knowledge-bases/{kb}/search", s.auth(s.search))
	api.HandleFunc("POST /v1/knowledge-bases/{kb}/query", s.auth(s.query))
	api.HandleFunc("GET /v1/jobs/{id}", s.auth(s.getJob))
	api.HandleFunc("GET /v1/usage", s.auth(s.usage))
	api.HandleFunc("GET /v1/audit-events", s.auth(s.auditEvents))
	api.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, http.StatusNotFound, "NotFound", "Route not found.", string(domain.CodeNotFound), false, nil)
	})

	root := http.NewServeMux()
	root.Handle("/api/", http.StripPrefix("/api", api))
	if o.MCP != nil {
		root.Handle("/mcp", o.MCP)
	}
	root.Handle("/", api)
	return httpx.Chain(root, httpx.Recover(o.Logger), httpx.Logger(o.Logger), httpx.SecurityHeaders)
}

// ---------------------------------------------------------------- health

func (s *server) live(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok", "version": Version, "native_backend": engine.Backend()})
}

func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	if failed := s.ready(r.Context()); len(failed) > 0 {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unavailable", "failures": failed})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ---------------------------------------------------------------- authentication

type handler func(w http.ResponseWriter, r *http.Request, tc domain.TenantContext)

// auth authenticates the bearer key and applies the request limits.
func (s *server) auth(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if len(header) < 7 || !strings.EqualFold(header[:7], "bearer ") {
			writeError(w, s.log, domain.Unauthenticated("Send the API key in the header 'Authorization: Bearer <key>'."))
			return
		}
		tc, err := s.tenants.Authenticate(r.Context(), strings.TrimSpace(header[7:]), domain.InterfaceAPI)
		if err != nil {
			writeError(w, s.log, err)
			return
		}
		if err := s.uc.Limits.Enforce(r.Context(), tc); err != nil {
			writeError(w, s.log, err)
			return
		}
		tc = tc.WithTrace(domain.NewID().String())
		w.Header().Set("X-Trace-Id", tc.TraceID)
		h(w, r, tc)
	}
}

// decode reads a JSON body strictly: unknown fields and trailing data are errors.
func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
	if err != nil {
		invalid(w, "The request body is too large or unreadable.")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		invalid(w, fmt.Sprintf("Invalid JSON body: %v.", err))
		return false
	}
	if dec.More() {
		invalid(w, "The request body has data after the JSON object.")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (domain.ID, bool) {
	id, err := domain.ParseID(r.PathValue(name), name)
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			invalid(w, de.Message)
		} else {
			invalid(w, "Invalid "+name+".")
		}
		return domain.ID{}, false
	}
	return id, true
}
