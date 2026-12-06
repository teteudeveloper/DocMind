package cli

import (
	"context"
	"fmt"
	"strings"

	"docmind/server/internal/adapters/persistence/postgres"
	"docmind/server/internal/bootstrap"
	"docmind/server/internal/domain"
)

func cmdDB(ctx context.Context, e *Env, args []string) error {
	if len(args) == 0 || args[0] != "upgrade" {
		return usagef("usage: docmind db upgrade")
	}
	cfg, err := e.config()
	if err != nil {
		return err
	}
	if cfg.Database.OwnerURL == "" {
		return usagef("set DOCMIND_DATABASE_OWNER_URL (database owner credentials)")
	}
	applied, err := postgres.Migrate(ctx, cfg.Database.OwnerURL, cfg.Database.URL)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Fprintln(e.Stdout, "Database is up to date.")
	} else {
		fmt.Fprintf(e.Stdout, "Applied: %s\n", strings.Join(applied, ", "))
	}
	return nil
}

func cmdTenant(ctx context.Context, e *Env, args []string) error {
	if len(args) == 0 {
		return usagef("usage: docmind tenant create <slug> [--name N] | tenant quota <slug> [options]")
	}
	switch args[0] {
	case "create":
		fs := newFlags(e, "tenant create", "tenant create <slug> [--name N]")
		name := fs.String("name", "", "display name (default: the slug)")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return usagef("give one tenant slug")
		}
		return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
			if *name == "" {
				*name = pos[0]
			}
			t, err := rt.Tenants.CreateTenant(ctx, pos[0], *name)
			if err != nil {
				return err
			}
			fmt.Fprintf(e.Stdout, "Tenant '%s' created: %s\n", t.Slug, t.ID)
			return nil
		})
	case "quota":
		fs := newFlags(e, "tenant quota", "tenant quota <slug> [--documents N] [--bytes N] [--requests-per-day N] [--clear]")
		documents := fs.Int64("documents", -1, "maximum number of documents")
		size := fs.Int64("bytes", -1, "maximum stored bytes")
		perDay := fs.Int64("requests-per-day", -1, "maximum requests per UTC day")
		clear := fs.Bool("clear", false, "remove every limit")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return usagef("give one tenant slug")
		}
		return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
			t, err := rt.Tenants.GetTenant(ctx, pos[0])
			if err != nil {
				return err
			}
			q, err := rt.Tenants.GetQuotas(ctx, t.ID)
			if err != nil {
				return err
			}
			changed := *clear || *documents >= 0 || *size >= 0 || *perDay >= 0
			if changed {
				if *clear {
					q = domain.TenantQuotas{}
				}
				if *documents >= 0 {
					q.Documents = documents
				}
				if *size >= 0 {
					q.Bytes = size
				}
				if *perDay >= 0 {
					q.RequestsPerDay = perDay
				}
				if err := rt.Tenants.SetQuotas(ctx, t.ID, q); err != nil {
					return err
				}
				fmt.Fprint(e.Stdout, "Updated: ")
			}
			fmt.Fprintf(e.Stdout, "documents=%s bytes=%s requests_per_day=%s\n", limitText(q.Documents), limitText(q.Bytes), limitText(q.RequestsPerDay))
			return nil
		})
	}
	return usagef("unknown subcommand %q", args[0])
}

func cmdKey(ctx context.Context, e *Env, args []string) error {
	if len(args) == 0 {
		return usagef("usage: docmind key create|list|revoke --tenant T")
	}
	sub := args[0]
	fs := newFlags(e, "key "+sub, "key create --tenant T [--roles reader,writer,admin] [--name N] | key list --tenant T | key revoke <prefix> --tenant T")
	tenant := fs.String("tenant", "", "tenant slug (required)")
	roles := fs.String("roles", "reader", "comma-separated roles: reader, writer, admin")
	name := fs.String("name", "cli", "principal name")
	pos, err := parse(fs, args[1:])
	if err != nil {
		return err
	}
	if *tenant == "" {
		return usagef("--tenant is required")
	}
	return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
		t, err := rt.Tenants.GetTenant(ctx, *tenant)
		if err != nil {
			return err
		}
		switch sub {
		case "create":
			parsed, err := domain.ParseRoles(*roles)
			if err != nil {
				return err
			}
			issued, err := rt.Tenants.IssueAPIKey(ctx, t.ID, *name, parsed)
			if err != nil {
				return err
			}
			fmt.Fprintln(e.Stdout, issued.Key)
			fmt.Fprintf(e.Stderr, "Roles: %s\n", roleNames(issued.Roles))
		case "list":
			keys, err := rt.Tenants.ListAPIKeys(ctx, t.ID)
			if err != nil {
				return err
			}
			for _, k := range keys {
				status := "active"
				if k.Revoked {
					status = "revoked"
				}
				fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\n", k.KeyPrefix, status, roleNames(k.Roles), k.PrincipalName)
			}
		case "revoke":
			if len(pos) != 1 {
				return usagef("give the key prefix (see 'docmind key list')")
			}
			if err := rt.Tenants.RevokeAPIKey(ctx, t.ID, pos[0]); err != nil {
				return err
			}
			fmt.Fprintf(e.Stdout, "Key '%s' revoked.\n", pos[0])
		default:
			return usagef("unknown subcommand %q", sub)
		}
		return nil
	})
}
