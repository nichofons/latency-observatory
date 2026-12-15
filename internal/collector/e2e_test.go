package collector

import (
	"context"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nichofons/reqtrace/trace"

	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/probe"
)

// TestProbeToCollector runs the real probe runner against local TLS
// targets, sends the signed batch to a real collector and reads it back
// from SQLite.
func TestProbeToCollector(t *testing.T) {
	srv, st := newServer(t)
	srv.Now = time.Now
	collectorHTTP := httptest.NewServer(srv.Handler())
	defer collectorHTTP.Close()

	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "pong")
	}))
	defer target.Close()
	pool := x509.NewCertPool()
	pool.AddCert(target.Certificate())

	// The collector's allow-list names targets a and b; the runner points
	// those ids at the local server.
	runner := probe.Runner{
		Region:  "eu-central-1",
		Version: "e2e",
		Targets: []config.Target{{ID: "a", URL: target.URL}, {ID: "b", URL: target.URL + "/b"}},
		Trace:   trace.Options{RootCAs: pool, Timeout: 5 * time.Second},
	}
	ctx := context.Background()
	b := runner.Run(ctx)
	if err := probe.Send(ctx, collectorHTTP.Client(), collectorHTTP.URL+"/api/v1/results", secret, b); err != nil {
		t.Fatalf("send: %v", err)
	}

	rows, err := st.Recent(ctx, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("Recent = %+v, %v", rows, err)
	}
	for _, r := range rows {
		if !r.OK || r.Status != 200 || r.TLSUs == nil || r.Region != "eu-central-1" {
			t.Errorf("stored row = %+v", r)
		}
		if skew := r.ReceivedAt.Sub(r.StartedAt); skew < 0 || skew > 10*time.Second {
			t.Errorf("received-started = %v, want a few ms", skew)
		}
	}
}
