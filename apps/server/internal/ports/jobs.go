package ports

import (
	"context"
	"time"

	"docmind/server/internal/domain"
)

type ClaimedJob struct {
	Job domain.IngestionJob
	TC  TC
}

type EnqueueInput struct {
	Kind            domain.JobKind
	KnowledgeBaseID *domain.ID
	Input           map[string]any
}

// JobQueue is the durable queue of ingestion jobs, with leases.
type JobQueue interface {
	Enqueue(ctx context.Context, tc TC, in EnqueueInput) (domain.IngestionJob, error)
	Get(ctx context.Context, tc TC, id domain.ID) (domain.IngestionJob, error)
	// Claim takes the oldest pending job of any tenant, or returns nil.
	Claim(ctx context.Context, workerID string, lease time.Duration) (*ClaimedJob, error)
	Heartbeat(ctx context.Context, jobID domain.ID, workerID string, lease time.Duration) error
	RecordStep(ctx context.Context, tc TC, jobID domain.ID, step domain.IngestionStep) error
	Complete(ctx context.Context, tc TC, jobID domain.ID, result map[string]any) error
	Fail(ctx context.Context, tc TC, jobID domain.ID, errInfo map[string]any, retry bool, maxAttempts int) error
	RequeueExpired(ctx context.Context, maxAttempts int) (int, error)
}
