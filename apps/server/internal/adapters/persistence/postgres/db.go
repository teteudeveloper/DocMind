// Package postgres implements the knowledge, index, queue, audit and tenant ports on
// PostgreSQL with pgvector. Every tenant query runs in a transaction where row-level security
// restricts the rows to the tenant of the caller (app.tenant_id).
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"docmind/server/internal/domain"
)

// DB is a connection pool that uses the application role.
type DB struct {
	pool *pgxpool.Pool
}

// Connect opens a pool. minConns and maxConns of 0 keep the pgx defaults.
func Connect(ctx context.Context, url string, minConns, maxConns int32) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("invalid database URL: %w", err)
	}
	if minConns > 0 {
		cfg.MinConns = minConns
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &DB{pool: pool}, nil
}

// Close closes the pool.
func (db *DB) Close() { db.pool.Close() }

// Ping checks that the database answers.
func (db *DB) Ping(ctx context.Context) error {
	var one int
	return db.pool.QueryRow(ctx, "SELECT 1").Scan(&one)
}

// tenant runs fn in a transaction where RLS restricts every query to tc.TenantID.
func (db *DB) tenant(ctx context.Context, tc domain.TenantContext, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tc.TenantID.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

// system runs fn in a transaction without a tenant. RLS hides every tenant row: use the
// SECURITY DEFINER functions.
func (db *DB) system(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db.pool, fn)
}

func adminCtx(tenantID domain.ID) domain.TenantContext {
	return domain.TenantContext{TenantID: tenantID, PrincipalID: tenantID, Roles: []domain.Role{domain.RoleAdmin}, Interface: domain.InterfaceCLI}
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func idStrings(ids []domain.ID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
