package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nichofons/latency-observatory/internal/wire"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "obs.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func us(v int64) *int64 { return &v }

func batch(start time.Time) wire.Batch {
	return wire.Batch{
		Region:       "eu-central-1",
		ProbeVersion: "test",
		Results: []wire.Result{
			{Target: "a", StartedAt: start, DNSUs: us(1200), TCPUs: us(800), TLSUs: us(2500),
				TTFBUs: us(9000), DownloadUs: us(40), TotalUs: 13540, Status: 200,
				Proto: "HTTP/2.0", TLSVersion: "TLS 1.3", RemoteIP: "192.0.2.1", Bytes: 512},
			{Target: "b", StartedAt: start, DNSUs: us(900), TotalUs: 2_000_000,
				Error: &wire.Error{Phase: "tcp", Timeout: true, Message: "timed out"}},
		},
	}
}

func TestInsertAndReadBack(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	start := time.Date(2026, 12, 15, 12, 0, 0, 123_000_000, time.UTC)
	received := start.Add(1500 * time.Millisecond)

	n, err := s.InsertBatch(ctx, batch(start), received)
	if err != nil || n != 2 {
		t.Fatalf("InsertBatch = %d, %v; want 2, nil", n, err)
	}
	rows, err := s.Recent(ctx, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("Recent = %v, %v", rows, err)
	}
	byTarget := map[string]Row{rows[0].Target: rows[0], rows[1].Target: rows[1]}

	a := byTarget["a"]
	if !a.StartedAt.Equal(start) || !a.ReceivedAt.Equal(received) {
		t.Errorf("times = %v / %v, want %v / %v", a.StartedAt, a.ReceivedAt, start, received)
	}
	if a.TLSUs == nil || *a.TLSUs != 2500 || !a.OK || a.Status != 200 || a.ErrorPhase != nil {
		t.Errorf("row a = %+v", a)
	}

	b := byTarget["b"]
	if b.OK || b.TLSUs != nil || b.ErrorPhase == nil || *b.ErrorPhase != "tcp" {
		t.Errorf("row b = %+v", b)
	}
}

func TestRedeliveryIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if _, err := s.InsertBatch(ctx, batch(start), start); err != nil {
		t.Fatal(err)
	}
	n, err := s.InsertBatch(ctx, batch(start), start.Add(time.Minute))
	if err != nil || n != 0 {
		t.Fatalf("second delivery inserted %d (err %v), want 0", n, err)
	}
	if c, _ := s.Count(ctx); c != 2 {
		t.Errorf("Count = %d, want 2", c)
	}
}

func TestReopenKeepsDataAndSchema(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	if _, err := s.InsertBatch(ctx, batch(time.Now()), time.Now()); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	if c, _ := s2.Count(ctx); c != 2 {
		t.Errorf("Count after reopen = %d, want 2", c)
	}
	var mode string
	if err := s2.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q, %v; want wal (Litestream needs it)", mode, err)
	}
}
