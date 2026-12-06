package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

const jobColumns = "id, tenant_id, knowledge_base_id, kind, status, requested_by, input, result, error, attempt, created_at, started_at, finished_at"

func scanJob(row pgx.Row) (domain.IngestionJob, error) {
	var j domain.IngestionJob
	var kind, status string
	var created time.Time
	err := row.Scan(&j.ID, &j.TenantID, &j.KnowledgeBaseID, &kind, &status, &j.RequestedBy, &j.Input, &j.Result, &j.Error,
		&j.Attempt, &created, &j.StartedAt, &j.FinishedAt)
	j.Kind, j.Status, j.CreatedAt = domain.JobKind(kind), domain.JobStatus(status), &created
	j.Input = nonNil(j.Input)
	return j, err
}

// JobQueue is the PostgreSQL job queue (FOR UPDATE SKIP LOCKED, leases).
type JobQueue struct{ db *DB }

func NewJobQueue(db *DB) *JobQueue { return &JobQueue{db: db} }

func (q *JobQueue) Enqueue(ctx context.Context, tc domain.TenantContext, in ports.EnqueueInput) (domain.IngestionJob, error) {
	var j domain.IngestionJob
	err := q.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRow(ctx,
			"INSERT INTO ingestion_jobs (id, tenant_id, knowledge_base_id, kind, status, requested_by, input) "+
				"VALUES ($1, $2, $3, $4, 'pending', $5, $6) RETURNING "+jobColumns,
			domain.NewID(), tc.TenantID, in.KnowledgeBaseID, string(in.Kind), tc.PrincipalID, nonNil(in.Input)))
		return err
	})
	return j, err
}

func (q *JobQueue) Get(ctx context.Context, tc domain.TenantContext, id domain.ID) (domain.IngestionJob, error) {
	var j domain.IngestionJob
	err := q.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRow(ctx, "SELECT "+jobColumns+" FROM ingestion_jobs WHERE tenant_id = $1 AND id = $2", tc.TenantID, id))
		if isNoRows(err) {
			return domain.NotFound("Job does not exist.")
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			"SELECT name, status, attempt, document_id, error, started_at, finished_at FROM ingestion_steps "+
				"WHERE job_id = $1 ORDER BY started_at, name", id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s domain.IngestionStep
			var status string
			if err := rows.Scan(&s.Name, &status, &s.Attempt, &s.DocumentID, &s.Error, &s.StartedAt, &s.FinishedAt); err != nil {
				return err
			}
			s.Status = domain.JobStatus(status)
			j.Steps = append(j.Steps, s)
		}
		return rows.Err()
	})
	return j, err
}

func leaseSeconds(d time.Duration) int { return max(int(d.Seconds()), 1) }

func (q *JobQueue) Claim(ctx context.Context, workerID string, lease time.Duration) (*ports.ClaimedJob, error) {
	var claimed *ports.ClaimedJob
	err := q.db.system(ctx, func(tx pgx.Tx) error {
		j, err := scanJob(tx.QueryRow(ctx, "SELECT "+jobColumns+" FROM docmind_claim_job($1, $2)", workerID, leaseSeconds(lease)))
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		principal := j.TenantID
		if j.RequestedBy != nil {
			principal = *j.RequestedBy
		}
		claimed = &ports.ClaimedJob{Job: j, TC: domain.TenantContext{
			TenantID: j.TenantID, PrincipalID: principal, Roles: []domain.Role{domain.RoleAdmin}, Interface: domain.InterfaceWorker,
		}}
		return nil
	})
	return claimed, err
}

func (q *JobQueue) Heartbeat(ctx context.Context, jobID domain.ID, workerID string, lease time.Duration) error {
	return q.db.system(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT docmind_heartbeat_job($1, $2, $3)", jobID, workerID, leaseSeconds(lease))
		return err
	})
}

func (q *JobQueue) RecordStep(ctx context.Context, tc domain.TenantContext, jobID domain.ID, s domain.IngestionStep) error {
	return q.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"INSERT INTO ingestion_steps (id, tenant_id, job_id, document_id, name, status, attempt, error, started_at, finished_at) "+
				"VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (job_id, name) DO UPDATE SET status = EXCLUDED.status, "+
				"attempt = EXCLUDED.attempt, error = EXCLUDED.error, started_at = EXCLUDED.started_at, finished_at = EXCLUDED.finished_at",
			domain.NewID(), tc.TenantID, jobID, s.DocumentID, s.Name, string(s.Status), s.Attempt, s.Error, s.StartedAt, s.FinishedAt)
		return err
	})
}

func (q *JobQueue) Complete(ctx context.Context, tc domain.TenantContext, jobID domain.ID, result map[string]any) error {
	return q.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"UPDATE ingestion_jobs SET status = 'succeeded', result = $3, finished_at = now(), locked_by = NULL, locked_until = NULL "+
				"WHERE tenant_id = $1 AND id = $2", tc.TenantID, jobID, nonNil(result))
		return err
	})
}

func (q *JobQueue) Fail(ctx context.Context, tc domain.TenantContext, jobID domain.ID, errInfo map[string]any, retry bool, maxAttempts int) error {
	return q.db.tenant(ctx, tc, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"UPDATE ingestion_jobs SET "+
				"status = CASE WHEN $4::bool AND attempt < $5::int THEN 'pending' ELSE 'failed' END, "+
				"finished_at = CASE WHEN $4::bool AND attempt < $5::int THEN NULL ELSE now() END, "+
				"error = $3, locked_by = NULL, locked_until = NULL WHERE tenant_id = $1 AND id = $2",
			tc.TenantID, jobID, nonNil(errInfo), retry, maxAttempts)
		return err
	})
}

func (q *JobQueue) RequeueExpired(ctx context.Context, maxAttempts int) (int, error) {
	var n int
	err := q.db.system(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT docmind_requeue_expired_jobs($1)", maxAttempts).Scan(&n)
	})
	return n, err
}
