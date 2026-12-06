package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// API key format: dm_<prefix>_<secret>. The prefix is public and indexes the key. The secret has
// 32 random bytes. Storage keeps only HMAC-SHA256(secret, pepper).
const (
	KeyScheme   = "dm"
	prefixBytes = 6
	secretBytes = 32
)

// GenerateAPIKey returns (key, prefix, secret).
func GenerateAPIKey() (key, prefix, secret string) {
	p := make([]byte, prefixBytes)
	s := make([]byte, secretBytes)
	_, _ = rand.Read(p)
	_, _ = rand.Read(s)
	prefix = hex.EncodeToString(p)
	// RawURLEncoding has no "_" ambiguity problem: the parser splits only twice.
	secret = base64.RawURLEncoding.EncodeToString(s)
	return KeyScheme + "_" + prefix + "_" + secret, prefix, secret
}

// ParseAPIKey returns (prefix, secret) or Unauthenticated for a malformed key.
func ParseAPIKey(key string) (prefix, secret string, err error) {
	parts := strings.SplitN(strings.TrimSpace(key), "_", 3)
	if len(parts) != 3 || parts[0] != KeyScheme || parts[1] == "" || parts[2] == "" {
		return "", "", Unauthenticated("Invalid API key.")
	}
	return parts[1], parts[2], nil
}

// HashSecret returns HMAC-SHA256(secret) keyed by the pepper.
func HashSecret(secret, pepper string) []byte {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(secret))
	return mac.Sum(nil)
}

// VerifySecret compares in constant time.
func VerifySecret(secret, pepper string, expected []byte) bool {
	return hmac.Equal(HashSecret(secret, pepper), expected)
}
