package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sujeetsm/llm-gateway/config"
	"github.com/sujeetsm/llm-gateway/internal/metrics"
	"github.com/sujeetsm/llm-gateway/internal/middleware"
	"github.com/sujeetsm/llm-gateway/internal/proxy"
	"github.com/sujeetsm/llm-gateway/internal/tenant"
)

func main() {
	cfg := config.Load()

	tenantStore := tenant.NewStore(cfg.TenantsFile)
	metricsCollector := metrics.NewCollector()
	p := proxy.New(cfg, tenantStore, metricsCollector)

	mux := http.NewServeMux()
	mux.Handle("/v1/", middleware.Chain(
		p,
		middleware.Authenticate(tenantStore),
		middleware.RateLimit(tenantStore),
		middleware.RedactPII(),
		middleware.Logger(metricsCollector),
	))
	mux.Handle("/metrics", metricsCollector.Handler())
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	})

	srv := &http.Server{
		Addr:         cfg.ListenAddr,
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Printf("llm-gateway listening on %s", cfg.ListenAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("graceful shutdown failed: %v", err)
	}
	log.Println("gateway stopped")
}
