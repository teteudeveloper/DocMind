package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"docmind/server/internal/domain"
)

func TestRoundTripAndPrefix(t *testing.T) {
	ctx := context.Background()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := domain.TenantContext{TenantID: domain.NewID()}
	b := domain.TenantContext{TenantID: domain.NewID()}
	if err := s.Put(ctx, a, "kb/1/docs/2/h/original", []byte("hi"), "text/plain"); err != nil {
		t.Fatal(err)
	}
	_ = s.Put(ctx, a, "kb/1/docs/2/h/text.md", []byte("x"), "text/markdown")
	got, err := s.Get(ctx, a, "kb/1/docs/2/h/original")
	if err != nil || string(got) != "hi" {
		t.Fatalf("get: %q %v", got, err)
	}
	if _, err := s.Get(ctx, b, "kb/1/docs/2/h/original"); !domain.HasCode(err, domain.CodeNotFound) {
		t.Fatalf("other tenant must not see the object: %v", err)
	}
	n, err := s.DeletePrefix(ctx, a, "kb/1/docs/2/")
	if err != nil || n != 2 {
		t.Fatalf("delete prefix: %d %v", n, err)
	}
	if n, _ := s.DeletePrefix(ctx, a, "kb/1/docs/2/"); n != 0 {
		t.Fatal("second delete must count 0")
	}
	if err := s.Delete(ctx, a, "missing/key"); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsTraversal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, _ := New(root)
	tc := domain.TenantContext{TenantID: domain.NewID()}
	for _, key := range []string{"../x", "a/../../x", "/etc/passwd", "a//b", "a\\b", "", "a/./b", "a\nb"} {
		if err := s.Put(ctx, tc, key, []byte("x"), ""); !domain.HasCode(err, domain.CodeInvalidArgument) {
			t.Errorf("key %q: expected invalid argument, got %v", key, err)
		}
	}
	if _, err := s.DeletePrefix(ctx, tc, "../"); !domain.HasCode(err, domain.CodeInvalidArgument) {
		t.Errorf("prefix traversal: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, tc.TenantID.String())); len(entries) != 0 {
		t.Errorf("nothing must be written: %v", entries)
	}
}
