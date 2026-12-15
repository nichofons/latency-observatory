// Package wire defines what a probe sends to the collector, and how the
// request is signed.
//
// Durations are integer microseconds. They come from Go's monotonic clock,
// so a region whose wall clock is off cannot distort them; only StartedAt
// uses the wall clock, and the collector checks it against its own.
package wire

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Batch is one probe run in one region: every target, timed once.
type Batch struct {
	Region       string   `json:"region"`
	ProbeVersion string   `json:"probe_version"`
	Results      []Result `json:"results"`
}

// Result is one timed request.
type Result struct {
	Target    string    `json:"target"`
	StartedAt time.Time `json:"started_at"`

	// Phase durations in microseconds. Nil means the phase never ran,
	// because the request failed earlier.
	DNSUs      *int64 `json:"dns_us,omitempty"`
	TCPUs      *int64 `json:"tcp_us,omitempty"`
	TLSUs      *int64 `json:"tls_us,omitempty"`
	TTFBUs     *int64 `json:"ttfb_us,omitempty"`
	DownloadUs *int64 `json:"download_us,omitempty"`
	TotalUs    int64  `json:"total_us"`

	Status     int    `json:"status,omitempty"`
	Proto      string `json:"proto,omitempty"`
	TLSVersion string `json:"tls_version,omitempty"`
	RemoteIP   string `json:"remote_ip,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`

	Error *Error `json:"error,omitempty"`
}

// Error describes a failed request.
type Error struct {
	Phase   string `json:"phase"` // dns, tcp, tls, ttfb or download
	Timeout bool   `json:"timeout"`
	Message string `json:"message"`
}

// OK reports whether the request completed with a non-5xx status.
func (r Result) OK() bool {
	return r.Error == nil && r.Status > 0 && r.Status < 500
}

// Header names used for signing.
const (
	HeaderTimestamp = "X-Observatory-Timestamp"
	HeaderSignature = "X-Observatory-Signature"
)

// Sign returns the signature for body sent at ts: hex HMAC-SHA256 over
// "<unix seconds>.<body>". Including the timestamp stops an old request
// from being replayed later.
func Sign(secret []byte, ts time.Time, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	fmt.Fprintf(mac, "%d.", ts.Unix())
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Errors returned by Verify.
var (
	ErrBadSignature = errors.New("bad signature")
	ErrStale        = errors.New("timestamp outside the allowed window")
)

// Verify checks a signature made by Sign. It rejects timestamps more than
// window away from now in either direction, in constant time for the MAC.
func Verify(secret []byte, now time.Time, window time.Duration, tsHeader, sig string, body []byte) error {
	sec, err := strconv.ParseInt(tsHeader, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: bad timestamp", ErrBadSignature)
	}
	ts := time.Unix(sec, 0)
	if d := now.Sub(ts); d > window || d < -window {
		return ErrStale
	}
	want := Sign(secret, ts, body)
	if !hmac.Equal([]byte(want), []byte(sig)) {
		return ErrBadSignature
	}
	return nil
}
