// Package config reads the process configuration from DOCMIND_* environment variables.
//
// Every variable is documented in .env.example at the repository root. Load validates the values
// and returns one error that lists every problem.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Prefix is the prefix of every variable.
const Prefix = "DOCMIND_"

// BuiltinCompatible are the OpenAI-compatible providers known without configuration.
var BuiltinCompatible = []string{"openai", "openrouter", "opencode", "gemini"}

var defaultBaseURLs = map[string]string{
	"openai":     "https://api.openai.com/v1",
	"openrouter": "https://openrouter.ai/api/v1",
	"opencode":   "https://opencode.ai/zen/v1",
	"gemini":     "https://generativelanguage.googleapis.com/v1beta/openai",
}

type Database struct {
	URL      string // application role (RLS applies)
	OwnerURL string // owner role; runs migrations
	PoolMin  int32
	PoolMax  int32
}

type S3 struct {
	Bucket          string
	Endpoint        string // empty for AWS
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
	CreateBucket    bool
	Timeout         time.Duration
}

type ObjectStorage struct {
	Backend string // filesystem, memory, s3
	Path    string
	S3      S3
}

type Ollama struct {
	BaseURL string
	Think   *bool
	Timeout time.Duration
}

// Compatible is one OpenAI-compatible provider.
type Compatible struct {
	BaseURL             string
	APIKey              string
	Timeout             time.Duration
	EmbeddingDimensions bool // send "dimensions" in embedding requests
}

type Providers struct {
	Ollama     Ollama
	Compatible map[string]Compatible // by lowercase name: built-in ones and DOCMIND_PROVIDERS
	Retries    int
}

type Worker struct {
	Concurrency  int
	PollInterval time.Duration
	Lease        time.Duration
}

type Limits struct {
	RatePerKeyPerMinute    int
	RatePerTenantPerMinute int
	MaxUploadBytes         int64
	MaxQueryChars          int
	MaxTopK                int
	JobMaxAttempts         int
	StoreQueryText         bool
}

type Config struct {
	Environment    string // dev, staging, prod
	LogLevel       string // debug, info, warn, error
	Addr           string
	EmbeddedWorker bool
	StorageBackend string // postgres, memory
	Database       Database
	ObjectStorage  ObjectStorage
	CacheURL       string // Valkey or Redis; empty keeps cache and rate limits in the process
	APIKeyPepper   string
	Providers      Providers
	Worker         Worker
	Limits         Limits
	DefaultKB      map[string]any // server default for new knowledge bases (partial config)
}

// Load reads the environment.
func Load() (Config, error) { return LoadFrom(os.LookupEnv) }

