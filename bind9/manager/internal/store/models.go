// Package store holds the manager's source of truth: zones, records, cache
// settings and TTL override rules, persisted as JSON.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

const (
	KindForward = "forward"
	KindReverse = "reverse"
)

// Data is the full persisted document.
type Data struct {
	Zones     []*Zone          `json:"zones"`
	Cache     CacheSettings    `json:"cache"`
	Overrides []*Override      `json:"overrides"`
	QueryLog  QueryLogSettings `json:"query_log"`
}

// QueryLogSettings control BIND query logging and how long the manager keeps
// the daily query log files.
type QueryLogSettings struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retention_days"`
}

// DefaultQueryLogSettings apply when none have been saved yet.
func DefaultQueryLogSettings() QueryLogSettings {
	return QueryLogSettings{Enabled: true, RetentionDays: 7}
}

// Zone is a primary zone served by named.
type Zone struct {
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CIDR      string    `json:"cidr,omitempty"`
	TTL       uint32    `json:"ttl"`
	SOA       SOA       `json:"soa"`
	Records   []*Record `json:"records"`
	Auto      bool      `json:"auto,omitempty"`
	Hash      string    `json:"hash,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// SOA holds the zone's start-of-authority fields.
type SOA struct {
	PrimaryNS  string `json:"primary_ns"`
	AdminEmail string `json:"admin_email"`
	Serial     uint32 `json:"serial"`
	Refresh    uint32 `json:"refresh"`
	Retry      uint32 `json:"retry"`
	Expire     uint32 `json:"expire"`
	Minimum    uint32 `json:"minimum"`
}

// Record is a single resource record. Name is relative to the zone ("@" for
// the apex). Auto records are generated (PTRs) and Source identifies the
// forward record ("zone/record-id") that produced them.
type Record struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	TTL      uint32 `json:"ttl,omitempty"`
	Priority uint16 `json:"priority,omitempty"`
	Weight   uint16 `json:"weight,omitempty"`
	Port     uint16 `json:"port,omitempty"`
	Auto     bool   `json:"auto,omitempty"`
	Source   string `json:"source,omitempty"`
}

// CacheSettings are global resolver cache options rendered into named.conf.
type CacheSettings struct {
	MinCacheTTL  uint32 `json:"min_cache_ttl"`
	MaxCacheTTL  uint32 `json:"max_cache_ttl"`
	MinNCacheTTL uint32 `json:"min_ncache_ttl"`
	MaxNCacheTTL uint32 `json:"max_ncache_ttl"`
	ServeStale   bool   `json:"serve_stale"`
	MaxStaleTTL  uint32 `json:"max_stale_ttl"`
	MaxCacheSize string `json:"max_cache_size"`
}

// DefaultCacheSettings match BIND's defaults, with serve-stale enabled.
func DefaultCacheSettings() CacheSettings {
	return CacheSettings{
		MinCacheTTL:  0,
		MaxCacheTTL:  604800,
		MinNCacheTTL: 0,
		MaxNCacheTTL: 10800,
		ServeStale:   true,
		MaxStaleTTL:  86400,
		MaxCacheSize: "90%",
	}
}

// Override is a per-hostname minimum TTL rule.
type Override struct {
	ID       string `json:"id"`
	Hostname string `json:"hostname"`
	MinTTL   uint32 `json:"min_ttl"`
	Enabled  bool   `json:"enabled"`
}

// NewID returns a short random identifier.
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Fqdn lowercases name and ensures a trailing dot.
func Fqdn(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if !strings.HasSuffix(name, ".") {
		name += "."
	}
	return name
}

var hostnameRe = regexp.MustCompile(`^(\*\.)?([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.?$`)

// ValidHostname reports whether name is a syntactically valid DNS name made
// of letters, digits, hyphens and underscores, optionally with a leading
// wildcard label.
func ValidHostname(name string) bool {
	name = strings.ToLower(name)
	if name == "*" {
		return true
	}
	return len(name) > 0 && len(name) <= 253 && hostnameRe.MatchString(name)
}

// Canonical lowercases name and strips the trailing dot.
func Canonical(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// FindZone returns the zone with the given name.
func (d *Data) FindZone(name string) *Zone {
	name = Canonical(name)
	for _, z := range d.Zones {
		if z.Name == name {
			return z
		}
	}
	return nil
}

// RemoveZone deletes a zone by name and reports whether it existed.
func (d *Data) RemoveZone(name string) bool {
	name = Canonical(name)
	for i, z := range d.Zones {
		if z.Name == name {
			d.Zones = append(d.Zones[:i], d.Zones[i+1:]...)
			return true
		}
	}
	return false
}

// ZoneFor returns the most specific managed zone containing fqdn.
func (d *Data) ZoneFor(fqdn string) *Zone {
	fqdn = Canonical(fqdn)
	var best *Zone
	for _, z := range d.Zones {
		if fqdn == z.Name || strings.HasSuffix(fqdn, "."+z.Name) {
			if best == nil || len(z.Name) > len(best.Name) {
				best = z
			}
		}
	}
	return best
}

// FindOverride returns the override rule with the given id.
func (d *Data) FindOverride(id string) *Override {
	for _, o := range d.Overrides {
		if o.ID == id {
			return o
		}
	}
	return nil
}

// FindRecord returns the record with the given id.
func (z *Zone) FindRecord(id string) *Record {
	for _, r := range z.Records {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// Contains reports whether rec belongs to z.
func (z *Zone) Contains(rec *Record) bool {
	for _, r := range z.Records {
		if r == rec {
			return true
		}
	}
	return false
}

// RemoveRecord deletes a record by id and reports whether it existed.
func (z *Zone) RemoveRecord(id string) bool {
	for i, r := range z.Records {
		if r.ID == id {
			z.Records = append(z.Records[:i], z.Records[i+1:]...)
			return true
		}
	}
	return false
}

// FQDN returns the absolute owner name of r within zone z.
func (z *Zone) FQDN(r *Record) string {
	switch {
	case r.Name == "@" || r.Name == "":
		return z.Name + "."
	case strings.HasSuffix(r.Name, "."):
		return strings.ToLower(r.Name)
	default:
		return strings.ToLower(r.Name) + "." + z.Name + "."
	}
}
