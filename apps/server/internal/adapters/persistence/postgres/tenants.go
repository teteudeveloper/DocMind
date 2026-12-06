package postgres

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// TenantDirectory manages tenants, quotas and API keys.
type TenantDirectory struct {
	db     *DB
	pepper string
}

func NewTenantDirectory(db *DB, pepper string) (*TenantDirectory, error) {
	if pepper == "" {
		return nil, domain.InvalidArgument("DOCMIND_API_KEY_PEPPER is required.")
	}
	return &TenantDirectory{db: db, pepper: pepper}, nil
}

func cliEvent(tenantID domain.ID, action, resourceType, resourceID string, details map[string]any) domain.AuditEvent {
	return domain.AuditEvent{TenantID: tenantID, Interface: domain.InterfaceCLI, Action: action, Outcome: domain.OutcomeSuccess,
		ResourceType: resourceType, ResourceID: resourceID, Details: details}
}

func (t *TenantDirectory) CreateTenant(ctx context.Context, slug, name string) (domain.Tenant, error) {
	id := domain.NewID()
	err := t.db.tenant(ctx, adminCtx(id), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO tenants (id, slug, name) VALUES ($1, $2, $3)", id, slug, name)
		return err
	})
	if isUniqueViolation(err) {
		return domain.Tenant{}, domain.Conflict("Tenant '%s' already exists.", slug)
	}
	if err != nil {
		return domain.Tenant{}, err
	}
	return domain.Tenant{ID: id, Slug: slug, Name: name, Settings: map[string]any{}}, nil
}

func (t *TenantDirectory) GetTenant(ctx context.Context, slug string) (domain.Tenant, error) {
	var out domain.Tenant
	err := t.db.system(ctx, func(tx pgx.Tx) error {
		var status string
		return tx.QueryRow(ctx, "SELECT id, slug, name, status, settings FROM docmind_tenant_by_slug($1)", slug).
			Scan(&out.ID, &out.Slug, &out.Name, &status, &out.Settings)
	})
	if isNoRows(err) {
		return out, domain.NotFound("Tenant '%s' does not exist.", slug)
	}
	out.Settings = nonNil(out.Settings)
	return out, err
}

func (t *TenantDirectory) GetQuotas(ctx context.Context, tenantID domain.ID) (domain.TenantQuotas, error) {
	var settings map[string]any
	err := t.db.tenant(ctx, adminCtx(tenantID), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT settings FROM tenants WHERE id = $1", tenantID).Scan(&settings)
	})
	if isNoRows(err) {
		return domain.TenantQuotas{}, domain.NotFound("Tenant does not exist.")
	}
	if err != nil {
		return domain.TenantQuotas{}, err
	}
	return domain.QuotasFromSettings(settings)
}

func (t *TenantDirectory) SetQuotas(ctx context.Context, tenantID domain.ID, quotas domain.TenantQuotas) error {
	if err := quotas.Validate(); err != nil {
		return err
	}
	return t.db.tenant(ctx, adminCtx(tenantID), func(tx pgx.Tx) error {
		var id domain.ID
		err := tx.QueryRow(ctx, "UPDATE tenants SET settings = jsonb_set(settings, '{quotas}', $2::jsonb, true) WHERE id = $1 RETURNING id",
			tenantID, quotas.ToSettings()).Scan(&id)
		if isNoRows(err) {
			return domain.NotFound("Tenant does not exist.")
		}
		if err != nil {
			return err
		}
		return insertAudit(ctx, tx, cliEvent(tenantID, "tenant.quota_update", "tenant", tenantID.String(), quotas.ToSettings()))
	})
}

func roleStrings(roles []domain.Role) []string {
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = string(r)
	}
	sort.Strings(out)
	return out
}

func toRoles(values []string) []domain.Role {
	out := make([]domain.Role, len(values))
	for i, v := range values {
		out[i] = domain.Role(v)
	}
	return out
}

