package config

import (
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, env map[string]string) (Config, error) {
	t.Helper()
	return LoadFrom(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
}

func TestDefaultsWithMemoryBackend(t *testing.T) {
	c, err := load(t, map[string]string{"DOCMIND_STORAGE_BACKEND": "memory"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8080" || c.Worker.Lease != 600*time.Second || c.Limits.MaxTopK != 50 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if got := c.Providers.Compatible["openrouter"].BaseURL; got != "https://openrouter.ai/api/v1" {
		t.Fatalf("openrouter base url = %q", got)
	}
}

func TestPostgresNeedsURLAndPepper(t *testing.T) {
	_, err := load(t, map[string]string{})
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") || !strings.Contains(err.Error(), "API_KEY_PEPPER") {
		t.Fatalf("err = %v", err)
	}
}

func TestCustomProvider(t *testing.T) {
	c, err := load(t, map[string]string{
		"DOCMIND_STORAGE_BACKEND": "memory", "DOCMIND_PROVIDERS": "groq",
		"DOCMIND_PROVIDER_GROQ_BASE_URL": "https://api.groq.com/openai/v1", "DOCMIND_PROVIDER_GROQ_API_KEY": "k",
		"DOCMIND_DEFAULT_KB_CONFIG": `{"embeddings":{"provider":"hashing"}}`, "DOCMIND_WORKER_LEASE": "2m",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Providers.Compatible["groq"].APIKey != "k" || c.Worker.Lease != 2*time.Minute || c.DefaultKB["embeddings"] == nil {
		t.Fatalf("unexpected: %+v", c)
	}
	if _, err := load(t, map[string]string{"DOCMIND_STORAGE_BACKEND": "memory", "DOCMIND_PROVIDERS": "x"}); err == nil {
		t.Fatal("a custom provider without base url must fail")
	}
}

func TestInvalidValues(t *testing.T) {
	_, err := load(t, map[string]string{"DOCMIND_STORAGE_BACKEND": "memory", "DOCMIND_MAX_TOP_K": "0", "DOCMIND_LOG_LEVEL": "loud"})
	if err == nil || !strings.Contains(err.Error(), "MAX_TOP_K") || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Fatalf("err = %v", err)
	}
}
