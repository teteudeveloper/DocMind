// Package config lê a configuração do servidor a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	// Addr é o endereço em que o servidor escuta (DOCMIND_ADDR).
	Addr string
	// APIURL é o servidor Vlade-RAG padrão (VRAG_API_URL).
	APIURL *url.URL
	// AllowedServers restringe os servidores que o navegador pode escolher
	// (VRAG_ALLOWED_SERVERS, separados por vírgula). Vazio aceita qualquer http(s)://host:porta.
	AllowedServers []string
}

func Load() (Config, error) {
	api, err := ParseServer(env("VRAG_API_URL", "http://127.0.0.1:8000"))
	if err != nil {
		return Config{}, fmt.Errorf("VRAG_API_URL: %w", err)
	}
	cfg := Config{
		Addr:   env("DOCMIND_ADDR", ":8080"),
		APIURL: api,
	}
	for _, s := range strings.Split(os.Getenv("VRAG_ALLOWED_SERVERS"), ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		u, err := ParseServer(s)
		if err != nil {
			return Config{}, fmt.Errorf("VRAG_ALLOWED_SERVERS: %w", err)
		}
		cfg.AllowedServers = append(cfg.AllowedServers, u.String())
	}
	return cfg, nil
}

// ParseServer aceita só a origem de um servidor: http(s)://host[:porta], sem caminho nem credenciais.
func ParseServer(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("endereço inválido %q: use http(s)://host:porta", raw)
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
