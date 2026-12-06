package valkey

import (
	"context"
	"os"
	"testing"
	"time"

	"docmind/server/internal/domain"
)

func TestGlobEscape(t *testing.T) {
	if got := globEscape(`a*b?[c]\`); got != `a\*b\?\[c\]\\` {
		t.Fatalf("got %q", got)
	}
}

func client(t *testing.T) *Client {
	url := os.Getenv("DOCMIND_TEST_VALKEY_URL")
	if url == "" {
		t.Skip("DOCMIND_TEST_VALKEY_URL is not set")
	}
	c, err := Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestCache(t *testing.T) {
	c := client(t)
	ctx := context.Background()
	cache := c.Cache()
	a := domain.TenantContext{TenantID: domain.NewID()}
	b := domain.TenantContext{TenantID: domain.NewID()}
	cache.Set(ctx, a, "search:kb:1", []byte("v1"), time.Minute)
	cache.Set(ctx, a, "search:kb:2", []byte("v2"), time.Minute)
	cache.Set(ctx, a, "emb:x", []byte("e"), time.Minute)
	if v, ok := cache.Get(ctx, a, "search:kb:1"); !ok || string(v) != "v1" {
		t.Fatalf("get: %q %v", v, ok)
	}
	if _, ok := cache.Get(ctx, b, "search:kb:1"); ok {
		t.Fatal("other tenant must miss")
	}
	if n := cache.DeletePrefix(ctx, a, "search:"); n != 2 {
		t.Fatalf("delete prefix: %d", n)
	}
	if _, ok := cache.Get(ctx, a, "emb:x"); !ok {
		t.Fatal("other prefix must stay")
	}
}

func TestRateLimiter(t *testing.T) {
	c := client(t)
	ctx := context.Background()
	rl := c.RateLimiter()
	tenant := domain.NewID()
	for i := 0; i < 3; i++ {
		d, err := rl.Take(ctx, tenant, "k", 3, 0.01, 1)
		if err != nil || !d.Allowed {
			t.Fatalf("take %d: %+v %v", i, d, err)
		}
	}
	d, _ := rl.Take(ctx, tenant, "k", 3, 0.01, 1)
	if d.Allowed || d.RetryAfterSeconds <= 0 {
		t.Fatalf("expected denial with retry: %+v", d)
	}
	if d, _ := rl.Take(ctx, domain.NewID(), "k", 3, 0.01, 1); !d.Allowed {
		t.Fatal("other tenant has its own bucket")
	}
	if n, _ := rl.CountDay(ctx, tenant, "requests", false); n != 0 {
		t.Fatalf("initial count %d", n)
	}
	rl.CountDay(ctx, tenant, "requests", true)
	if n, _ := rl.CountDay(ctx, tenant, "requests", true); n != 2 {
		t.Fatalf("count %d", n)
	}
}

func TestFailOpen(t *testing.T) {
	c, _ := Connect("redis://127.0.0.1:1/0")
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	d, err := c.RateLimiter().Take(ctx, domain.NewID(), "k", 5, 1, 1)
	if err != nil || !d.Allowed {
		t.Fatalf("must fail open: %+v %v", d, err)
	}
	if _, ok := c.Cache().Get(ctx, domain.TenantContext{TenantID: domain.NewID()}, "x"); ok {
		t.Fatal("must miss")
	}
}
