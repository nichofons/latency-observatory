// Package config loads the fixed list of probe targets and regions.
//
// The list is reviewed in code and built into the binaries. Nothing a
// visitor sends can add to it, which is what keeps the observatory from
// being used to probe arbitrary hosts (SSRF).
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed targets.yaml
var embedded []byte

// Target is one endpoint the probes time.
type Target struct {
	// ID is a short stable key used in storage and URLs, e.g. "cloudflare".
	ID string `yaml:"id"`
	// Name is the display name on the dashboard.
	Name string `yaml:"name"`
	// URL is requested with GET, without following redirects.
	URL string `yaml:"url"`
	// SLO marks the target the service-level objective is defined on.
	SLO bool `yaml:"slo"`
}

// Region is a place probes run from.
type Region struct {
	ID   string `yaml:"id"`   // cloud region, e.g. "eu-central-1"
	Name string `yaml:"name"` // display name, e.g. "Frankfurt"
}

// Config is the whole allow-list.
type Config struct {
	Regions []Region `yaml:"regions"`
	Targets []Target `yaml:"targets"`
}

// Default returns the allow-list built into the binary.
func Default() (*Config, error) {
	return Parse(embedded)
}

// Parse decodes and validates a config document. Unknown fields are errors,
// so a typo cannot silently drop a setting.
func Parse(data []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Validate checks the allow-list. Every target must be a public https URL
// with a hostname, so even a bad edit cannot point probes at a private
// network or a bare IP.
func (c *Config) Validate() error {
	var errs []error
	if len(c.Regions) == 0 {
		errs = append(errs, errors.New("no regions"))
	}
	if len(c.Targets) == 0 {
		errs = append(errs, errors.New("no targets"))
	}
	seen := map[string]bool{}
	for _, r := range c.Regions {
		if !idPattern.MatchString(r.ID) {
			errs = append(errs, fmt.Errorf("region %q: bad id", r.ID))
		}
		if seen["region:"+r.ID] {
			errs = append(errs, fmt.Errorf("region %q: duplicate", r.ID))
		}
		seen["region:"+r.ID] = true
	}
	slo := 0
	for _, t := range c.Targets {
		if !idPattern.MatchString(t.ID) {
			errs = append(errs, fmt.Errorf("target %q: bad id", t.ID))
		}
		if seen["target:"+t.ID] {
			errs = append(errs, fmt.Errorf("target %q: duplicate", t.ID))
		}
		seen["target:"+t.ID] = true
		if t.Name == "" {
			errs = append(errs, fmt.Errorf("target %q: missing name", t.ID))
		}
		if err := checkURL(t.URL); err != nil {
			errs = append(errs, fmt.Errorf("target %q: %w", t.ID, err))
		}
		if t.SLO {
			slo++
		}
	}
	if slo > 1 {
		errs = append(errs, fmt.Errorf("%d targets marked slo, want at most 1", slo))
	}
	return errors.Join(errs...)
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("bad url: %w", err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("url %q: must be https", raw)
	}
	if u.User != nil {
		return fmt.Errorf("url %q: must not carry credentials", raw)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("url %q: missing host", raw)
	}
	if net.ParseIP(host) != nil {
		return fmt.Errorf("url %q: use a hostname, not an IP address", raw)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") {
		return fmt.Errorf("url %q: not a public hostname", raw)
	}
	return nil
}

// Target returns the target with the given id.
func (c *Config) Target(id string) (Target, bool) {
	for _, t := range c.Targets {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}

// Region returns the region with the given id.
func (c *Config) Region(id string) (Region, bool) {
	for _, r := range c.Regions {
		if r.ID == id {
			return r, true
		}
	}
	return Region{}, false
}
