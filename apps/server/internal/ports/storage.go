package ports

import (
	"context"
	"time"

	"docmind/server/internal/domain"
)

// ObjectStorage keeps original files and extracted text.
type ObjectStorage interface {
	Put(ctx context.Context, tc TC, key string, data []byte, contentType string) error
	Get(ctx context.Context, tc TC, key string) ([]byte, error)
	Delete(ctx context.Context, tc TC, key string) error
	DeletePrefix(ctx context.Context, tc TC, prefix string) (int, error)
}

// Cache is a best-effort byte cache. A failure must look like a miss.
type Cache interface {
	Get(ctx context.Context, tc TC, key string) ([]byte, bool)
	Set(ctx context.Context, tc TC, key string, value []byte, ttl time.Duration)
	DeletePrefix(ctx context.Context, tc TC, prefix string) int
}

type RateDecision struct {
	Allowed           bool
	RetryAfterSeconds float64 // 0 when allowed
	Remaining         float64
}

// RateLimiter offers token buckets and daily counters. Adapters prefix every key with the tenant id.
type RateLimiter interface {
	// Take removes cost tokens from the bucket key. A new bucket starts full.
	Take(ctx context.Context, tenantID domain.ID, key string, capacity int, refillPerSecond float64, cost int) (RateDecision, error)
	// CountDay returns the count of the current UTC day. increment adds one first.
	CountDay(ctx context.Context, tenantID domain.ID, key string, increment bool) (int, error)
}
