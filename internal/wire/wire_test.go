package wire

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	secret := []byte("s3cret")
	body := []byte(`{"region":"eu-central-1"}`)
	sent := time.Unix(1_800_000_000, 0)
	sig := Sign(secret, sent, body)
	ts := strconv.FormatInt(sent.Unix(), 10)
	const window = 5 * time.Minute

	cases := []struct {
		name   string
		secret []byte
		now    time.Time
		ts     string
		sig    string
		body   []byte
		want   error
	}{
		{"valid", secret, sent.Add(time.Second), ts, sig, body, nil},
		{"valid, receiver clock behind", secret, sent.Add(-4 * time.Minute), ts, sig, body, nil},
		{"tampered body", secret, sent, ts, sig, []byte(`{"region":"us-west-2"}`), ErrBadSignature},
		{"wrong secret", []byte("other"), sent, ts, sig, body, ErrBadSignature},
		{"timestamp swapped", secret, sent, strconv.FormatInt(sent.Unix()+1, 10), sig, body, ErrBadSignature},
		{"replayed later", secret, sent.Add(6 * time.Minute), ts, sig, body, ErrStale},
		{"from the future", secret, sent.Add(-6 * time.Minute), ts, sig, body, ErrStale},
		{"garbage timestamp", secret, sent, "yesterday", sig, body, ErrBadSignature},
		{"missing signature", secret, sent, ts, "", body, ErrBadSignature},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.secret, tc.now, window, tc.ts, tc.sig, tc.body)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Verify = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestResultOK(t *testing.T) {
	cases := []struct {
		r    Result
		want bool
	}{
		{Result{Status: 200}, true},
		{Result{Status: 404}, true},
		{Result{Status: 503}, false},
		{Result{Status: 0}, false},
		{Result{Status: 200, Error: &Error{Phase: "download"}}, false},
	}
	for _, tc := range cases {
		if got := tc.r.OK(); got != tc.want {
			t.Errorf("%+v.OK() = %v, want %v", tc.r, got, tc.want)
		}
	}
}
