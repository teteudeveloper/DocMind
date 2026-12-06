package domain

import (
	"slices"
	"strings"
)

// Role of an API key. admin includes writer, writer includes reader.
type Role string

const (
	RoleReader Role = "reader"
	RoleWriter Role = "writer"
	RoleAdmin  Role = "admin"
)

var roleRank = map[Role]int{RoleReader: 1, RoleWriter: 2, RoleAdmin: 3}

// ParseRole validates a role name.
func ParseRole(value string) (Role, error) {
	r := Role(strings.TrimSpace(strings.ToLower(value)))
	if _, ok := roleRank[r]; !ok {
		return "", InvalidArgument("Unknown role '%s'. Use reader, writer or admin.", value)
	}
	return r, nil
}

// ParseRoles parses a comma-separated list of roles.
func ParseRoles(csv string) ([]Role, error) {
	var out []Role
	for _, part := range strings.Split(csv, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		r, err := ParseRole(part)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, InvalidArgument("At least one role is required.")
	}
	slices.Sort(out)
	return out, nil
}

// Interface names the entry point of a call.
type Interface string

const (
	InterfaceAPI     Interface = "api"
	InterfaceMCP     Interface = "mcp"
	InterfaceCLI     Interface = "cli"
	InterfaceWorker  Interface = "worker"
	InterfaceLibrary Interface = "library"
)

// TenantContext says who is calling, for which tenant. Interfaces build it from the credential only.
type TenantContext struct {
	TenantID    ID
	PrincipalID ID
	Roles       []Role
	Interface   Interface
	TraceID     string
}

// Has reports whether the caller has the role or a stronger one.
func (t TenantContext) Has(role Role) bool {
	needed := roleRank[role]
	for _, r := range t.Roles {
		if roleRank[r] >= needed {
			return true
		}
	}
	return false
}

// Require returns PermissionDenied when the caller lacks the role.
func (t TenantContext) Require(role Role) error {
	if !t.Has(role) {
		return PermissionDenied("Role '%s' is required.", role)
	}
	return nil
}

// AsWorker is the context the ingestion worker uses for a job of this tenant.
func (t TenantContext) AsWorker() TenantContext {
	return TenantContext{TenantID: t.TenantID, PrincipalID: t.PrincipalID, Roles: []Role{RoleAdmin}, Interface: InterfaceWorker, TraceID: t.TraceID}
}

// WithTrace returns a copy with the trace id set.
func (t TenantContext) WithTrace(traceID string) TenantContext {
	t.TraceID = traceID
	return t
}
