package memory

import (
	"context"
	"slices"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// TenantDirectory manages tenants and API keys in the store.
type TenantDirectory struct{ s *Store }

func (t *TenantDirectory) CreateTenant(_ context.Context, slug, name string) (domain.Tenant, error) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	for _, tn := range t.s.tenants {
		if tn.Slug == slug {
			return domain.Tenant{}, domain.Conflict("Tenant '%s' already exists.", slug)
		}
	}
	tn := domain.Tenant{ID: domain.NewID(), Slug: slug, Name: name, Settings: map[string]any{}}
	t.s.tenants[tn.ID] = tn
	return tn, nil
}

func (t *TenantDirectory) GetTenant(_ context.Context, slug string) (domain.Tenant, error) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	for _, tn := range t.s.tenants {
		if tn.Slug == slug {
			return tn, nil
		}
	}
	return domain.Tenant{}, domain.NotFound("Tenant '%s' does not exist.", slug)
}

func (t *TenantDirectory) audit(tenantID domain.ID, action, resourceID string, details map[string]any) {
	resourceType := "api_key"
	if action == "tenant.quota_update" {
		resourceType = "tenant"
	}
	d := t.s.tenant(tenantID)
	d.audit = append(d.audit, domain.AuditEvent{
		TenantID: tenantID, Interface: domain.InterfaceCLI, Action: action, Outcome: domain.OutcomeSuccess,
		ResourceType: resourceType, ResourceID: resourceID, Details: details, CreatedAt: t.s.stamp(),
	})
}

func (t *TenantDirectory) GetQuotas(_ context.Context, tenantID domain.ID) (domain.TenantQuotas, error) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	tn, ok := t.s.tenants[tenantID]
	if !ok {
		return domain.TenantQuotas{}, domain.NotFound("Tenant does not exist.")
	}
	return domain.QuotasFromSettings(tn.Settings)
}

func (t *TenantDirectory) SetQuotas(_ context.Context, tenantID domain.ID, quotas domain.TenantQuotas) error {
	if err := quotas.Validate(); err != nil {
		return err
	}
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	tn, ok := t.s.tenants[tenantID]
	if !ok {
		return domain.NotFound("Tenant does not exist.")
	}
	settings := map[string]any{}
	for k, v := range tn.Settings {
		settings[k] = v
	}
	settings["quotas"] = quotas.ToSettings()
	tn.Settings = settings
	t.s.tenants[tenantID] = tn
	t.audit(tenantID, "tenant.quota_update", tenantID.String(), quotas.ToSettings())
	return nil
}

func (t *TenantDirectory) IssueAPIKey(_ context.Context, tenantID domain.ID, principalName string, roles []domain.Role) (ports.IssuedAPIKey, error) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	if _, ok := t.s.tenants[tenantID]; !ok {
		return ports.IssuedAPIKey{}, domain.NotFound("Tenant does not exist.")
	}
	key, prefix, secret := domain.GenerateAPIKey()
	sorted := slices.Clone(roles)
	slices.Sort(sorted)
	rec := &keyRecord{
		tenantID: tenantID, principalID: domain.NewID(), principalName: principalName,
		keyHash: domain.HashSecret(secret, t.s.pepper), roles: sorted,
	}
	t.s.keys[prefix] = rec
	names := make([]string, len(sorted))
	for i, r := range sorted {
		names[i] = string(r)
	}
	t.audit(tenantID, "api_key.issue", prefix, map[string]any{"principal": principalName, "roles": names})
	return ports.IssuedAPIKey{Key: key, KeyPrefix: prefix, PrincipalID: rec.principalID, Roles: sorted}, nil
}

func (t *TenantDirectory) ListAPIKeys(_ context.Context, tenantID domain.ID) ([]ports.APIKeyInfo, error) {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	out := make([]ports.APIKeyInfo, 0)
	for prefix, r := range t.s.keys {
		if r.tenantID == tenantID {
			out = append(out, ports.APIKeyInfo{KeyPrefix: prefix, PrincipalID: r.principalID, PrincipalName: r.principalName, Roles: r.roles, Revoked: r.revoked})
		}
	}
	slices.SortFunc(out, func(a, b ports.APIKeyInfo) int {
		if a.KeyPrefix < b.KeyPrefix {
			return -1
		}
		if a.KeyPrefix > b.KeyPrefix {
			return 1
		}
		return 0
	})
	return out, nil
}

func (t *TenantDirectory) RevokeAPIKey(_ context.Context, tenantID domain.ID, keyPrefix string) error {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	r, ok := t.s.keys[keyPrefix]
	if !ok || r.tenantID != tenantID {
		return domain.NotFound("API key does not exist.")
	}
	r.revoked = true
	t.audit(tenantID, "api_key.revoke", keyPrefix, map[string]any{})
	return nil
}

func (t *TenantDirectory) Authenticate(_ context.Context, apiKey string, iface domain.Interface) (domain.TenantContext, error) {
	prefix, secret, err := domain.ParseAPIKey(apiKey)
	if err != nil {
		return domain.TenantContext{}, err
	}
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	r, ok := t.s.keys[prefix]
	if !ok || r.revoked || !domain.VerifySecret(secret, t.s.pepper, r.keyHash) {
		return domain.TenantContext{}, domain.Unauthenticated("Invalid API key.")
	}
	return domain.TenantContext{TenantID: r.tenantID, PrincipalID: r.principalID, Roles: slices.Clone(r.roles), Interface: iface}, nil
}

var _ ports.TenantDirectory = (*TenantDirectory)(nil)
