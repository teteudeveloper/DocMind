package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	e := &Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Lookup: func(k string) (string, bool) { v, ok := env[k]; return v, ok }}
	code := Run(context.Background(), e, args)
	return code, out.String(), errb.String()
}

func TestHelpVersionAndUnknown(t *testing.T) {
	if code, out, _ := run(t, nil, "help"); code != 0 || !strings.Contains(out, "ingest") {
		t.Fatalf("help: %d %q", code, out)
	}
	if code, out, _ := run(t, nil, "version"); code != 0 || !strings.HasPrefix(out, "docmind ") {
		t.Fatalf("version: %d %q", code, out)
	}
	if code, _, _ := run(t, nil, "nope"); code != 2 {
		t.Fatalf("unknown command exit %d", code)
	}
}

func TestTenantCommandsNeedKey(t *testing.T) {
	env := map[string]string{"DOCMIND_STORAGE_BACKEND": "memory", "DOCMIND_OBJECT_STORAGE_BACKEND": "memory"}
	code, _, stderr := run(t, env, "kb", "list")
	if code != 2 || !strings.Contains(stderr, "DOCMIND_API_KEY") {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
}

func TestInvalidConfigurationFails(t *testing.T) {
	code, _, stderr := run(t, map[string]string{}, "worker", "--until-idle")
	if code != 1 || !strings.Contains(stderr, "DATABASE_URL") {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
}

func TestCollectFindsSupportedFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.md", "b.txt", "c.png", "sub/d.pdf"} {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	var errb bytes.Buffer
	files := collect(&Env{Stderr: &errb}, []string{dir, filepath.Join(dir, "missing.md")})
	if len(files) != 3 || !strings.Contains(errb.String(), "Not found") {
		t.Fatalf("files %v stderr %q", files, errb.String())
	}
}
