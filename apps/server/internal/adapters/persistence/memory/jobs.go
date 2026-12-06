package memory

import (
	"context"
	"time"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// JobQueue is the in-memory job queue with leases.
type JobQueue struct{ s *Store }

func (q *JobQueue) Enqueue(_ context.Context, tc domain.TenantContext, in ports.EnqueueInput) (domain.IngestionJob, error) {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	principal := tc.PrincipalID
	input := map[string]any{}
	for k, v := range in.Input {
		input[k] = v
	}
	job := domain.IngestionJob{
		ID: domain.NewID(), TenantID: tc.TenantID, Kind: in.Kind, Status: domain.JobPending, Input: input,
		KnowledgeBaseID: in.KnowledgeBaseID, RequestedBy: &principal, CreatedAt: q.s.stamp(),
	}
	q.s.tenant(tc.TenantID).jobs[job.ID] = job
	return job, nil
}

func (q *JobQueue) Get(_ context.Context, tc domain.TenantContext, id domain.ID) (domain.IngestionJob, error) {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	return q.get(tc, id)
}

func (q *JobQueue) get(tc domain.TenantContext, id domain.ID) (domain.IngestionJob, error) {
	job, ok := q.s.tenant(tc.TenantID).jobs[id]
	if !ok {
		return domain.IngestionJob{}, domain.NotFound("Job does not exist.")
	}
	job.Steps = append([]domain.IngestionStep(nil), job.Steps...)
	return job, nil
}

func (q *JobQueue) Claim(_ context.Context, workerID string, lease time.Duration) (*ports.ClaimedJob, error) {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	var best *domain.IngestionJob
	for _, d := range q.s.data {
		for _, job := range d.jobs {
			if job.Status != domain.JobPending {
				continue
			}
			if best == nil || job.CreatedAt.Before(*best.CreatedAt) ||
				(job.CreatedAt.Equal(*best.CreatedAt) && job.ID.String() < best.ID.String()) {
				j := job
				best = &j
			}
		}
	}
	if best == nil {
		return nil, nil
	}
	job := *best
	job.Status, job.Attempt, job.StartedAt = domain.JobRunning, job.Attempt+1, q.s.stamp()
	q.s.tenant(job.TenantID).jobs[job.ID] = job
	q.s.leases[job.ID] = &jobLease{workerID: workerID, until: q.s.now().Add(lease)}
	principal := job.TenantID
	if job.RequestedBy != nil {
		principal = *job.RequestedBy
	}
	tc := domain.TenantContext{TenantID: job.TenantID, PrincipalID: principal, Roles: []domain.Role{domain.RoleAdmin}, Interface: domain.InterfaceWorker}
	return &ports.ClaimedJob{Job: job, TC: tc}, nil
}

func (q *JobQueue) Heartbeat(_ context.Context, jobID domain.ID, workerID string, lease time.Duration) error {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	if l, ok := q.s.leases[jobID]; ok && l.workerID == workerID {
		l.until = q.s.now().Add(lease)
	}
	return nil
}

func (q *JobQueue) RecordStep(_ context.Context, tc domain.TenantContext, jobID domain.ID, step domain.IngestionStep) error {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	job, err := q.get(tc, jobID)
	if err != nil {
		return err
	}
	steps := make([]domain.IngestionStep, 0, len(job.Steps)+1)
	for _, s := range job.Steps {
		if s.Name != step.Name || !sameID(s.DocumentID, step.DocumentID) {
			steps = append(steps, s)
		}
	}
	job.Steps = append(steps, step)
	q.s.tenant(tc.TenantID).jobs[jobID] = job
	return nil
}

func sameID(a, b *domain.ID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (q *JobQueue) Complete(_ context.Context, tc domain.TenantContext, jobID domain.ID, result map[string]any) error {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	job, err := q.get(tc, jobID)
	if err != nil {
		return err
	}
	job.Status, job.Result, job.FinishedAt = domain.JobSucceeded, result, q.s.stamp()
	q.s.tenant(tc.TenantID).jobs[jobID] = job
	delete(q.s.leases, jobID)
	return nil
}

func (q *JobQueue) Fail(_ context.Context, tc domain.TenantContext, jobID domain.ID, errInfo map[string]any, retry bool, maxAttempts int) error {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	job, err := q.get(tc, jobID)
	if err != nil {
		return err
	}
	job.Error = errInfo
	if retry && job.Attempt < maxAttempts {
		job.Status, job.FinishedAt = domain.JobPending, nil
	} else {
		job.Status, job.FinishedAt = domain.JobFailed, q.s.stamp()
	}
	q.s.tenant(tc.TenantID).jobs[jobID] = job
	delete(q.s.leases, jobID)
	return nil
}

func (q *JobQueue) RequeueExpired(_ context.Context, maxAttempts int) (int, error) {
	q.s.mu.Lock()
	defer q.s.mu.Unlock()
	now := q.s.now()
	n := 0
	for _, d := range q.s.data {
		for id, job := range d.jobs {
			l, ok := q.s.leases[id]
			if job.Status != domain.JobRunning || !ok || l.until.After(now) {
				continue
			}
			job.Error = map[string]any{"code": "lease_expired", "message": "Worker lease expired."}
			if job.Attempt < maxAttempts {
				job.Status = domain.JobPending
			} else {
				job.Status, job.FinishedAt = domain.JobFailed, q.s.stamp()
			}
			d.jobs[id] = job
			delete(q.s.leases, id)
			n++
		}
	}
	return n, nil
}

// AuditLog keeps audit events and query logs in the store.
type AuditLog struct{ s *Store }

func (a *AuditLog) Record(_ context.Context, tc domain.TenantContext, event domain.AuditEvent) error {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	event.CreatedAt = a.s.stamp()
	d := a.s.tenant(tc.TenantID)
	d.audit = append(d.audit, event)
	return nil
}

func (a *AuditLog) RecordQuery(_ context.Context, tc domain.TenantContext, entry domain.QueryLogEntry) error {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	d := a.s.tenant(tc.TenantID)
	d.queries = append(d.queries, entry)
	return nil
}

func (a *AuditLog) ListEvents(_ context.Context, tc domain.TenantContext, f ports.AuditFilter) ([]domain.AuditEvent, error) {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	events := a.s.tenant(tc.TenantID).audit
	out := make([]domain.AuditEvent, 0)
	for i := len(events) - 1; i >= 0 && len(out) < f.Limit; i-- {
		e := events[i]
		if (f.Action == "" || e.Action == f.Action) && (f.Outcome == "" || e.Outcome == f.Outcome) {
			out = append(out, e)
		}
	}
	return out, nil
}

// Queries returns the query log of a tenant (for tests).
func (a *AuditLog) Queries(tenantID domain.ID) []domain.QueryLogEntry {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	return append([]domain.QueryLogEntry(nil), a.s.tenant(tenantID).queries...)
}

var (
	_ ports.JobQueue = (*JobQueue)(nil)
	_ ports.AuditLog = (*AuditLog)(nil)
)
