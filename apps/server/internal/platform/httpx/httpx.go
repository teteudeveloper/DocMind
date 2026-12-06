// Package httpx reúne utilitários HTTP compartilhados: respostas de erro e middlewares.
package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// Problem escreve um erro no formato RFC 9457, o mesmo usado pela API REST do DocMind.
func Problem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": title, "status": status, "detail": detail})
}

// JSON escreve uma resposta JSON simples.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Chain aplica os middlewares na ordem em que são passados (o primeiro fica por fora).
func Chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// Recover transforma pânicos em 500 sem derrubar o servidor.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					if err == http.ErrAbortHandler {
						panic(err) // aborto proposital do proxy: deixa o net/http encerrar a conexão
					}
					log.Error("panic", "err", err, "path", r.URL.Path)
					Problem(w, http.StatusInternalServerError, "Erro interno", "Ocorreu um erro inesperado.")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// Logger registra método, caminho, status e duração de cada requisição.
func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
		})
	}
}

// SecurityHeaders aplica cabeçalhos básicos de proteção do navegador.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap permite que http.ResponseController alcance o Flush original (necessário para o streaming).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
