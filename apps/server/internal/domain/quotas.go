package domain

import "encoding/json"

// TenantUsage is what a tenant stores now. Bytes count versions in indexing and published.
type TenantUsage struct {
	Documents     int
	Bytes         int64
	RequestsToday int // UTC day; filled by GetUsage from the rate limiter
}

// TenantQuotas are the limits of a tenant, stored in tenants.settings["quotas"]. nil: no limit.
type TenantQuotas struct {
	Documents      *int64 `json:"documents,omitempty"`
	Bytes          *int64 `json:"bytes,omitempty"`
	RequestsPerDay *int64 `json:"requests_per_day,omitempty"`
}

// Validate rejects negative limits.
func (q TenantQuotas) Validate() error {
	for name, v := range map[string]*int64{"documents": q.Documents, "bytes": q.Bytes, "requests_per_day": q.RequestsPerDay} {
		if v != nil && *v < 0 {
			return InvalidArgument("The quota '%s' must be a whole number of 0 or more.", name)
		}
	}
	return nil
}

// QuotasFromSettings reads the quotas of a tenant settings object.
func QuotasFromSettings(settings map[string]any) (TenantQuotas, error) {
	raw, ok := settings["quotas"]
	if !ok || raw == nil {
		return TenantQuotas{}, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return TenantQuotas{}, InvalidArgument("Invalid quotas: %v.", err)
	}
	var q TenantQuotas
	if err := json.Unmarshal(encoded, &q); err != nil {
		return TenantQuotas{}, InvalidArgument("The quotas must be whole numbers of 0 or more.")
	}
	return q, q.Validate()
}

// ToSettings returns the JSON object stored under settings["quotas"].
func (q TenantQuotas) ToSettings() map[string]any {
	out := map[string]any{}
	if q.Documents != nil {
		out["documents"] = *q.Documents
	}
	if q.Bytes != nil {
		out["bytes"] = *q.Bytes
	}
	if q.RequestsPerDay != nil {
		out["requests_per_day"] = *q.RequestsPerDay
	}
	return out
}

// CheckSubmit returns QuotaExceeded if storing the file would pass a limit.
func (q TenantQuotas) CheckSubmit(usage TenantUsage, newDocument bool, addedBytes int64) error {
	if newDocument && q.Documents != nil && int64(usage.Documents)+1 > *q.Documents {
		return QuotaExceeded("The tenant has %d documents; the quota is %d.", usage.Documents, *q.Documents)
	}
	if q.Bytes != nil && usage.Bytes+addedBytes > *q.Bytes {
		return QuotaExceeded("The file has %d bytes and the tenant already stores %d bytes; the quota is %d bytes.", addedBytes, usage.Bytes, *q.Bytes)
	}
	return nil
}
