// Package bootstrap wires the adapters chosen by the configuration into the use cases.
package bootstrap

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"docmind/server/internal/adapters/cache/valkey"
	"docmind/server/internal/adapters/parsers"
	"docmind/server/internal/adapters/persistence/memory"
	"docmind/server/internal/adapters/persistence/postgres"
	"docmind/server/internal/adapters/rag/chunking"
	"docmind/server/internal/adapters/rag/fusion"
	"docmind/server/internal/adapters/rag/prompts"
	"docmind/server/internal/adapters/storage/filesystem"
	"docmind/server/internal/adapters/storage/s3"
	"docmind/server/internal/domain"
	"docmind/server/internal/platform/config"
	"docmind/server/internal/ports"
	"docmind/server/internal/usecase"
)

// Runtime is a running set of adapters and use cases.
type Runtime struct {
	Config    config.Config
	Deps      *usecase.Deps
	UseCases  *usecase.UseCases
	Tenants   ports.TenantDirectory
	Providers *Providers
	Logger    *slog.Logger
	closers   []func()
	checks    map[string]func(context.Context) error
}

// Build connects to the configured services and returns the runtime. Close it when done.
func Build(ctx context.Context, cfg config.Config, logger *slog.Logger) (rt *Runtime, err error) {
	if logger == nil {
		logger = slog.Default()
	}
	rt = &Runtime{Config: cfg, Logger: logger, Providers: NewProviders(cfg.Providers), checks: map[string]func(context.Context) error{}}
	defer func() {
		if err != nil {
			rt.Close()
			rt = nil
		}
	}()
	d := &usecase.Deps{
		Parsers: parsers.Default(), Normalizer: chunking.NewNormalizer(), Chunker: chunking.Chunker{},
		Fusion: fusion.NewRRF(), Prompts: prompts.NewBuiltin(),
		Embeddings: rt.Providers.Embeddings, LLMs: rt.Providers.LLM,
		Limits: usecase.Limits{
			MaxUploadBytes: cfg.Limits.MaxUploadBytes, MaxQueryChars: cfg.Limits.MaxQueryChars, MaxTopK: cfg.Limits.MaxTopK,
			RatePerKeyPerMinute: cfg.Limits.RatePerKeyPerMinute, RatePerTenantPerMinute: cfg.Limits.RatePerTenantPerMinute,
			JobMaxAttempts: cfg.Limits.JobMaxAttempts, StoreQueryText: cfg.Limits.StoreQueryText,
		},
		DefaultConfig: cfg.DefaultKB,
	}
	// The process cache and rate limiter are used unless a Valkey URL is configured.
	local := memory.New(cfg.APIKeyPepper)
	d.Cache, d.RateLimiter = local.Cache, local.RateLimiter

	switch cfg.StorageBackend {
	case "memory":
		d.Repository, d.VectorIndex = local.Repository, local.VectorIndex
		d.LexicalIndexes = map[string]ports.LexicalIndex{domain.RetrieverLexical: local.LexicalIndex}
		d.JobQueue, d.AuditLog, d.ObjectStorage = local.JobQueue, local.AuditLog, local.ObjectStorage
		rt.Tenants = local.Tenants
	default:
		db, err := postgres.Connect(ctx, cfg.Database.URL, cfg.Database.PoolMin, cfg.Database.PoolMax)
		if err != nil {
			return nil, err
		}
		rt.closers = append(rt.closers, db.Close)
		rt.checks["database"] = db.Ping
		tenants, err := postgres.NewTenantDirectory(db, cfg.APIKeyPepper)
		if err != nil {
			return nil, err
		}
		d.Repository, d.VectorIndex = postgres.NewRepository(db), postgres.NewVectorIndex(db)
		d.LexicalIndexes = map[string]ports.LexicalIndex{domain.RetrieverLexical: postgres.NewLexicalIndex(db)}
		d.JobQueue, d.AuditLog = postgres.NewJobQueue(db), postgres.NewAuditLog(db)
		rt.Tenants = tenants
	}
	d.Tenants = rt.Tenants

	switch cfg.ObjectStorage.Backend {
	case "s3":
		sc := cfg.ObjectStorage.S3
		st, err := s3.New(ctx, s3.Config{
			Bucket: sc.Bucket, Endpoint: sc.Endpoint, Region: sc.Region, AccessKeyID: sc.AccessKeyID,
			SecretAccessKey: sc.SecretAccessKey, PathStyle: sc.PathStyle, CreateBucket: sc.CreateBucket, Timeout: sc.Timeout,
		})
		if err != nil {
			return nil, err
		}
		if sc.CreateBucket {
			if err := st.EnsureBucket(ctx); err != nil {
				return nil, err
			}
		}
		rt.checks["object_storage"] = st.Ping
		d.ObjectStorage = st
	case "filesystem":
		st, err := filesystem.New(cfg.ObjectStorage.Path)
		if err != nil {
			return nil, err
		}
		d.ObjectStorage = st
	default:
		d.ObjectStorage = local.ObjectStorage
	}

	if cfg.CacheURL != "" {
		client, err := valkey.Connect(cfg.CacheURL)
		if err != nil {
			return nil, err
		}
		rt.closers = append(rt.closers, func() { _ = client.Close() })
		rt.checks["cache"] = client.Ping
		d.Cache, d.RateLimiter = client.Cache(), client.RateLimiter()
	}

	rt.Deps = d
	rt.UseCases = usecase.New(d)
	return rt, nil
}

// Close releases every connection, newest first.
func (r *Runtime) Close() {
	for i := len(r.closers) - 1; i >= 0; i-- {
		r.closers[i]()
	}
	r.closers = nil
}

// Check runs the readiness checks and returns the names of the failed ones, sorted.
func (r *Runtime) Check(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	failed := []string{}
	for name, probe := range r.checks {
		if err := probe(ctx); err != nil {
			r.Logger.Warn("readiness check failed", "check", name, "error", err.Error())
			failed = append(failed, name)
		}
	}
	sort.Strings(failed)
	return failed
}
