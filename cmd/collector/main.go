// Command collector receives probe results, stores them in SQLite and (from
// M2) serves the dashboard.
//
// Configuration comes from the environment:
//
//	OBS_INGEST_SECRET  shared HMAC secret, at least 32 bytes (required)
//	OBS_DB             database path (default data/observatory.db)
//	OBS_LISTEN         listen address (default 127.0.0.1:8080)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/nichofons/latency-observatory/internal/collector"
	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("collector stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	secret := os.Getenv("OBS_INGEST_SECRET")
	if len(secret) < 32 {
		return errors.New("OBS_INGEST_SECRET must be set to at least 32 bytes")
	}
	dbPath := envOr("OBS_DB", filepath.Join("data", "observatory.db"))
	addr := envOr("OBS_LISTEN", "127.0.0.1:8080")

	cfg, err := config.Default()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", dbPath, err)
	}
	defer st.Close()

	srv := &http.Server{
		Addr: addr,
		Handler: (&collector.Server{
			Config: cfg, Store: st, Secret: []byte(secret), Log: log,
		}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("collector listening", "addr", addr, "db", dbPath,
		"targets", len(cfg.Targets), "regions", len(cfg.Regions))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
