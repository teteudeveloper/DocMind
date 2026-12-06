package mcp_test

import "docmind/server/internal/ports"

func portsFilter(action string) ports.AuditFilter {
	return ports.AuditFilter{Action: action, Limit: 100}
}
