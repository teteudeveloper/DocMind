// Package testkit builds an offline runtime for tests: memory adapters, hashing embeddings and
// the extractive LLM. It needs no network and no database.
package testkit

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"docmind/server/internal/bootstrap"
	"docmind/server/internal/domain"
	"docmind/server/internal/platform/config"
)

// OfflineKB is a knowledge base configuration that works without any model server.
var OfflineKB = map[string]any{
	"embeddings": map[string]any{"provider": "hashing", "model": "hashing-v1", "dimension": 256},
	"generation": map[string]any{"provider": "extractive", "model": "extractive"},
	"chunking":   map[string]any{"max_tokens": 64, "overlap_tokens": 8},
}

// Env is a runtime with one tenant and one admin key.
type Env struct {
	Runtime *bootstrap.Runtime
	Tenant  domain.Tenant
	Key     string // admin API key
	TC      domain.TenantContext
}

// New builds the runtime. The default knowledge base configuration is OfflineKB.
func New(t testing.TB) *Env {
	t.Helper()
	cfg, err := config.LoadFrom(func(k string) (string, bool) {
		v, ok := map[string]string{
			"DOCMIND_STORAGE_BACKEND": "memory", "DOCMIND_OBJECT_STORAGE_BACKEND": "memory",
			"DOCMIND_API_KEY_PEPPER": "test-pepper", "DOCMIND_RATE_PER_KEY_PER_MINUTE": "0",
			"DOCMIND_RATE_PER_TENANT_PER_MINUTE": "0",
		}[k]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.DefaultKB = OfflineKB
	rt, err := bootstrap.Build(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	e := &Env{Runtime: rt}
	e.Tenant, e.Key, e.TC = e.AddTenant(t, "acme", domain.RoleAdmin)
	return e
}

// AddTenant creates a tenant and a key with the given roles.
func (e *Env) AddTenant(t testing.TB, slug string, roles ...domain.Role) (domain.Tenant, string, domain.TenantContext) {
	t.Helper()
	ctx := context.Background()
	tn, err := e.Runtime.Tenants.GetTenant(ctx, slug)
	if err != nil {
		if tn, err = e.Runtime.Tenants.CreateTenant(ctx, slug, slug); err != nil {
			t.Fatal(err)
		}
	}
	key, err := e.Runtime.Tenants.IssueAPIKey(ctx, tn.ID, "test", roles)
	if err != nil {
		t.Fatal(err)
	}
	tc, err := e.Runtime.Tenants.Authenticate(ctx, key.Key, domain.InterfaceAPI)
	if err != nil {
		t.Fatal(err)
	}
	return tn, key.Key, tc
}
