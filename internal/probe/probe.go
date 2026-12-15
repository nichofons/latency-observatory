// Package probe times every allow-listed target with reqtrace's trace
// package and sends the results to the collector.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/nichofons/reqtrace/trace"

	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/wire"
)

// UserAgent identifies the probes to the sites they time.
const UserAgent = "latency-observatory/0.1 (+https://github.com/nichofons/latency-observatory)"

// Runner times a fixed list of targets from one region.
type Runner struct {
	Region  string
	Version string
	Targets []config.Target
	// Trace configures every request. Each target gets its own Tracer with
	// cold connections, so DNS, TCP and TLS are measured on every run.
	Trace trace.Options
	// Concurrency caps how many targets are timed at once. It defaults to
	// 1: timing targets in parallel measurably inflated TTFB and made
	// concurrent DNS lookups finish together (see docs/design.md), and a
	// sequential pass over ~10 targets still takes only a few seconds.
	Concurrency int
	// Now is the wall clock used for StartedAt. Defaults to time.Now.
	Now func() time.Time
}

// Run times every target once and returns the batch. A failed request is a
// result, not an error: the batch always has one result per target.
func (r *Runner) Run(ctx context.Context) wire.Batch {
	now := r.Now
	if now == nil {
		now = time.Now
	}
	limit := r.Concurrency
	if limit <= 0 {
		limit = 1
	}
	opts := r.Trace
	if opts.UserAgent == "" {
		opts.UserAgent = UserAgent
	}
	if opts.Timeout == 0 {
		opts.Timeout = 10 * time.Second
	}
	opts.FollowRedirects = false
	opts.ReuseConnections = false

	results := make([]wire.Result, len(r.Targets))
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, t := range r.Targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = timeOne(ctx, opts, t, now)
		}()
	}
	wg.Wait()
	return wire.Batch{Region: r.Region, ProbeVersion: r.Version, Results: results}
}

func timeOne(ctx context.Context, opts trace.Options, t config.Target, now func() time.Time) wire.Result {
	tr := trace.New(opts)
	defer tr.Close()

	out := wire.Result{Target: t.ID, StartedAt: now().UTC()}
	res, err := tr.Run(ctx, t.URL)
	if err != nil {
		out.Error = describe(err)
		var pe *trace.PhaseError
		if errors.As(err, &pe) {
			out.TotalUs = pe.Elapsed.Microseconds()
		}
		return out
	}
	hop := res.Final()
	out.TotalUs = hop.Total.Microseconds()
	out.Status = hop.Status
	out.Proto = hop.Proto
	out.TLSVersion = hop.TLSVersion
	out.Bytes = hop.Bytes
	if host, _, err := net.SplitHostPort(hop.RemoteAddr); err == nil {
		out.RemoteIP = host
	}
	for _, s := range hop.Spans {
		if s.Skipped {
			continue
		}
		us := s.Duration.Microseconds()
		switch s.Phase {
		case trace.DNS:
			out.DNSUs = &us
		case trace.TCP:
			out.TCPUs = &us
		case trace.TLS:
			out.TLSUs = &us
		case trace.TTFB:
			out.TTFBUs = &us
		case trace.Download:
			out.DownloadUs = &us
		}
	}
	return out
}

const maxMessage = 200

func describe(err error) *wire.Error {
	e := &wire.Error{Phase: "unknown", Message: err.Error()}
	var pe *trace.PhaseError
	if errors.As(err, &pe) {
		e.Phase = pe.Phase.Key()
		e.Timeout = pe.Timeout()
	}
	if len(e.Message) > maxMessage {
		e.Message = e.Message[:maxMessage]
	}
	return e
}

// Send posts a signed batch to the collector's ingest endpoint.
func Send(ctx context.Context, client *http.Client, endpoint string, secret []byte, b wire.Batch) error {
	body, err := json.Marshal(b)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	ts := time.Now()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(wire.HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	req.Header.Set(wire.HeaderSignature, wire.Sign(secret, ts, body))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("collector answered %s: %s", resp.Status, bytes.TrimSpace(msg))
	}
	return nil
}
