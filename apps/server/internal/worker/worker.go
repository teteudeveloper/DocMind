// Package worker runs ingestion jobs from the queue.
//
// A worker claims jobs with a lease, renews the lease while a job runs (every lease/3), and every
// 30 seconds returns to the queue the jobs whose lease expired (a worker that crashed).
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"docmind/server/internal/ports"
	"docmind/server/internal/usecase"
)

// RequeueEvery is how often expired leases are returned to the queue.
const RequeueEvery = 30 * time.Second

// Options configure a worker. Zero values use the defaults.
type Options struct {
	ID           string        // default: hostname-pid
	Concurrency  int           // default 2
	PollInterval time.Duration // default 1s
	Lease        time.Duration // default 10m
}

// Worker runs ingestion jobs.
type Worker struct {
	uc          *usecase.UseCases
	queue       ports.JobQueue
	log         *slog.Logger
	opts        Options
	maxAttempts int
}

// New returns a worker over the use cases.
func New(uc *usecase.UseCases, log *slog.Logger, opts Options) *Worker {
	if opts.ID == "" {
		host, _ := os.Hostname()
		opts.ID = fmt.Sprintf("%s-%d", host, os.Getpid())
	}
	if opts.Concurrency < 1 {
		opts.Concurrency = 2
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if opts.Lease <= 0 {
		opts.Lease = 10 * time.Minute
	}
	if log == nil {
		log = slog.Default()
	}
	return &Worker{uc: uc, queue: uc.Deps.JobQueue, log: log, opts: opts, maxAttempts: max(uc.Deps.Limits.JobMaxAttempts, 1)}
}

// ID returns the worker id written in the leases.
func (w *Worker) ID() string { return w.opts.ID }

func (w *Worker) heartbeat(ctx context.Context, claimed *ports.ClaimedJob) {
	interval := max(w.opts.Lease/3, time.Second)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := w.queue.Heartbeat(ctx, claimed.Job.ID, w.opts.ID, w.opts.Lease); err != nil && ctx.Err() == nil {
				w.log.Warn("heartbeat failed", "job_id", claimed.Job.ID.String(), "error", err.Error())
			}
		}
	}
}

// Process runs one claimed job. A panic fails the job with a retry.
func (w *Worker) Process(ctx context.Context, claimed *ports.ClaimedJob) {
	beatCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); w.heartbeat(beatCtx, claimed) }()
	defer func() {
		stop()
		wg.Wait()
	}()
	started := time.Now()
	err := func() (err error) {
		defer func() {
			if p := recover(); p != nil {
				w.log.Error("job crashed", "job_id", claimed.Job.ID.String(), "panic", fmt.Sprint(p))
				err = w.queue.Fail(context.WithoutCancel(ctx), claimed.TC, claimed.Job.ID,
					map[string]any{"code": "internal", "message": "The worker crashed while running the job."}, true, w.maxAttempts)
			}
		}()
		return w.uc.Ingestion.Run(ctx, *claimed)
	}()
	if err != nil {
		w.log.Error("job outcome not recorded", "job_id", claimed.Job.ID.String(), "error", err.Error())
		return
	}
	w.log.Info("job finished", "job_id", claimed.Job.ID.String(), "tenant_id", claimed.TC.TenantID.String(),
		"attempt", claimed.Job.Attempt, "duration_ms", time.Since(started).Milliseconds())
}

// RunUntilIdle runs pending jobs one by one until the queue is empty. It returns the number run.
func (w *Worker) RunUntilIdle(ctx context.Context) (int, error) {
	n := 0
	for ctx.Err() == nil {
		claimed, err := w.queue.Claim(ctx, w.opts.ID, w.opts.Lease)
		if err != nil {
			return n, err
		}
		if claimed == nil {
			return n, nil
		}
		w.Process(ctx, claimed)
		n++
	}
	return n, ctx.Err()
}

// Run claims and runs jobs until ctx is done, then waits for the running jobs.
func (w *Worker) Run(ctx context.Context) {
	w.log.Info("worker started", "worker_id", w.opts.ID, "concurrency", w.opts.Concurrency)
	slots := make(chan struct{}, w.opts.Concurrency)
	var wg sync.WaitGroup
	defer func() {
		wg.Wait()
		w.log.Info("worker stopped", "worker_id", w.opts.ID)
	}()
	// Running jobs finish even after ctx is done, so their outcome is recorded.
	jobCtx := context.WithoutCancel(ctx)
	nextRequeue := time.Time{}
	for ctx.Err() == nil {
		if time.Now().After(nextRequeue) {
			if n, err := w.queue.RequeueExpired(ctx, w.maxAttempts); err != nil {
				w.log.Warn("requeue failed", "error", err.Error())
			} else if n > 0 {
				w.log.Warn("requeued expired jobs", "count", n)
			}
			nextRequeue = time.Now().Add(RequeueEvery)
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		claimed, err := w.queue.Claim(ctx, w.opts.ID, w.opts.Lease)
		if err != nil || claimed == nil {
			<-slots
			if err != nil && ctx.Err() == nil {
				w.log.Warn("claim failed", "error", err.Error())
			}
			select {
			case <-ctx.Done():
			case <-time.After(w.opts.PollInterval):
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			w.Process(jobCtx, claimed)
		}()
	}
}
