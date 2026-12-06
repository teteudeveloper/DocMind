package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

var (
	_ ports.JobQueue        = (*JobQueue)(nil)
	_ ports.AuditLog        = (*AuditLog)(nil)
	_ ports.TenantDirectory = (*TenantDirectory)(nil)
)

// insertAudit inserts an event in the caller's transaction, so it commits with it.
func insertAudit(ctx context.Context, tx pgx.Tx, e domain.AuditEvent) error {
	_, err := tx.Exec(ctx,
		"INSERT INTO audit_events (id, tenant_id, principal_id, interface, action, resource_type, resource_id, outcome, details, trace_id) "+
			"VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)",
		domain.NewID(), e.TenantID, e.PrincipalID, string(e.Interface), e.Action, nullable(e.ResourceType), nullable(e.ResourceID),
		e.Outcome, nonNil(e.Details), nullable(e.TraceID))
	return err
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
