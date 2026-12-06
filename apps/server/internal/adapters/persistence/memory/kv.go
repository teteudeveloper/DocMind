package memory

import (
	"context"
	"strings"
	"sync"
	"time"

	"docmind/server/internal/adapters/storage"
	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// ObjectStorage keeps objects in the store.
type ObjectStorage struct{ s *Store }

func (o *ObjectStorage) Put(_ context.Context, tc domain.TenantContext, key string, data []byte, _ string) error {
	k, err := storage.ValidateKey(key)
	if err != nil {
		return err
	}
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	o.s.tenant(tc.TenantID).objects[k] = append([]byte(nil), data...)
	return nil
}

func (o *ObjectStorage) Get(_ context.Context, tc domain.TenantContext, key string) ([]byte, error) {
	k, err := storage.ValidateKey(key)
	if err != nil {
		return nil, err
	}
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	data, ok := o.s.tenant(tc.TenantID).objects[k]
	if !ok {
		return nil, domain.NotFound("Object '%s' does not exist.", key)
	}
	return append([]byte(nil), data...), nil
}

func (o *ObjectStorage) Delete(_ context.Context, tc domain.TenantContext, key string) error {
	k, err := storage.ValidateKey(key)
	if err != nil {
		return err
	}
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	delete(o.s.tenant(tc.TenantID).objects, k)
	return nil
}

func (o *ObjectStorage) DeletePrefix(_ context.Context, tc domain.TenantContext, prefix string) (int, error) {
	p, err := storage.ValidatePrefix(prefix)
	if err != nil {
		return 0, err
	}
	p += "/"
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	objects := o.s.tenant(tc.TenantID).objects
	n := 0
	for k := range objects {
		if strings.HasPrefix(k, p) {
			delete(objects, k)
			n++
		}
	}
	return n, nil
}

// Cache is a TTL byte cache in the store.
type Cache struct{ s *Store }

func (c *Cache) Get(_ context.Context, tc domain.TenantContext, key string) ([]byte, bool) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	cache := c.s.tenant(tc.TenantID).cache
	e, ok := cache[key]
	if !ok {
		return nil, false
	}
	if c.s.now().After(e.expires) {
		delete(cache, key)
		return nil, false
	}
	return e.value, true
}

func (c *Cache) Set(_ context.Context, tc domain.TenantContext, key string, value []byte, ttl time.Duration) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.tenant(tc.TenantID).cache[key] = cacheEntry{value: append([]byte(nil), value...), expires: c.s.now().Add(ttl)}
}

func (c *Cache) DeletePrefix(_ context.Context, tc domain.TenantContext, prefix string) int {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	cache := c.s.tenant(tc.TenantID).cache
	n := 0
	for k := range cache {
		if strings.HasPrefix(k, prefix) {
			delete(cache, k)
			n++
		}
	}
	return n
}

type bucketKey struct {
	tenant domain.ID
	key    string
}

type bucket struct {
	tokens float64
	stamp  time.Time
}

// RateLimiter keeps token buckets and daily counters in process memory (one process only).
type RateLimiter struct {
	mu      sync.Mutex
	clock   func() time.Time
	buckets map[bucketKey]bucket
	days    map[bucketKey]dayCount
}

type dayCount struct {
	day   string
	count int
}

// NewRateLimiter returns a limiter. clock nil uses time.Now; tests replace it.
func NewRateLimiter(clock func() time.Time) *RateLimiter {
	if clock == nil {
		clock = time.Now
	}
	return &RateLimiter{clock: clock, buckets: map[bucketKey]bucket{}, days: map[bucketKey]dayCount{}}
}

func (r *RateLimiter) Take(_ context.Context, tenantID domain.ID, key string, capacity int, refill float64, cost int) (ports.RateDecision, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock()
	k := bucketKey{tenantID, key}
	b, ok := r.buckets[k]
	if !ok {
		b = bucket{tokens: float64(capacity), stamp: now}
	}
	elapsed := now.Sub(b.stamp).Seconds()
	if elapsed < 0 {
		elapsed = 0
	}
	b.tokens = min(float64(capacity), b.tokens+elapsed*refill)
	b.stamp = now
	allowed := b.tokens >= float64(cost)
	if allowed {
		b.tokens -= float64(cost)
	}
	r.buckets[k] = b
	retry := 0.0
	if !allowed && refill > 0 {
		retry = (float64(cost) - b.tokens) / refill
	}
	return ports.RateDecision{Allowed: allowed, RetryAfterSeconds: retry, Remaining: b.tokens}, nil
}

func (r *RateLimiter) CountDay(_ context.Context, tenantID domain.ID, key string, increment bool) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	day := r.clock().UTC().Format("20060102")
	k := bucketKey{tenantID, key}
	c := r.days[k]
	if c.day != day {
		c = dayCount{day: day}
	}
	if increment {
		c.count++
	}
	r.days[k] = c
	return c.count, nil
}

var (
	_ ports.ObjectStorage = (*ObjectStorage)(nil)
	_ ports.Cache         = (*Cache)(nil)
	_ ports.RateLimiter   = (*RateLimiter)(nil)
)
