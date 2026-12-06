// Package logging builds the process logger: JSON lines on stderr, with secrets redacted.
package logging

import (
	"io"
	"log/slog"
	"regexp"
	"strings"
)

// secretKey matches attribute names whose values must never be logged.
var secretKey = regexp.MustCompile(`(?i)(password|secret|token|pepper|api[_-]?key|authorization|cookie|dsn|database_url)`)

// apiKeyValue matches a DocMind API key inside any string.
var apiKeyValue = regexp.MustCompile(`dm_[0-9a-f]{12}_[A-Za-z0-9_-]{20,}`)

// urlPassword matches the password of a URL such as postgres://user:pass@host.
var urlPassword = regexp.MustCompile(`(://[^:/@\s]+:)[^@\s]+@`)

// Redact hides API keys and URL passwords inside a string.
func Redact(s string) string {
	s = apiKeyValue.ReplaceAllString(s, "dm_***")
	return urlPassword.ReplaceAllString(s, "${1}***@")
}

func replace(_ []string, a slog.Attr) slog.Attr {
	if secretKey.MatchString(a.Key) {
		return slog.String(a.Key, "***")
	}
	if a.Value.Kind() == slog.KindString {
		return slog.String(a.Key, Redact(a.Value.String()))
	}
	return a
}

// ParseLevel maps debug, info, warn and error to a slog level (info by default).
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

// New returns a JSON logger that writes to w.
func New(w io.Writer, level string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: ParseLevel(level), ReplaceAttr: replace}))
}
