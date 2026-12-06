package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"docmind/server/internal/bootstrap"
	"docmind/server/internal/domain"
	"docmind/server/internal/engine"
	"docmind/server/internal/transport/httpapi"
	"docmind/server/internal/transport/mcp"
	"docmind/server/internal/worker"
)

func cmdVersion(_ context.Context, e *Env, _ []string) error {
	native := ""
	if v := engine.NativeVersion(); v != "" {
		native = " (docmind-engine " + v + ")"
	}
	fmt.Fprintf(e.Stdout, "docmind %s backend=%s%s\n", Version, engine.Backend(), native)
	return nil
}

// listen serves h on addr until ctx is done, then shuts down gracefully.
func listen(ctx context.Context, rt *bootstrap.Runtime, addr string, h http.Handler) error {
	srv := &http.Server{
		Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout: streamed answers can last minutes.
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	rt.Logger.Info("listening", "addr", addr, "version", Version, "engine", engine.Backend())
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newWorker(rt *bootstrap.Runtime, id string) *worker.Worker {
	c := rt.Config.Worker
	return worker.New(rt.UseCases, rt.Logger, worker.Options{ID: id, Concurrency: c.Concurrency, PollInterval: c.PollInterval, Lease: c.Lease})
}

func cmdServe(ctx context.Context, e *Env, args []string) error {
	fs := newFlags(e, "serve", "serve [--addr :8080] [--embedded-worker]")
	addr := fs.String("addr", "", "listen address (default DOCMIND_ADDR)")
	embedded := fs.Bool("embedded-worker", false, "also run the ingestion worker in this process (default DOCMIND_EMBEDDED_WORKER)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	httpapi.Version = Version
	return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
		if *addr == "" {
			*addr = rt.Config.Addr
		}
		// With the memory backend, data lives in this process: the worker must run here too.
		if rt.Config.StorageBackend == "memory" {
			if err := memoryDevKey(ctx, e, rt); err != nil {
				return err
			}
		}
		runWorker := *embedded || rt.Config.EmbeddedWorker || rt.Config.StorageBackend == "memory"
		var wg sync.WaitGroup
		if runWorker {
			wg.Add(1)
			go func() { defer wg.Done(); newWorker(rt, "api-embedded").Run(ctx) }()
		}
		h := httpapi.New(httpapi.Options{
			UseCases: rt.UseCases, Tenants: rt.Tenants, Logger: rt.Logger, Ready: rt.Check,
			MCP: mcp.NewServer(rt.UseCases, rt.Tenants, rt.Logger).HTTPHandler(),
		})
		err := listen(ctx, rt, *addr, h)
		wg.Wait()
		return err
	})
}

// memoryDevKey creates the tenant "dev" and prints an admin key once. With the memory backend the
// data lives in this process, so no other command can create a key for it.
func memoryDevKey(ctx context.Context, e *Env, rt *bootstrap.Runtime) error {
	if rt.Config.Environment == "prod" {
		return usagef("DOCMIND_STORAGE_BACKEND=memory is not allowed in prod")
	}
	t, err := rt.Tenants.CreateTenant(ctx, "dev", "Dev")
	if err != nil {
		return err
	}
	key, err := rt.Tenants.IssueAPIKey(ctx, t.ID, "dev", []domain.Role{domain.RoleAdmin})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.Stderr, "Memory backend: data is lost on exit. Admin key of tenant 'dev':\n%s\n", key.Key)
	return nil
}

func cmdWorker(ctx context.Context, e *Env, args []string) error {
	fs := newFlags(e, "worker", "worker [--until-idle]")
	untilIdle := fs.Bool("until-idle", false, "process the pending jobs, then exit")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
		w := newWorker(rt, "")
		if !*untilIdle {
			w.Run(ctx)
			return nil
		}
		n, err := w.RunUntilIdle(ctx)
		fmt.Fprintf(e.Stdout, "Processed %d jobs.\n", n)
		return err
	})
}

func cmdMCP(ctx context.Context, e *Env, args []string) error {
	if len(args) == 0 || args[0] != "serve" {
		return usagef("usage: docmind mcp serve [--transport stdio|http] [--addr 127.0.0.1:8765]")
	}
	fs := newFlags(e, "mcp serve", "mcp serve [--transport stdio|http] [--addr 127.0.0.1:8765]")
	transport := fs.String("transport", "stdio", "stdio (reads DOCMIND_API_KEY) or http (reads the key of each request)")
	addr := fs.String("addr", "127.0.0.1:8765", "listen address of the http transport")
	if _, err := parse(fs, args[1:]); err != nil {
		return err
	}
	if *transport != "stdio" && *transport != "http" {
		return usagef("the transport must be 'stdio' or 'http'")
	}
	return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
		srv := mcp.NewServer(rt.UseCases, rt.Tenants, rt.Logger)
		if *transport == "http" {
			mux := http.NewServeMux()
			mux.Handle("/mcp", srv.HTTPHandler())
			return listen(ctx, rt, *addr, mux)
		}
		// stdout carries the protocol; logs already go to stderr.
		tc, err := tenantContext(ctx, e, rt, domain.InterfaceMCP)
		if err != nil {
			return err
		}
		return srv.ServeStdio(ctx, e.Stdin, e.Stdout, tc)
	})
}
