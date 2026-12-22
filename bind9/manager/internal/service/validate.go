package service

import (
	"fmt"
	"strings"

	"github.com/miekg/dns"

	"bind9-manager/internal/render"
	"bind9-manager/internal/store"
)

// RecordTypes are the record types the GUI can create.
var RecordTypes = []string{"A", "AAAA", "CNAME", "MX", "TXT", "SRV", "NS", "CAA", "PTR"}

// ValidationError is returned for invalid user input.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

func supportedType(t string) bool {
	for _, s := range RecordTypes {
		if s == t {
			return true
		}
	}
	return false
}

// normalizeRecord cleans up user input and validates the record by parsing
// it the same way named will.
func normalizeRecord(z *store.Zone, r *store.Record) error {
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	r.Name = strings.ToLower(strings.TrimSpace(r.Name))
	r.Value = strings.TrimSpace(r.Value)
	if r.Name == "" {
		r.Name = "@"
	}
	if !supportedType(r.Type) {
		return invalid("unsupported record type %q", r.Type)
	}
	if r.Value == "" {
		return invalid("value is required")
	}
	if r.Name != "@" {
		if _, ok := dns.IsDomainName(r.Name); !ok {
			return invalid("%q is not a valid name", r.Name)
		}
		if strings.HasSuffix(r.Name, ".") && store.Canonical(r.Name) != z.Name && !strings.HasSuffix(store.Canonical(r.Name), "."+z.Name) {
			return invalid("%s is outside zone %s", r.Name, z.Name)
		}
	}
	if r.Type == "A" || r.Type == "AAAA" {
		r.Value = strings.ToLower(r.Value)
	}
	if r.Type != "MX" && r.Type != "SRV" {
		r.Priority = 0
	}
	if r.Type != "SRV" {
		r.Weight, r.Port = 0, 0
	}

	zp := dns.NewZoneParser(strings.NewReader(render.RecordLine(r)+"\n"), z.Name+".", "")
	rr, ok := zp.Next()
	if err := zp.Err(); err != nil {
		return invalid("invalid %s record: %s", r.Type, cleanParseErr(err))
	}
	if !ok || rr == nil {
		return invalid("invalid %s record", r.Type)
	}
	return nil
}

// checkCNAMEConflicts rejects a CNAME that shares its name with other data.
func checkCNAMEConflicts(z *store.Zone, r *store.Record) error {
	owner := z.FQDN(r)
	for _, o := range z.Records {
		if o.ID == r.ID || z.FQDN(o) != owner {
			continue
		}
		if r.Type == "CNAME" || o.Type == "CNAME" {
			return invalid("%s already has records; a CNAME cannot share a name with other records", owner)
		}
	}
	if r.Type == "CNAME" && r.Name == "@" {
		return invalid("a CNAME cannot be placed at the zone apex")
	}
	return nil
}

func cleanParseErr(err error) string {
	s := err.Error()
	if i := strings.Index(s, ": "); i >= 0 && strings.HasPrefix(s, "dns: ") {
		s = s[len("dns: "):]
	}
	if i := strings.Index(s, " at line"); i >= 0 {
		s = s[:i]
	}
	return s
}
