package ports

import (
	"context"
)

// Span is one unit of traced work.
type Span interface {
	SetAttribute(key string, value any)
	AddEvent(name string, attrs map[string]any)
	End()
}

// Tracer starts spans. The default implementation does nothing.
type Tracer interface {
	Start(ctx context.Context, name string, attrs map[string]any) (context.Context, Span)
	TraceID(ctx context.Context) string
}

// Pinger is implemented by adapters that can report readiness.
type Pinger interface {
	Ping(ctx context.Context) error
}
