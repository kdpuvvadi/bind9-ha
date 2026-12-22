package service

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"

	"github.com/miekg/dns"

	"bind9-manager/internal/store"
)

// Zone import modes for zones that already exist.
const (
	ImportMerge   = "merge"   // add records that are not present yet
	ImportReplace = "replace" // replace all manual records
)

// ImportResult summarises a zone file import.
type ImportResult struct {
	Zone    string   `json:"zone"`
	Created bool     `json:"created"`
	Added   int      `json:"added"`
	Skipped []string `json:"skipped"`
}

type parsedZone struct {
	name    string
	ttl     uint32
	soa     *dns.SOA
	records []*store.Record
	skipped []string
}

// parseZoneFile reads a zone in master file format. name may be empty when
// the file has an SOA record or a $ORIGIN line.
func parseZoneFile(name, text string) (*parsedZone, error) {
	name = store.Canonical(name)
	if name == "" {
		name = store.Canonical(directive(text, "$ORIGIN"))
	}
	if name == "" {
		// Without an origin, relative names cannot be resolved; read the SOA
		// owner from a first pass with the root as origin.
		zp := dns.NewZoneParser(strings.NewReader(text), ".", "")
		for rr, ok := zp.Next(); ok; rr, ok = zp.Next() {
			if soa, isSOA := rr.(*dns.SOA); isSOA {
				name = store.Canonical(soa.Hdr.Name)
				break
			}
		}
	}
	if name == "" {
		return nil, invalid("enter the zone name; the file has no SOA record or $ORIGIN")
	}
	p := &parsedZone{name: name, ttl: 3600}
	if v, err := strconv.ParseUint(directive(text, "$TTL"), 10, 32); err == nil && v > 0 {
		p.ttl = uint32(v)
	}

	zp := dns.NewZoneParser(strings.NewReader(text), name+".", "")
	zp.SetDefaultTTL(p.ttl)
	zp.SetIncludeAllowed(false)
	seen := map[string]bool{}
	for rr, ok := zp.Next(); ok; rr, ok = zp.Next() {
		h := rr.Header()
		owner := store.Canonical(h.Name)
		if owner != name && !strings.HasSuffix(owner, "."+name) {
			p.skipped = append(p.skipped, fmt.Sprintf("%s: outside zone %s", owner, name))
			continue
		}
		if soa, isSOA := rr.(*dns.SOA); isSOA {
			if owner == name {
				p.soa = soa
			}
			continue
		}
		rec, err := recordFromRR(rr, name)
		if err != nil {
			p.skipped = append(p.skipped, fmt.Sprintf("%s %s: %s", owner, dns.TypeToString[h.Rrtype], err))
			continue
		}
		if rec.TTL == p.ttl {
			rec.TTL = 0
		}
		key := recordKey(rec)
		if seen[key] {
			continue
		}
		seen[key] = true
		p.records = append(p.records, rec)
	}
	if err := zp.Err(); err != nil {
		return nil, invalid("zone file: %s", cleanParseErr(err))
	}
	return p, nil
}

// directive returns the argument of the first $ORIGIN or $TTL line.
func directive(text, name string) string {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && strings.EqualFold(f[0], name) {
			return f[1]
		}
	}
	return ""
}

func recordFromRR(rr dns.RR, zone string) (*store.Record, error) {
	h := rr.Header()
	typ := dns.TypeToString[h.Rrtype]
	if !supportedType(typ) {
		return nil, fmt.Errorf("type not supported")
	}
	owner := store.Canonical(h.Name)
	name := "@"
	if owner != zone {
		name = strings.TrimSuffix(owner, "."+zone)
	}
	rec := &store.Record{Name: name, Type: typ, TTL: h.Ttl}
	switch v := rr.(type) {
	case *dns.MX:
		rec.Priority, rec.Value = v.Preference, v.Mx
	case *dns.SRV:
		rec.Priority, rec.Weight, rec.Port, rec.Value = v.Priority, v.Weight, v.Port, v.Target
	case *dns.TXT:
		rec.Value = strings.Join(v.Txt, "")
	default:
		rec.Value = strings.TrimSpace(strings.TrimPrefix(rr.String(), h.String()))
	}
	return rec, nil
}

