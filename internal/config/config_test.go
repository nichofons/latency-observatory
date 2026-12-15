package config

import (
	"strings"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	c, err := Default()
	if err != nil {
		t.Fatalf("built-in allow-list is invalid: %v", err)
	}
	if len(c.Regions) != 3 {
		t.Errorf("got %d regions, want 3", len(c.Regions))
	}
	if _, ok := c.Target("personal-site"); !ok {
		t.Error("personal-site target missing")
	}
	if r, ok := c.Region("eu-central-1"); !ok || r.Name != "Frankfurt" {
		t.Errorf("Region(eu-central-1) = %+v, %v", r, ok)
	}
}

func TestValidateRejects(t *testing.T) {
	const regions = "regions: [{id: r1, name: R}]\n"
	cases := map[string]struct {
		doc  string
		want string
	}{
		"http":         {regions + "targets: [{id: a, name: A, url: 'http://example.com/'}]", "must be https"},
		"ip literal":   {regions + "targets: [{id: a, name: A, url: 'https://10.0.0.1/'}]", "not an IP"},
		"ipv6 literal": {regions + "targets: [{id: a, name: A, url: 'https://[::1]/'}]", "not an IP"},
		"localhost":    {regions + "targets: [{id: a, name: A, url: 'https://localhost/'}]", "not a public hostname"},
		"single label": {regions + "targets: [{id: a, name: A, url: 'https://intranet/'}]", "not a public hostname"},
		"credentials":  {regions + "targets: [{id: a, name: A, url: 'https://u:p@example.com/'}]", "credentials"},
		"bad id":       {regions + "targets: [{id: 'Bad ID', name: A, url: 'https://example.com/'}]", "bad id"},
		"duplicate": {regions + "targets: [{id: a, name: A, url: 'https://example.com/'}, " +
			"{id: a, name: B, url: 'https://example.org/'}]", "duplicate"},
		"two slo": {regions + "targets: [{id: a, name: A, url: 'https://example.com/', slo: true}, " +
			"{id: b, name: B, url: 'https://example.org/', slo: true}]", "at most 1"},
		"no name":       {regions + "targets: [{id: a, url: 'https://example.com/'}]", "missing name"},
		"no regions":    {"targets: [{id: a, name: A, url: 'https://example.com/'}]", "no regions"},
		"unknown field": {regions + "targets: [{id: a, name: A, url: 'https://example.com/', follow: true}]", "follow"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}
