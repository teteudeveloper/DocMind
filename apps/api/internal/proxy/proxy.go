// Package proxy repassa as chamadas do navegador para a API Vlade-RAG.
//
// A API não habilita CORS, então o navegador fala só com /api neste servidor e o proxy
// encaminha para o servidor padrão (VRAG_API_URL) ou para o escolhido pelo usuário,
// informado no cabeçalho X-Vrag-Server. Respostas em streaming (SSE) são repassadas
// sem buffer.
package proxy

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"time"

	"docmind/api/internal/config"
	"docmind/api/internal/httpx"
)

// HeaderServer é o cabeçalho com o servidor escolhido pelo usuário.
const HeaderServer = "X-Vrag-Server"

// MaxBody limita o corpo das requisições: a API aceita arquivos de até 50 MiB
// (max_upload_bytes) e o restante é margem para o multipart.
const MaxBody = 55 << 20

type ctxKey struct{}

type Proxy struct {
	def     *url.URL
	allowed []string
	rp      *httputil.ReverseProxy
}

func New(def *url.URL, allowed []string, log *slog.Logger) *Proxy {
	p := &Proxy{def: def, allowed: allowed}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A resposta só começa depois da busca e do primeiro token do modelo: pode demorar.
	transport.ResponseHeaderTimeout = 5 * time.Minute
	// A API (uvicorn) fecha conexões ociosas após 5 s; reaproveitar uma delas num POST
	// devolve EOF, e POST não é repetido. Fechamos as ociosas antes disso.
	transport.IdleConnTimeout = 4 * time.Second
	p.rp = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(pr.In.Context().Value(ctxKey{}).(*url.URL))
			pr.Out.Header.Del(HeaderServer)
			pr.SetXForwarded()
		},
		Transport:     transport,
		FlushInterval: -1, // repassa cada pedaço do SSE assim que chega
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return // o navegador cancelou (ex.: botão Parar)
			}
			log.Warn("api indisponível", "err", err, "path", r.URL.Path)
			httpx.Problem(w, http.StatusBadGateway, "Servidor indisponível", "Não foi possível falar com o servidor da API.")
		},
	}
	return p
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target, ok := p.target(r.Header.Get(HeaderServer))
	if !ok {
		httpx.Problem(w, http.StatusBadRequest, "Servidor não permitido", "O endereço informado não é válido ou não está na lista de servidores permitidos.")
		return
	}
	if r.ContentLength > MaxBody {
		httpx.Problem(w, http.StatusRequestEntityTooLarge, "Arquivo muito grande", "O limite de envio é 50 MB por arquivo.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
	p.rp.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, target)))
}

// target escolhe o destino: o padrão, ou o servidor pedido se estiver na lista de permitidos.
// Sem lista, nenhum outro servidor é aceito: evita que o proxy alcance hosts arbitrários (SSRF).
func (p *Proxy) target(requested string) (*url.URL, bool) {
	if requested == "" {
		return p.def, true
	}
	u, err := config.ParseServer(requested)
	if err != nil {
		return nil, false
	}
	if u.String() == p.def.String() {
		return p.def, true
	}
	if !slices.Contains(p.allowed, u.String()) {
		return nil, false
	}
	return u, true
}