func (t *TenantDirectory) IssueAPIKey(ctx context.Context, tenantID domain.ID, principalName string, roles []domain.Role) (ports.IssuedAPIKey, error) {
	key, prefix, secret := domain.GenerateAPIKey()
	principalID := domain.NewID()
	names := roleStrings(roles)
	err := t.db.tenant(ctx, adminCtx(tenantID), func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1)", tenantID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return domain.NotFound("Tenant does not exist.")
		}
		if _, err := tx.Exec(ctx, "INSERT INTO principals (id, tenant_id, name) VALUES ($1, $2, $3)", principalID, tenantID, principalName); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO api_keys (id, tenant_id, principal_id, key_prefix, key_hash, roles) VALUES ($1, $2, $3, $4, $5, $6)",
			domain.NewID(), tenantID, principalID, prefix, domain.HashSecret(secret, t.pepper), names); err != nil {
			return err
		}
		return insertAudit(ctx, tx, cliEvent(tenantID, "api_key.issue", "api_key", prefix,
			map[string]any{"principal": principalName, "roles": names}))
	})
	if err != nil {
		return ports.IssuedAPIKey{}, err
	}
	return ports.IssuedAPIKey{Key: key, KeyPrefix: prefix, PrincipalID: principalID, Roles: toRoles(names)}, nil
}

func (t *TenantDirectory) ListAPIKeys(ctx context.Context, tenantID domain.ID) ([]ports.APIKeyInfo, error) {
	var out []ports.APIKeyInfo
	err := t.db.tenant(ctx, adminCtx(tenantID), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			"SELECT k.key_prefix, k.principal_id, p.name, k.roles, k.revoked_at IS NOT NULL FROM api_keys k "+
				"JOIN principals p ON p.id = k.principal_id WHERE k.tenant_id = $1 ORDER BY k.created_at, k.id", tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k ports.APIKeyInfo
			var roles []string
			if err := rows.Scan(&k.KeyPrefix, &k.PrincipalID, &k.PrincipalName, &roles, &k.Revoked); err != nil {
				return err
			}
			k.Roles = toRoles(roles)
			out = append(out, k)
		}
		return rows.Err()
	})
	return out, err
}

func (t *TenantDirectory) RevokeAPIKey(ctx context.Context, tenantID domain.ID, keyPrefix string) error {
	return t.db.tenant(ctx, adminCtx(tenantID), func(tx pgx.Tx) error {
		var id domain.ID
		err := tx.QueryRow(ctx, "UPDATE api_keys SET revoked_at = COALESCE(revoked_at, now()) WHERE tenant_id = $1 AND key_prefix = $2 RETURNING id",
			tenantID, keyPrefix).Scan(&id)
		if isNoRows(err) {
			return domain.NotFound("API key does not exist.")
		}
		if err != nil {
			return err
		}
		return insertAudit(ctx, tx, cliEvent(tenantID, "api_key.revoke", "api_key", keyPrefix, map[string]any{}))
	})
}

func (t *TenantDirectory) Authenticate(ctx context.Context, apiKey string, iface domain.Interface) (domain.TenantContext, error) {
	prefix, secret, err := domain.ParseAPIKey(apiKey)
	if err != nil {
		return domain.TenantContext{}, err
	}
	var tenantID, principalID domain.ID
	var hash []byte
	var roles []string
	err = t.db.system(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT tenant_id, principal_id, key_hash, roles FROM docmind_authenticate($1)", prefix).
			Scan(&tenantID, &principalID, &hash, &roles)
	})
	if isNoRows(err) || (err == nil && !domain.VerifySecret(secret, t.pepper, hash)) {
		return domain.TenantContext{}, domain.Unauthenticated("Invalid API key.")
	}
	if err != nil {
		return domain.TenantContext{}, err
	}
	return domain.TenantContext{TenantID: tenantID, PrincipalID: principalID, Roles: toRoles(roles), Interface: iface}, nil
}
