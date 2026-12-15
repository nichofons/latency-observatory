// Package collector receives signed probe batches and stores them.
package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/nichofons/latency-observatory/internal/config"
	"github.com/nichofons/latency-observatory/internal/wire"
)

// Store is the part of store.Store the collector needs.
type Store interface {
	InsertBatch(ctx context.Context, b wire.Batch, receivedAt time.Time) (int, error)
	Ping(ctx context.Context) error
}

// Limits on what the ingest endpoint accepts.
const (
	MaxBody = 1 << 20 // 1 MiB; a full batch is a few kilobytes
	// SignatureWindow bounds how far a request's timestamp may be from the
	// collector's clock. It stops replays and also catches a probe whose
	// clock has drifted badly.
	SignatureWindow = 5 * time.Minute
	// SkewWarn is the difference between a result's start time and its
	// arrival beyond which the collector logs a warning. Lambda clocks are
	// NTP-synced, so anything this large points at a real problem.
	SkewWarn = 2 * time.Minute
)

// Server is the collector's HTTP API.
type Server struct {
	Config *config.Config
	Store  Store
	Secret []byte
	Log    *slog.Logger
	Now    func() time.Time
}

// Handler returns the collector's routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/results", s.ingest)
	mux.HandleFunc("GET /healthz", s.healthz)
	return mux
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

type ingestResponse struct {
	Stored     int `json:"stored"`
	Duplicates int `json:"duplicates"`
}

func (s *Server) ingest(w http.ResponseWriter, r *http.Request) {
	received := s.now()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}

	// Authenticate before parsing anything.
	if err := wire.Verify(s.Secret, received, SignatureWindow,
		r.Header.Get(wire.HeaderTimestamp), r.Header.Get(wire.HeaderSignature), body); err != nil {
		s.Log.Warn("rejected batch", "reason", err, "remote", r.RemoteAddr)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var b wire.Batch
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.validate(b, received); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}

	n, err := s.Store.InsertBatch(r.Context(), b, received)
	if err != nil {
		s.Log.Error("store batch", "err", err, "region", b.Region)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	s.Log.Info("stored batch", "region", b.Region, "results", len(b.Results), "new", n)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ingestResponse{Stored: n, Duplicates: len(b.Results) - n})
}

// validate checks a batch against the allow-list. Probes only ever send
// configured targets, so anything else means a bug or a leaked secret.
func (s *Server) validate(b wire.Batch, received time.Time) error {
	if _, ok := s.Config.Region(b.Region); !ok {
		return fmt.Errorf("unknown region %q", b.Region)
	}
	if len(b.Results) == 0 || len(b.Results) > len(s.Config.Targets) {
		return fmt.Errorf("batch has %d results, want 1 to %d", len(b.Results), len(s.Config.Targets))
	}
	seen := map[string]bool{}
	for _, res := range b.Results {
		if _, ok := s.Config.Target(res.Target); !ok {
			return fmt.Errorf("unknown target %q", res.Target)
		}
		if seen[res.Target] {
			return fmt.Errorf("target %q appears twice", res.Target)
		}
		seen[res.Target] = true
		skew := received.Sub(res.StartedAt)
		if skew > SignatureWindow || skew < -SignatureWindow {
			return fmt.Errorf("target %q: start time %s is %s from the collector's clock",
				res.Target, res.StartedAt.Format(time.RFC3339), skew.Round(time.Second))
		}
		if skew > SkewWarn || skew < -SkewWarn {
			s.Log.Warn("clock skew", "region", b.Region, "target", res.Target, "skew", skew)
		}
		if res.TotalUs < 0 {
			return fmt.Errorf("target %q: negative total", res.Target)
		}
	}
	return nil
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	_, _ = io.WriteString(w, "ok\n")
}
