package postgres

import (
	"context"
	"embed"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Migrations are numbered SQL files applied once, in order, as the database owner. After them,
// the runner makes sure the application login role (the user of the application URL) exists,
// has the password of that URL and belongs to docmind_app_group.

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	migrationName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)
	roleName      = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
)

// Migration is one embedded SQL file.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// LoadMigrations returns the embedded migrations sorted by version.
func LoadMigrations() ([]Migration, error) {
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		raw, err := migrationFiles.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		v, _ := strconv.Atoi(m[1])
		out = append(out, Migration{Version: v, Name: e.Name(), SQL: string(raw)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// AppCredentials extracts and validates the role name and password of the application URL.
func AppCredentials(appURL string) (user, password string, err error) {
	u, err := url.Parse(appURL)
	if err != nil {
		return "", "", fmt.Errorf("invalid application database URL: %w", err)
	}
	if u.User != nil {
		user = u.User.Username()
		password, _ = u.User.Password()
	}
	if !roleName.MatchString(user) {
		return "", "", fmt.Errorf("invalid application role name '%s'", user)
	}
	if password == "" {
		return "", "", fmt.Errorf("the application database URL must contain a password")
	}
	return user, password, nil
}

// Migrate applies pending migrations and returns the names of the applied files. With appURL it
// also configures the application role.
func Migrate(ctx context.Context, ownerURL, appURL string) ([]string, error) {
	migrations, err := LoadMigrations()
	if err != nil {
		return nil, err
	}
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS docmind_schema_migrations ("+
		" version int PRIMARY KEY, name text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, "SELECT version FROM docmind_schema_migrations")
	if err != nil {
		return nil, err
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil {
		return nil, err
	}
	applied := map[int]bool{}
	for _, v := range versions {
		applied[int(v)] = true
	}
	done := []string{}
	for _, m := range migrations {
		if applied[m.Version] {
			continue
		}
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// No arguments: the simple protocol runs every statement of the file.
			if _, err := tx.Exec(ctx, m.SQL); err != nil {
				return fmt.Errorf("%s: %w", m.Name, err)
			}
			_, err := tx.Exec(ctx, "INSERT INTO docmind_schema_migrations (version, name) VALUES ($1, $2)", m.Version, m.Name)
			return err
		})
		if err != nil {
			return done, err
		}
		done = append(done, m.Name)
	}
	if appURL != "" {
		if err := ensureAppRole(ctx, conn, appURL); err != nil {
			return done, err
		}
	}
	return done, nil
}

func ensureAppRole(ctx context.Context, conn *pgx.Conn, appURL string) error {
	user, password, err := AppCredentials(appURL)
	if err != nil {
		return err
	}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", user).Scan(&exists); err != nil {
		return err
	}
	var quotedUser, quotedPassword string
	if err := conn.QueryRow(ctx, "SELECT quote_ident($1), quote_literal($2)", user, password).Scan(&quotedUser, &quotedPassword); err != nil {
		return err
	}
	verb := "CREATE"
	if exists {
		verb = "ALTER"
	}
	if _, err := conn.Exec(ctx, fmt.Sprintf("%s ROLE %s LOGIN PASSWORD %s", verb, quotedUser, quotedPassword)); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "GRANT docmind_app_group TO "+quotedUser)
	return err
}

// CurrentVersion returns the highest applied migration, or 0 for an empty database.
func CurrentVersion(ctx context.Context, dbURL string) (int, error) {
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx)
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass('docmind_schema_migrations') IS NOT NULL").Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	var v int
	err = conn.QueryRow(ctx, "SELECT coalesce(max(version), 0) FROM docmind_schema_migrations").Scan(&v)
	return v, err
}
