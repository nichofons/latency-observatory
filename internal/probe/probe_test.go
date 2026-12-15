package probe

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nichofons/reqtrace/trace"

	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/wire"
)

func tlsServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return srv, pool
}

// closedPort returns an address nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestRunTimesEveryTarget(t *testing.T) {
	var gotUA string
	ok, pool := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.UserAgent()
		io.WriteString(w, "hello")
	})
	slow, _ := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	})
	redirect, _ := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	fixed := time.Date(2026, 12, 15, 12, 0, 0, 0, time.FixedZone("x", 3600))
	r := Runner{
		Region:  "eu-central-1",
		Version: "test",
		Targets: []config.Target{
			{ID: "ok", URL: ok.URL},
			{ID: "slow", URL: slow.URL},
			{ID: "refused", URL: "https://" + closedPort(t)},
			{ID: "redirect", URL: redirect.URL},
		},
		Trace: trace.Options{RootCAs: pool, Timeout: 300 * time.Millisecond},
		Now:   func() time.Time { return fixed },
	}
	// Every httptest TLS server uses the same built-in certificate, so one
	// pool trusts all three.

	b := r.Run(context.Background())
	if b.Region != "eu-central-1" || len(b.Results) != 4 {
		t.Fatalf("batch = %+v", b)
	}
	byID := map[string]wire.Result{}
	for _, res := range b.Results {
		byID[res.Target] = res
	}

	good := byID["ok"]
	if good.Error != nil || good.Status != 200 || good.Bytes != 5 {
		t.Fatalf("ok result = %+v", good)
	}
	if !good.StartedAt.Equal(fixed) || good.StartedAt.Location() != time.UTC {
		t.Errorf("StartedAt = %v, want %v in UTC", good.StartedAt, fixed)
	}
	if good.DNSUs != nil {
		t.Error("an IP-literal target should have no DNS phase")
	}
	for name, p := range map[string]*int64{"tcp": good.TCPUs, "tls": good.TLSUs, "ttfb": good.TTFBUs, "download": good.DownloadUs} {
		if p == nil || *p < 0 {
			t.Errorf("%s phase = %v, want a duration", name, p)
		}
	}
	if good.TLSVersion == "" || good.RemoteIP != "127.0.0.1" || good.TotalUs <= 0 {
		t.Errorf("ok result details = %+v", good)
	}
	if gotUA != UserAgent {
		t.Errorf("User-Agent = %q, want %q", gotUA, UserAgent)
	}

	if e := byID["slow"].Error; e == nil || !e.Timeout || e.Phase != "ttfb" {
		t.Errorf("slow error = %+v, want a ttfb timeout", e)
	}
	if e := byID["refused"].Error; e == nil || e.Phase != "tcp" || e.Timeout {
		t.Errorf("refused error = %+v, want a tcp failure", e)
	}
	if rd := byID["redirect"]; rd.Error != nil || rd.Status != http.StatusFound {
		t.Errorf("redirect result = %+v, want the 302 itself, not followed", rd)
	}
}

func TestSendSignsTheBatch(t *testing.T) {
	secret := []byte("k")
	var verifyErr error
	var got wire.Batch
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verifyErr = wire.Verify(secret, time.Now(), time.Minute,
			r.Header.Get(wire.HeaderTimestamp), r.Header.Get(wire.HeaderSignature), body)
		_ = json.Unmarshal(body, &got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	b := wire.Batch{Region: "us-west-2", Results: []wire.Result{{Target: "a", Status: 200}}}
	if err := Send(context.Background(), srv.Client(), srv.URL, secret, b); err != nil {
		t.Fatal(err)
	}
	if verifyErr != nil {
		t.Fatalf("collector could not verify: %v", verifyErr)
	}
	if got.Region != "us-west-2" || len(got.Results) != 1 {
		t.Errorf("collector got %+v", got)
	}
}

func TestSendReportsRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
	}))
	defer srv.Close()
	err := Send(context.Background(), srv.Client(), srv.URL, []byte("k"), wire.Batch{})
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("err = %v", err)
	}
}