// LoadFrom reads variables through lookup (tests pass a map).
func LoadFrom(lookup func(string) (string, bool)) (Config, error) {
	r := reader{lookup: lookup}
	c := Config{
		Environment:    r.choice("ENVIRONMENT", "dev", "dev", "staging", "prod"),
		LogLevel:       r.choice("LOG_LEVEL", "info", "debug", "info", "warn", "error"),
		Addr:           r.str("ADDR", ":8080"),
		EmbeddedWorker: r.boolean("EMBEDDED_WORKER", false),
		StorageBackend: r.choice("STORAGE_BACKEND", "postgres", "postgres", "memory"),
		Database: Database{
			URL: r.str("DATABASE_URL", ""), OwnerURL: r.str("DATABASE_OWNER_URL", ""),
			PoolMin: int32(r.integer("DATABASE_POOL_MIN", 1, 0, 1000)), PoolMax: int32(r.integer("DATABASE_POOL_MAX", 10, 1, 1000)),
		},
		ObjectStorage: ObjectStorage{
			Backend: r.choice("OBJECT_STORAGE_BACKEND", "filesystem", "filesystem", "memory", "s3"),
			Path:    r.str("OBJECT_STORAGE_PATH", "./data/objects"),
			S3: S3{
				Bucket: r.str("S3_BUCKET", ""), Endpoint: r.str("S3_ENDPOINT", ""), Region: r.str("S3_REGION", "us-east-1"),
				AccessKeyID: r.str("S3_ACCESS_KEY_ID", ""), SecretAccessKey: r.str("S3_SECRET_ACCESS_KEY", ""),
				PathStyle: r.boolean("S3_PATH_STYLE", true), CreateBucket: r.boolean("S3_CREATE_BUCKET", false),
				Timeout: r.seconds("S3_TIMEOUT", 30*time.Second),
			},
		},
		CacheURL:     r.str("CACHE_URL", ""),
		APIKeyPepper: r.str("API_KEY_PEPPER", ""),
		Providers: Providers{
			Ollama: Ollama{
				BaseURL: r.str("OLLAMA_BASE_URL", "http://127.0.0.1:11434"), Think: r.optionalBool("OLLAMA_THINK"),
				Timeout: r.seconds("OLLAMA_TIMEOUT", 300*time.Second),
			},
			Compatible: map[string]Compatible{},
			Retries:    r.integer("PROVIDER_RETRIES", 3, 0, 10),
		},
		Worker: Worker{
			Concurrency:  r.integer("WORKER_CONCURRENCY", 2, 1, 64),
			PollInterval: r.seconds("WORKER_POLL_INTERVAL", time.Second),
			Lease:        r.seconds("WORKER_LEASE", 600*time.Second),
		},
		Limits: Limits{
			RatePerKeyPerMinute:    r.integer("RATE_PER_KEY_PER_MINUTE", 600, 0, 1_000_000),
			RatePerTenantPerMinute: r.integer("RATE_PER_TENANT_PER_MINUTE", 3000, 0, 1_000_000),
			MaxUploadBytes:         int64(r.integer("MAX_UPLOAD_BYTES", 50<<20, 1, 1<<40)),
			MaxQueryChars:          r.integer("MAX_QUERY_CHARS", 4000, 1, 1_000_000),
			MaxTopK:                r.integer("MAX_TOP_K", 50, 1, 1000),
			JobMaxAttempts:         r.integer("JOB_MAX_ATTEMPTS", 3, 1, 100),
			StoreQueryText:         r.boolean("STORE_QUERY_TEXT", false),
		},
	}
	if c.Worker.Lease < 10*time.Second {
		r.fail("WORKER_LEASE must be 10 seconds or more")
	}
	names := slices.Clone(BuiltinCompatible)
	for _, n := range strings.Split(r.str("PROVIDERS", ""), ",") {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" && !slices.Contains(names, n) {
			if n == "ollama" || n == "hashing" || n == "extractive" {
				r.fail(fmt.Sprintf("PROVIDERS: '%s' is a built-in provider", n))
				continue
			}
			names = append(names, n)
		}
	}
	for _, n := range names {
		key := "PROVIDER_" + strings.ToUpper(strings.ReplaceAll(n, "-", "_")) + "_"
		base := r.str(key+"BASE_URL", defaultBaseURLs[n])
		if base == "" {
			r.fail(key + "BASE_URL is required for the provider '" + n + "'")
		}
		c.Providers.Compatible[n] = Compatible{
			BaseURL: base, APIKey: r.str(key+"API_KEY", ""), Timeout: r.seconds(key+"TIMEOUT", 120*time.Second),
			EmbeddingDimensions: r.boolean(key+"EMBEDDING_DIMENSIONS", false),
		}
	}
	if raw := r.str("DEFAULT_KB_CONFIG", ""); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.DefaultKB); err != nil || c.DefaultKB == nil {
			r.fail("DEFAULT_KB_CONFIG must be a JSON object")
		}
	}
	if c.StorageBackend == "postgres" {
		if c.Database.URL == "" {
			r.fail("DATABASE_URL is required when STORAGE_BACKEND=postgres")
		}
		if c.APIKeyPepper == "" {
			r.fail("API_KEY_PEPPER is required when STORAGE_BACKEND=postgres")
		}
	}
	if c.Environment == "prod" && c.APIKeyPepper != "" && len(c.APIKeyPepper) < 32 {
		r.fail("API_KEY_PEPPER must have 32 characters or more in prod")
	}
	if c.ObjectStorage.Backend == "s3" && c.ObjectStorage.S3.Bucket == "" {
		r.fail("S3_BUCKET is required when OBJECT_STORAGE_BACKEND=s3")
	}
	if len(r.problems) > 0 {
		return Config{}, errors.New("invalid configuration: " + strings.Join(r.problems, "; "))
	}
	return c, nil
}

type reader struct {
	lookup   func(string) (string, bool)
	problems []string
}

func (r *reader) fail(msg string) { r.problems = append(r.problems, Prefix+msg) }

func (r *reader) str(name, fallback string) string {
	if v, ok := r.lookup(Prefix + name); ok {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return fallback
}

func (r *reader) choice(name, fallback string, allowed ...string) string {
	v := strings.ToLower(r.str(name, fallback))
	if !slices.Contains(allowed, v) {
		r.fail(fmt.Sprintf("%s must be one of %s", name, strings.Join(allowed, ", ")))
		return fallback
	}
	return v
}

func (r *reader) integer(name string, fallback, lo, hi int) int {
	raw := r.str(name, "")
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < lo || v > hi {
		r.fail(fmt.Sprintf("%s must be a whole number between %d and %d", name, lo, hi))
		return fallback
	}
	return v
}

func (r *reader) boolean(name string, fallback bool) bool {
	if v := r.optionalBool(name); v != nil {
		return *v
	}
	return fallback
}

func (r *reader) optionalBool(name string) *bool {
	raw := r.str(name, "")
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		r.fail(name + " must be true or false")
		return nil
	}
	return &v
}

// seconds reads a duration: a number of seconds ("30", "0.5") or a Go duration ("30s", "2m").
func (r *reader) seconds(name string, fallback time.Duration) time.Duration {
	raw := r.str(name, "")
	if raw == "" {
		return fallback
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
		return time.Duration(f * float64(time.Second))
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	r.fail(name + " must be a positive number of seconds or a duration such as 30s")
	return fallback
}
