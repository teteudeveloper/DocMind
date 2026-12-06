// Package ports declares the interfaces implemented by adapters.
//
// Rules:
//   - Every method that reads or writes customer data receives a domain.TenantContext.
//   - ObjectStorage and Cache adapters prefix every key with "{tenant_id}/" themselves.
//   - Methods return domain errors (*domain.Error) for expected failures.
package ports

import "docmind/server/internal/domain"

// TC is shorthand for the tenant context every data method receives.
type TC = domain.TenantContext
