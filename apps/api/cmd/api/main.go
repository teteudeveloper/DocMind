// API do DocMind: backend do frontend que repassa /api para a Vlade-RAG.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"docmind/api/internal/config"
	"docmind/api/internal/httpx"
	"docmind/api/internal/proxy"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("configuração inválida", "err", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           routes(cfg, log),
		ReadHeaderTimeout: 10 * time.Second,
		// Sem WriteTimeout: as respostas em streaming podem durar minutos.
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Info("DocMind API no ar", "addr", cfg.Addr, "upstream", cfg.APIURL.String())
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("servidor parou", "err", err)
		os.Exit(1)
	}
}

func routes(cfg config.Config, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", http.StripPrefix("/api", proxy.New(cfg.APIURL, cfg.AllowedServers, log)))
	mux.HandleFunc("GET /bff/health", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /bff/config", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"apiUrl": cfg.APIURL.String()})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.Problem(w, http.StatusNotFound, "Não encontrado", "Rota inexistente.")
	})
	return httpx.Chain(mux, httpx.Recover(log), httpx.Logger(log), httpx.SecurityHeaders)
}
