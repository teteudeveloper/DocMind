// Package storage holds what the ObjectStorage adapters share.
//
// An adapter prefixes every key with "{tenant_id}/". A key that climbs out of that folder, or
// one that an HTTP client may normalize into another path, must never reach the storage.
package storage

import (
	"strings"

	"docmind/server/internal/domain"
)

// ValidateKey returns the key, or InvalidArgument for an unsafe key.
func ValidateKey(key string) (string, error) { return validate(key, false) }

// ValidatePrefix returns the prefix without a trailing "/", or InvalidArgument.
func ValidatePrefix(prefix string) (string, error) { return validate(prefix, true) }

func validate(key string, prefix bool) (string, error) {
	candidate := key
	if prefix {
		candidate = strings.TrimRight(key, "/")
	}
	bad := candidate == "" || strings.HasPrefix(candidate, "/") || strings.Contains(candidate, "\\")
	if !bad {
		for _, s := range strings.Split(candidate, "/") {
			if s == "" || s == "." || s == ".." {
				bad = true
				break
			}
		}
	}
	if !bad {
		for _, c := range candidate {
			if c < 32 {
				bad = true
				break
			}
		}
	}
	if bad {
		return "", domain.InvalidArgument("Invalid object key '%s'.", key)
	}
	return candidate, nil
}
