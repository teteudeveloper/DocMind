package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, "info")
	log.Info("start", "api_key", "x", "url", "postgres://app:s3cret@db/docmind",
		"msg2", "key dm_0123456789ab_abcdefghijklmnopqrstuvwxyz0123 used")
	out := buf.String()
	for _, leaked := range []string{"s3cret", "abcdefghijklmnop", `"api_key":"x"`} {
		if strings.Contains(out, leaked) {
			t.Fatalf("leaked %q in %s", leaked, out)
		}
	}
}
