package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// AuditLog stores audit events and query logs.
type AuditLog struct{ db *DB }

func NewAuditLog(db *DB) *AuditLog { return &AuditLog{db: db} }

func (a *AuditLog) Record(ctx context.Context, tc domain.TenantContext, e domain.AuditEvent) error {
	e.TenantID = tc.TenantID
	return a.db.tenant(ctx, tc, func(tx pgx.Tx) error { return insertAudit(ctx, tx, e) })
}

func (a *AuditLog) ListEvents(ctx context.Context, tc domain.TenantContext, f ports.AuditFilter) ([]domain.AuditEvent, error) {
	var out []domain.AuditEvent
	err := a.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			"SELECT tenant_id, principal_id, interface, action, outcome, resource_type, resource_id, details, trace_id, created_at "+
				"FROM audit_events WHERE tenant_id = $1 AND ($2::text IS NULL OR action = $2) AND ($3::text IS NULL OR outcome = $3) "+
				"ORDER BY created_at DESC, id DESC LIMIT $4",
			tc.TenantID, nullable(f.Action), nullable(f.Outcome), max(f.Limit, 0))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e domain.AuditEvent
			var iface string
			var rtype, rid, trace *string
			var created time.Time
			if err := rows.Scan(&e.TenantID, &e.PrincipalID, &iface, &e.Action, &e.Outcome, &rtype, &rid, &e.Details, &trace, &created); err != nil {
				return err
			}
			e.Interface, e.ResourceType, e.ResourceID, e.TraceID, e.CreatedAt = domain.Interface(iface), deref(rtype), deref(rid), deref(trace), &created
			e.Details = nonNil(e.Details)
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

func (a *AuditLog) RecordQuery(ctx context.Context, tc domain.TenantContext, e domain.QueryLogEntry) error {
	return a.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"INSERT INTO query_logs (id, tenant_id, knowledge_base_id, principal_id, interface, mode, query_hash, query_text, "+
				"result_count, grounded, latency_ms, trace_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)",
			domain.NewID(), tc.TenantID, e.KnowledgeBaseID, e.PrincipalID, string(e.Interface), e.Mode, e.QueryHash, e.QueryText,
			e.ResultCount, e.Grounded, e.LatencyMS, nullable(e.TraceID))
		return err
	})
}
