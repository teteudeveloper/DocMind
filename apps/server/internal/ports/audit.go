package ports

import (
	"context"

	"docmind/server/internal/domain"
)

type AuditFilter struct {
	Action  string
	Outcome string
	Limit   int
}

// AuditLog stores audit events and query logs.
type AuditLog interface {
	Record(ctx context.Context, tc TC, event domain.AuditEvent) error
	RecordQuery(ctx context.Context, tc TC, entry domain.QueryLogEntry) error
	// ListEvents returns events of the tenant, newest first. CreatedAt is always set.
	ListEvents(ctx context.Context, tc TC, filter AuditFilter) ([]domain.AuditEvent, error)
}
