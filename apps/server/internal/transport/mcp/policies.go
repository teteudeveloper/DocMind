package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"docmind/server/internal/domain"
	"docmind/server/internal/usecase"
)

// Group is a rate-limit group of MCP calls.
type Group string

const (
	GroupLight      Group = "light"
	GroupSearch     Group = "search"
	GroupGeneration Group = "generation"
	GroupWrite      Group = "write"
	GroupAdmin      Group = "admin"
)

// GroupLimits are requests per minute and per API key.
var GroupLimits = map[Group]int{GroupLight: 120, GroupSearch: 60, GroupGeneration: 20, GroupWrite: 30, GroupAdmin: 10}

// enforceLimits applies the limits of the API (key, tenant, daily quota) and of the group.
func (s *Server) enforceLimits(ctx context.Context, tc domain.TenantContext, g Group) error {
	if err := s.uc.Limits.Enforce(ctx, tc); err != nil {
		return err
	}
	limiter := s.uc.Deps.RateLimiter
	if limiter == nil {
		return nil
	}
	return usecase.TakeToken(ctx, limiter, tc.TenantID, "mcp:"+string(g)+":"+tc.PrincipalID.String(), GroupLimits[g],
		"The API key passed %d requests per minute for this group of tools. Retry in %d s.", "")
}

var (
	retryableCodes = map[string]bool{"rate_limited": true, "unavailable": true, "internal": true}
	knownCodes     = map[string]bool{
		"invalid_argument": true, "not_found": true, "forbidden": true, "write_tools_disabled": true, "conflict": true,
		"quota_exceeded": true, "rate_limited": true, "unavailable": true, "internal": true,
	}
)

// errorBody is the structured error of a failed call. It never carries internal details.
type errorBody struct {
	Code      string  `json:"code"`
	Message   string  `json:"message"`
	Retryable bool    `json:"retryable"`
	TraceID   *string `json:"trace_id"`
}

func errorOf(err error, traceID string) errorBody {
	code, msg := "internal", "Unexpected error."
	if de, ok := domain.AsError(err); ok {
		if de.Code == domain.CodeUnauthenticated {
			code, msg = "forbidden", "The API key is not valid."
		} else if knownCodes[string(de.Code)] {
			code, msg = string(de.Code), de.Message
		}
	}
	var tid *string
	if traceID != "" {
		tid = &traceID
	}
	return errorBody{Code: code, Message: msg, Retryable: retryableCodes[code], TraceID: tid}
}

// outcomeOf is the audit outcome of a failed call.
func outcomeOf(err error) string {
	if de, ok := domain.AsError(err); ok {
		switch de.Code {
		case domain.CodeForbidden, domain.CodeRateLimited, domain.CodeQuotaExceeded, domain.CodeUnauthenticated:
			return domain.OutcomeDenied
		}
	}
	return domain.OutcomeError
}

// auditArguments drops text content and replaces queries by their SHA-256.
func auditArguments(args object) object {
	out := object{}
	for k, v := range args {
		switch k {
		case "content_text":
			continue
		case "query", "question":
			if s, ok := v.(string); ok {
				sum := sha256.Sum256([]byte(s))
				out[k+"_sha256"] = hex.EncodeToString(sum[:])
				continue
			}
		}
		out[k] = v
	}
	return out
}

// audit records one MCP call. A failure is logged and does not fail the call.
func (s *Server) audit(ctx context.Context, tc domain.TenantContext, action, name, outcome string, args object, client clientInfo, errorCode, resourceID string) {
	details := map[string]any{"arguments": auditArguments(args), "client": map[string]any{"name": client.name(), "version": client.version()}}
	if errorCode != "" {
		details["error_code"] = errorCode
	}
	principal := tc.PrincipalID
	err := s.uc.Deps.AuditLog.Record(context.WithoutCancel(ctx), tc, domain.AuditEvent{
		TenantID: tc.TenantID, PrincipalID: &principal, Interface: domain.InterfaceMCP, Action: action, Outcome: outcome,
		ResourceType: name, ResourceID: resourceID, Details: details, TraceID: tc.TraceID,
	})
	if err != nil {
		s.log.Error("could not record the MCP audit event", "name", name, "error", err.Error())
	}
}
