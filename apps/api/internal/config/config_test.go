package config

import "testing"

func TestParseServer(t *testing.T) {
	ok := map[string]string{
		"http://10.0.0.5:8000":   "http://10.0.0.5:8000",
		" https://api.local/ ":   "https://api.local",
		"http://localhost:18000": "http://localhost:18000",
	}
	for in, want := range ok {
		u, err := ParseServer(in)
		if err != nil || u.String() != want {
			t.Errorf("ParseServer(%q) = %v, %v; quer %q", in, u, err, want)
		}
	}
	for _, in := range []string{"", "10.0.0.5:8000", "ftp://x", "http://x/v1", "http://u:p@x", "http://x?a=1"} {
		if _, err := ParseServer(in); err == nil {
			t.Errorf("ParseServer(%q) deveria falhar", in)
		}
	}
}

func TestLoadAllowedServers(t *testing.T) {
	t.Setenv("VRAG_API_URL", "http://api:8000")
	t.Setenv("VRAG_ALLOWED_SERVERS", "http://a:1, https://b ,")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AllowedServers) != 2 || cfg.AllowedServers[0] != "http://a:1" || cfg.AllowedServers[1] != "https://b" {
		t.Fatalf("AllowedServers = %v", cfg.AllowedServers)
	}
	t.Setenv("VRAG_API_URL", "api:8000")
	if _, err := Load(); err == nil {
		t.Fatal("VRAG_API_URL inválido deveria falhar")
	}
}
