package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/store"
	"github.com/nichofons/latency-observatory/internal/wire"
)

var (
	secret = []byte("test-secret")
	now    = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
)

func newServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	cfg, err := config.Parse([]byte(`
regions: [{id: eu-central-1, name: Frankfurt}]
targets:
  - {id: a, name: A, url: 'https://a.example.com/'}
  - {id: b, name: B, url: 'https://b.example.com/'}
`))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Server{
		Config: cfg, Store: st, Secret: secret,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return now },
	}, st
}

func goodBatch() wire.Batch {
	return wire.Batch{Region: "eu-central-1", ProbeVersion: "t", Results: []wire.Result{
		{Target: "a", StartedAt: now.Add(-3 * time.Second), TotalUs: 50_000, Status: 200},
		{Target: "b", StartedAt: now.Add(-3 * time.Second), TotalUs: 70_000, Status: 200},
	}}
}

func post(t *testing.T, h http.Handler, body []byte, signedAt time.Time, key []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/results", bytes.NewReader(body))
	req.Header.Set(wire.HeaderTimestamp, strconv.FormatInt(signedAt.Unix(), 10))
	req.Header.Set(wire.HeaderSignature, wire.Sign(key, signedAt, body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestIngestStoresAndDeduplicates(t *testing.T) {
	srv, st := newServer(t)
	h := srv.Handler()
	body := mustJSON(t, goodBatch())

	rec := post(t, h, body, now, secret)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stored":2`) {
		t.Fatalf("first delivery: %d %s", rec.Code, rec.Body)
	}
	rec = post(t, h, body, now, secret)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicates":2`) {
		t.Fatalf("redelivery: %d %s", rec.Code, rec.Body)
	}
	if n, _ := st.Count(context.Background()); n != 2 {
		t.Errorf("Count = %d, want 2", n)
	}
}

func TestIngestRejects(t *testing.T) {
	type tc struct {
		name     string
		mutate   func(*wire.Batch)
		raw      []byte // used instead of the batch when set
		signedAt time.Time
		key      []byte
		want     int
		wantBody string
	}
	cases := []tc{
		{name: "wrong key", key: []byte("nope"), want: 401},
		{name: "stale signature", signedAt: now.Add(-10 * time.Minute), want: 401},
		{name: "unknown region", mutate: func(b *wire.Batch) { b.Region = "mars-1" }, want: 422, wantBody: "unknown region"},
		{name: "unknown target", mutate: func(b *wire.Batch) { b.Results[0].Target = "evil" }, want: 422, wantBody: "unknown target"},
		{name: "duplicate target", mutate: func(b *wire.Batch) { b.Results[1].Target = "a" }, want: 422, wantBody: "twice"},
		{name: "empty batch", mutate: func(b *wire.Batch) { b.Results = nil }, want: 422},
		{name: "start far in the past", mutate: func(b *wire.Batch) { b.Results[0].StartedAt = now.Add(-time.Hour) }, want: 422, wantBody: "clock"},
		{name: "start in the future", mutate: func(b *wire.Batch) { b.Results[0].StartedAt = now.Add(10 * time.Minute) }, want: 422, wantBody: "clock"},
		{name: "unknown field", raw: []byte(`{"region":"eu-central-1","url":"http://169.254.169.254/"}`), want: 400},
		{name: "too large", raw: bytes.Repeat([]byte(" "), MaxBody+1), want: 413},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, st := newServer(t)
			body := c.raw
			if body == nil {
				b := goodBatch()
				if c.mutate != nil {
					c.mutate(&b)
				}
				body = mustJSON(t, b)
			}
			signedAt, key := now, secret
			if !c.signedAt.IsZero() {
				signedAt = c.signedAt
			}
			if c.key != nil {
				key = c.key
			}
			rec := post(t, srv.Handler(), body, signedAt, key)
			if rec.Code != c.want || !strings.Contains(rec.Body.String(), c.wantBody) {
				t.Fatalf("got %d %q, want %d containing %q", rec.Code, rec.Body, c.want, c.wantBody)
			}
			if n, _ := st.Count(context.Background()); n != 0 {
				t.Errorf("rejected batch stored %d rows", n)
			}
		})
	}
}

func TestHealthz(t *testing.T) {
	srv, _ := newServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/results", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET on ingest = %d, want 405", rec.Code)
	}
}
