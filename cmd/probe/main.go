// Command probe times every allow-listed target and sends the results to
// the collector. Run locally it loops on an interval; in deployment (M3)
// the same runner is invoked once a minute by a scheduler.
//
//	probe -region eu-central-1 -collector http://127.0.0.1:8080 -interval 1m
//	probe -region eu-central-1 -dry-run       # print one batch as JSON
//
// OBS_INGEST_SECRET must hold the collector's shared secret unless -dry-run.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/probe"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log, os.Args[1:]); err != nil {
		log.Error("probe stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	region := fs.String("region", "", "region id this probe reports as (must be in the allow-list)")
	collectorURL := fs.String("collector", "http://127.0.0.1:8080", "collector base URL")
	interval := fs.Duration("interval", 0, "repeat every interval; 0 runs once")
	jitter := fs.Duration("jitter", 5*time.Second, "random delay before each run, so regions do not hit a target in lockstep")
	dryRun := fs.Bool("dry-run", false, "print the batch as JSON instead of sending it")
	concurrency := fs.Int("concurrency", 1, "targets timed at once; more than 1 skews the timings")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Default()
	if err != nil {
		return err
	}
	if _, ok := cfg.Region(*region); !ok {
		ids := make([]string, len(cfg.Regions))
		for i, r := range cfg.Regions {
			ids[i] = r.ID
		}
		return fmt.Errorf("-region must be one of %s", strings.Join(ids, ", "))
	}
	secret := []byte(os.Getenv("OBS_INGEST_SECRET"))
	if !*dryRun && len(secret) < 32 {
		return errors.New("OBS_INGEST_SECRET must be set to at least 32 bytes")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner := &probe.Runner{Region: *region, Version: version, Targets: cfg.Targets, Concurrency: *concurrency}
	client := &http.Client{Timeout: 15 * time.Second}
	endpoint := strings.TrimRight(*collectorURL, "/") + "/api/v1/results"

	once := func() error {
		if *jitter > 0 {
			select {
			case <-time.After(rand.N(*jitter)): //nolint:gosec // jitter needs no crypto randomness
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		b := runner.Run(ctx)
		if *dryRun {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(b)
		}
		if err := probe.Send(ctx, client, endpoint, secret, b); err != nil {
			return err
		}
		failed := 0
		for _, r := range b.Results {
			if !r.OK() {
				failed++
			}
		}
		log.Info("sent batch", "region", b.Region, "results", len(b.Results), "failed", failed)
		return nil
	}

	if *interval == 0 {
		return once()
	}
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		if err := once(); err != nil && ctx.Err() == nil {
			// Keep looping: one failed delivery should not stop the probe.
			log.Error("run failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