// recordKey identifies a record's content for duplicate detection.
func recordKey(r *store.Record) string {
	return fmt.Sprintf("%s|%s|%d %d %d %s", strings.ToLower(r.Name), r.Type, r.Priority, r.Weight, r.Port, strings.ToLower(r.Value))
}

// ImportZone creates a zone from a zone file, or merges into or replaces
// the manual records of an existing zone.
func (s *Service) ImportZone(name, text, mode string) (ImportResult, error) {
	p, err := parseZoneFile(name, text)
	if err != nil {
		return ImportResult{}, err
	}
	if mode == "" {
		mode = ImportMerge
	}
	if mode != ImportMerge && mode != ImportReplace {
		return ImportResult{}, invalid("mode must be merge or replace")
	}
	res := ImportResult{Zone: p.name, Skipped: p.skipped}
	err = s.Mutate(func(d *store.Data) error {
		res.Added, res.Created = 0, false
		z := d.FindZone(p.name)
		if z == nil || z.Auto {
			nz, err := zoneFromImport(d, p)
			if err != nil {
				return err
			}
			if z != nil {
				nz.Records = append(nz.Records, z.Records...)
				d.RemoveZone(z.Name)
			}
			nz.CreatedAt = s.Now()
			d.Zones = append(d.Zones, nz)
			z, res.Created = nz, true
		} else if mode == ImportReplace {
			kept := z.Records[:0]
			for _, r := range z.Records {
				if r.Auto {
					kept = append(kept, r)
				}
			}
			z.Records = kept
			if p.soa != nil {
				applySOA(z, p.soa)
			}
			z.TTL = p.ttl
		}
		existing := map[string]bool{}
		for _, r := range z.Records {
			if !r.Auto {
				existing[recordKey(r)] = true
			}
		}
		for _, r := range p.records {
			rec := *r
			rec.ID = store.NewID()
			if err := normalizeRecord(z, &rec); err != nil {
				return invalid("%s %s: %s", r.Name, r.Type, err.Error())
			}
			if existing[recordKey(&rec)] {
				continue
			}
			existing[recordKey(&rec)] = true
			if err := checkCNAMEConflicts(z, &rec); err != nil {
				return err
			}
			z.Records = append(z.Records, &rec)
			res.Added++
		}
		return nil
	})
	return res, err
}

func zoneFromImport(d *store.Data, p *parsedZone) (*store.Zone, error) {
	req := ZoneRequest{Name: p.name, TTL: p.ttl}
	if p.soa != nil {
		req.PrimaryNS = p.soa.Ns
		req.AdminEmail = emailFromMbox(p.soa.Mbox)
		req.Refresh, req.Retry, req.Expire, req.Minimum = p.soa.Refresh, p.soa.Retry, p.soa.Expire, p.soa.Minttl
	} else {
		for _, r := range p.records {
			if r.Type == "NS" && r.Name == "@" {
				req.PrimaryNS = r.Value
				break
			}
		}
	}
	// An in-zone name server needs an address; the imported A/AAAA record
	// provides it, so only pass it to satisfy the check.
	if primary := store.Canonical(req.PrimaryNS); primary != "" {
		for _, r := range p.records {
			if (r.Type == "A" || r.Type == "AAAA") && store.Canonical(fqdnIn(r.Name, p.name)) == primary {
				req.NSAddress = r.Value
				break
			}
		}
	}
	return buildZone(d, req)
}

