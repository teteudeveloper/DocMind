package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"docmind/server/internal/domain"
)

// maxMessage bounds one JSON-RPC message.
const maxMessage = 4 << 20

// ServeStdio runs the stdio transport: one JSON-RPC message per line on r, replies on w. The
// caller authenticated the API key once; tc is the caller of every request.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer, tc domain.TenantContext) error {
	tc.Interface = domain.InterfaceMCP
	sess := &session{tc: tc}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxMessage)
	out := bufio.NewWriter(w)
	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sess.tc = tc.WithTrace(domain.NewID().String())
		reply := s.handleMessage(ctx, sess, sc.Bytes())
		if reply == nil {
			continue
		}
		out.Write(reply)
		out.WriteByte('\n')
		if err := out.Flush(); err != nil {
			return err
		}
	}
	return sc.Err()
}

// HTTPHandler returns the stateless Streamable HTTP transport. Every POST carries its own API
// key and gets a JSON response (202 without body for notifications only).
func (s *Server) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSON(w, http.StatusMethodNotAllowed, object{"error": object{"code": "method_not_allowed", "message": "Use POST."}})
			return
		}
		tc, err := s.authenticate(r)
		if err != nil && !domain.HasCode(err, domain.CodeUnauthenticated) {
			s.log.Error("MCP authentication failed", "error", err.Error())
			writeJSON(w, http.StatusServiceUnavailable, object{"error": object{"code": "unavailable", "message": "The server cannot check the API key now."}})
			return
		}
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, object{"error": object{"code": "unauthenticated", "message": "Send a valid API key."}})
			return
		}
		body, rerr := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessage))
		if rerr != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse(nil, codeInvalidRequest, "The message is too large.", nil))
			return
		}
		sess := &session{tc: tc.WithTrace(domain.NewID().String())}
		reply := s.handleMessage(r.Context(), sess, body)
		if reply == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(reply)
	})
}

// authenticate checks the bearer key. Request limits apply per call, with the group limit.
func (s *Server) authenticate(r *http.Request) (domain.TenantContext, error) {
	h := r.Header.Get("Authorization")
	if len(h) < 7 || !strings.EqualFold(h[:7], "bearer ") || strings.TrimSpace(h[7:]) == "" {
		return domain.TenantContext{}, domain.Unauthenticated("Send a valid API key.")
	}
	return s.tenants.Authenticate(r.Context(), strings.TrimSpace(h[7:]), domain.InterfaceMCP)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
