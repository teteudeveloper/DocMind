package s3

import (
	"context"
	"os"
	"testing"

	"docmind/server/internal/domain"
)

func TestKeysAndEndpoint(t *testing.T) {
	tc := domain.TenantContext{TenantID: domain.NewID()}
	k, err := objectKey(tc, "kb/1/original")
	if err != nil || k != tc.TenantID.String()+"/kb/1/original" {
		t.Fatalf("key: %q %v", k, err)
	}
	p, err := objectPrefix(tc, "kb/1/")
	if err != nil || p != tc.TenantID.String()+"/kb/1/" {
		t.Fatalf("prefix: %q %v", p, err)
	}
	if _, err := objectKey(tc, "../x"); !domain.HasCode(err, domain.CodeInvalidArgument) {
		t.Fatal("traversal must fail")
	}
	for raw, want := range map[string]struct {
		host   string
		secure bool
	}{
		"":                       {"s3.amazonaws.com", true},
		"http://minio:9000":      {"minio:9000", false},
		"https://s3.example.com": {"s3.example.com", true},
		"minio:9000":             {"minio:9000", false},
	} {
		h, s, err := endpoint(Config{Endpoint: raw})
		if err != nil || h != want.host || s != want.secure {
			t.Errorf("endpoint(%q) = %q %v %v", raw, h, s, err)
		}
	}
	if _, _, err := endpoint(Config{Endpoint: "ftp://x"}); err == nil {
		t.Error("ftp endpoint must fail")
	}
}

// Run with DOCMIND_TEST_S3_ENDPOINT=http://127.0.0.1:59000 DOCMIND_TEST_S3_ACCESS_KEY=...
// DOCMIND_TEST_S3_SECRET_KEY=... (bucket from DOCMIND_TEST_S3_BUCKET, default docmind-test).
func TestIntegration(t *testing.T) {
	ep := os.Getenv("DOCMIND_TEST_S3_ENDPOINT")
	if ep == "" {
		t.Skip("DOCMIND_TEST_S3_ENDPOINT is not set")
	}
	bucket := os.Getenv("DOCMIND_TEST_S3_BUCKET")
	if bucket == "" {
		bucket = "docmind-test"
	}
	ctx := context.Background()
	s, err := New(ctx, Config{
		Bucket: bucket, Endpoint: ep, AccessKeyID: os.Getenv("DOCMIND_TEST_S3_ACCESS_KEY"),
		SecretAccessKey: os.Getenv("DOCMIND_TEST_S3_SECRET_KEY"), PathStyle: true, CreateBucket: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	a := domain.TenantContext{TenantID: domain.NewID()}
	b := domain.TenantContext{TenantID: domain.NewID()}
	if err := s.Put(ctx, a, "kb/1/docs/2/h/original", []byte("hello"), "text/plain"); err != nil {
		t.Fatal(err)
	}
	_ = s.Put(ctx, a, "kb/1/docs/2/h/text.md", []byte("x"), "text/markdown")
	got, err := s.Get(ctx, a, "kb/1/docs/2/h/original")
	if err != nil || string(got) != "hello" {
		t.Fatalf("get: %q %v", got, err)
	}
	if _, err := s.Get(ctx, b, "kb/1/docs/2/h/original"); !domain.HasCode(err, domain.CodeNotFound) {
		t.Fatalf("other tenant: %v", err)
	}
	n, err := s.DeletePrefix(ctx, a, "kb/1/docs/2")
	if err != nil || n != 2 {
		t.Fatalf("delete prefix: %d %v", n, err)
	}
	if _, err := s.Get(ctx, a, "kb/1/docs/2/h/original"); !domain.HasCode(err, domain.CodeNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := s.Delete(ctx, a, "missing"); err != nil {
		t.Fatal(err)
	}
}
