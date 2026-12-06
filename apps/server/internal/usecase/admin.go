package usecase

import (
	"context"
	"math"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// MaxAuditEvents is the largest page of audit events.
const MaxAuditEvents = 1000

// DailyRequestsKey is the rate limiter key of the daily request quota.
const DailyRequestsKey = "requests"

// UsageView is the quotas and current usage of a tenant.
type UsageView struct {
	Quotas domain.TenantQuotas
	Usage  domain.TenantUsage
}

// Admin holds the quota and audit use cases.
type Admin struct{ deps *Deps }

// Usage returns the quotas and current usage of the tenant.
func (u *Admin) Usage(ctx context.Context, tc domain.TenantContext) (UsageView, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return UsageView{}, err
	}
	var quotas domain.TenantQuotas
	if u.deps.Tenants != nil {
		var err error
		if quotas, err = u.deps.Tenants.GetQuotas(ctx, tc.TenantID); err != nil {
			return UsageView{}, err
		}
	}
	usage, err := u.deps.Repository.GetUsage(ctx, tc)
	if err != nil {
		return UsageView{}, err
	}
	if u.deps.RateLimiter != nil {
		if n, err := u.deps.RateLimiter.CountDay(ctx, tc.TenantID, DailyRequestsKey, false); err == nil {
			usage.RequestsToday = n
		}
	}
	return UsageView{Quotas: quotas, Usage: usage}, nil
}

// AuditEvents lists audit events of the tenant, newest first. Only an administrator reads them.
func (u *Admin) AuditEvents(ctx context.Context, tc domain.TenantContext, filter ports.AuditFilter) ([]domain.AuditEvent, error) {
	if err := tc.Require(domain.RoleAdmin); err != nil {
		return nil, err
	}
	if filter.Limit < 1 || filter.Limit > MaxAuditEvents {
		return nil, domain.InvalidArgument("The limit must be between 1 and %d.", MaxAuditEvents)
	}
	return u.deps.AuditLog.ListEvents(ctx, tc, filter)
}

// RequestLimits applies, in order: a token bucket per API key, a token bucket per tenant, and the
// daily request quota of the tenant. Interfaces call it once per authenticated call.
type RequestLimits struct{ deps *Deps }

// Enforce counts the call and returns RateLimited or RequestQuotaExceeded over a limit.
func (u *RequestLimits) Enforce(ctx context.Context, tc domain.TenantContext) error {
	limiter := u.deps.RateLimiter
	if limiter == nil {
		return nil
	}
	l := u.deps.Limits
	buckets := []struct {
		key, label string
		perMinute  int
	}{
		{"key:" + tc.PrincipalID.String(), "API key", l.RatePerKeyPerMinute},
		{"tenant", "tenant", l.RatePerTenantPerMinute},
	}
	for _, b := range buckets {
		if b.perMinute <= 0 {
			continue
		}
		if err := TakeToken(ctx, limiter, tc.TenantID, b.key, b.perMinute,
			"The %s passed %d requests per minute. Retry in %d s.", b.label); err != nil {
			return err
		}
	}
	// Every request counts, so the usage screen shows the day's total even without a daily quota.
	used, err := limiter.CountDay(ctx, tc.TenantID, DailyRequestsKey, true)
	if err != nil || u.deps.Tenants == nil {
		return nil // a counter failure lets the request pass
	}
	quotas, err := u.deps.Tenants.GetQuotas(ctx, tc.TenantID)
	if err != nil {
		return err
	}
	if quotas.RequestsPerDay != nil && int64(used) > *quotas.RequestsPerDay {
		return domain.RequestQuotaExceeded("The tenant used its %d requests of the day (UTC).", *quotas.RequestsPerDay)
	}
	return nil
}

// TakeToken takes one token from a per-minute bucket. message receives (label, perMinute, wait).
func TakeToken(ctx context.Context, limiter ports.RateLimiter, tenantID domain.ID, key string, perMinute int, message, label string) error {
	d, err := limiter.Take(ctx, tenantID, key, perMinute, float64(perMinute)/60, 1)
	if err != nil || d.Allowed {
		return nil // a limiter failure lets the request pass
	}
	wait := max(int(math.Ceil(d.RetryAfterSeconds)), 1)
	var e *domain.Error
	if label == "" {
		e = domain.RateLimited(message, perMinute, wait)
	} else {
		e = domain.RateLimited(message, label, perMinute, wait)
	}
	return e.WithDetails(map[string]any{"retry_after_seconds": wait})
}