func applySOA(z *store.Zone, soa *dns.SOA) {
	if ns := store.Canonical(soa.Ns); ns != "" {
		z.SOA.PrimaryNS = ns
	}
	if e := emailFromMbox(soa.Mbox); e != "" {
		z.SOA.AdminEmail = e
	}
	z.SOA.Refresh = orDefault(soa.Refresh, z.SOA.Refresh)
	z.SOA.Retry = orDefault(soa.Retry, z.SOA.Retry)
	z.SOA.Expire = orDefault(soa.Expire, z.SOA.Expire)
	z.SOA.Minimum = orDefault(soa.Minttl, z.SOA.Minimum)
}

func fqdnIn(name, zone string) string {
	if name == "@" {
		return zone
	}
	return name + "." + zone
}

// emailFromMbox converts "host\.master.example.com." to
// "host.master@example.com".
func emailFromMbox(mbox string) string {
	mbox = strings.TrimSuffix(mbox, ".")
	for i := 0; i < len(mbox); i++ {
		switch mbox[i] {
		case '\\':
			i++
		case '.':
			return strings.ReplaceAll(mbox[:i], `\.`, ".") + "@" + mbox[i+1:]
		}
	}
	return ""
}

// Restore replaces zones, records, cache and query log settings and TTL
// overrides with a backup. Manual records are validated as if entered in
// the UI; automatic PTRs are regenerated. Nothing changes if any of it is
// invalid or named rejects the result.
func (s *Service) Restore(in *store.Data) error {
	if in == nil {
		return invalid("backup has no data")
	}
	return s.Mutate(func(d *store.Data) error {
		next := store.Data{Cache: in.Cache, QueryLog: in.QueryLog}
		if ql := next.QueryLog; ql != (store.QueryLogSettings{}) && (ql.RetentionDays < 1 || ql.RetentionDays > 365) {
			return invalid("backup: query log retention must be between 1 and 365 days")
		}
		names := map[string]bool{}
		for _, src := range in.Zones {
			if src == nil {
				continue
			}
			z := *src
			z.Name = store.Canonical(z.Name)
			if !store.ValidHostname(z.Name) || strings.Contains(z.Name, "*") {
				return invalid("backup: %q is not a valid zone name", src.Name)
			}
			if names[z.Name] {
				return invalid("backup: zone %s appears twice", z.Name)
			}
			names[z.Name] = true
			if z.Kind != store.KindForward && z.Kind != store.KindReverse {
				return invalid("backup: zone %s has unknown kind %q", z.Name, z.Kind)
			}
			if z.TTL == 0 {
				z.TTL = 3600
			}
			z.Records = nil
			for _, r := range src.Records {
				if r == nil || r.Auto {
					continue
				}
				rec := *r
				if rec.ID == "" {
					rec.ID = store.NewID()
				}
				if err := normalizeRecord(&z, &rec); err != nil {
					return invalid("backup: zone %s, %s %s: %s", z.Name, r.Name, r.Type, err.Error())
				}
				if err := checkCNAMEConflicts(&z, &rec); err != nil {
					return invalid("backup: zone %s: %s", z.Name, err.Error())
				}
				z.Records = append(z.Records, &rec)
			}
			next.Zones = append(next.Zones, &z)
		}
		for _, o := range in.Overrides {
			if o == nil {
				continue
			}
			rule := *o
			if rule.ID == "" {
				rule.ID = store.NewID()
			}
			host, err := validateOverride(&next, rule.ID, rule.Hostname, rule.MinTTL)
			if err != nil {
				return invalid("backup: TTL override %s: %s", o.Hostname, err.Error())
			}
			rule.Hostname = host
			next.Overrides = append(next.Overrides, &rule)
		}
		// Keep serials moving forward so clients and secondaries see changes.
		for _, z := range next.Zones {
			if cur := d.FindZone(z.Name); cur != nil && cur.SOA.Serial > z.SOA.Serial {
				z.SOA.Serial = cur.SOA.Serial
			}
			z.Hash = ""
		}
		*d = next
		return nil
	})
}
