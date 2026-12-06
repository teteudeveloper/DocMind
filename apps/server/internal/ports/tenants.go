package ports

import (
	"context"

	"docmind/server/internal/domain"
)

// IssuedAPIKey is shown once; the key itself is never stored.
type IssuedAPIKey struct {
	Key         string
	KeyPrefix   string
	PrincipalID domain.ID
	Roles       []domain.Role
}

// APIKeyInfo is a key as listed to an administrator. It never contains the secret.
type APIKeyInfo struct {
	KeyPrefix     string
	PrincipalID   domain.ID
	PrincipalName string
	Roles         []domain.Role
	Revoked       bool
}

// TenantDirectory manages tenants, quotas and API keys, and authenticates keys.
type TenantDirectory interface {
	CreateTenant(ctx context.Context, slug, name string) (domain.Tenant, error)
	GetTenant(ctx context.Context, slug string) (domain.Tenant, error)
	GetQuotas(ctx context.Context, tenantID domain.ID) (domain.TenantQuotas, error)
	// SetQuotas replaces the quotas and records tenant.quota_update.
	SetQuotas(ctx context.Context, tenantID domain.ID, quotas domain.TenantQuotas) error
	// IssueAPIKey creates the key and records api_key.issue.
	IssueAPIKey(ctx context.Context, tenantID domain.ID, principalName string, roles []domain.Role) (IssuedAPIKey, error)
	ListAPIKeys(ctx context.Context, tenantID domain.ID) ([]APIKeyInfo, error)
	// RevokeAPIKey revokes the key and records api_key.revoke. NotFound for another tenant.
	RevokeAPIKey(ctx context.Context, tenantID domain.ID, keyPrefix string) error
	// Authenticate returns Unauthenticated for unknown, revoked or expired keys.
	Authenticate(ctx context.Context, apiKey string, iface domain.Interface) (TC, error)
}
