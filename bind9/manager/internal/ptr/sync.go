package ptr

import (
	"net/netip"
	"strings"
	"time"

	"bind9-manager/internal/store"
)

// Options controls automatic PTR generation.
type Options struct {
	Enabled     bool
	AutoReverse bool
	V4Prefix    int
	V6Prefix    int
}

// Conflict describes an address whose PTR could not be generated.
type Conflict struct {
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	Reason   string `json:"reason"`
}

// Report summarizes a Sync run.
type Report struct {
	Conflicts []Conflict `json:"conflicts"`
}

type desired struct {
	ip     netip.Addr
	target string
	source string
	zone   *store.Zone
}

// MostSpecificReverseZone returns the longest reverse zone containing name.
func MostSpecificReverseZone(d *store.Data, name string) *store.Zone {
	var best *store.Zone
	for _, z := range d.Zones {
		if z.Kind != store.KindReverse {
			continue
		}
		if name == z.Name || strings.HasSuffix(name, "."+z.Name) {
			if best == nil || len(z.Name) > len(best.Name) {
				best = z
			}
		}
	}
	return best
}

// Sync reconciles automatic PTR records with every forward A and AAAA
// record. It creates reverse zones when allowed, updates PTRs whose target
// or address changed, removes PTRs whose source record is gone, and deletes
// auto-created reverse zones that end up empty. Manual PTRs are never
// modified.
func Sync(d *store.Data, o Options, now time.Time) Report {
	var rep Report
	keep := map[*store.Record]bool{}
	claimed := map[string]string{}

	if o.Enabled {
		for _, want := range collect(d) {
			rev := ReverseName(want.ip)
			rz := MostSpecificReverseZone(d, rev)
			if rz == nil && o.AutoReverse {
				rz = createReverseZone(d, want, o, now)
			}
			if rz == nil {
				rep.Conflicts = append(rep.Conflicts, Conflict{want.ip.String(), want.target, "no reverse zone covers this address"})
				continue
			}
			rel := strings.TrimSuffix(strings.TrimSuffix(rev, rz.Name), ".")
			if rel == "" {
				rel = "@"
			}
			if manualPTR(rz, rel) {
				rep.Conflicts = append(rep.Conflicts, Conflict{want.ip.String(), want.target, "a manual PTR record already exists"})
				continue
			}
			key := rz.Name + "/" + rel
			if other, ok := claimed[key]; ok {
				rep.Conflicts = append(rep.Conflicts, Conflict{want.ip.String(), want.target, "address already has a PTR to " + other})
				continue
			}
			claimed[key] = want.target

			rec := findAuto(d, want.source)
			if rec != nil && !rz.Contains(rec) {
				removeFromAll(d, rec)
				rec = nil
			}
			if rec == nil {
				rec = &store.Record{ID: store.NewID(), Type: "PTR", Auto: true, Source: want.source}
				rz.Records = append(rz.Records, rec)
			}
			rec.Name = rel
			rec.Value = want.target
			keep[rec] = true
		}
	}

	for _, z := range d.Zones {
		if z.Kind != store.KindReverse {
			continue
		}
		kept := z.Records[:0]
		for _, r := range z.Records {
			if !r.Auto || keep[r] {
				kept = append(kept, r)
			}
		}
		z.Records = kept
	}
	zones := d.Zones[:0]
	for _, z := range d.Zones {
		if z.Kind == store.KindReverse && z.Auto && len(z.Records) == 0 {
			continue
		}
		zones = append(zones, z)
	}
	d.Zones = zones
	return rep
}

func collect(d *store.Data) []desired {
	var out []desired
	for _, z := range d.Zones {
		if z.Kind != store.KindForward {
			continue
		}
		for _, r := range z.Records {
			if r.Type != "A" && r.Type != "AAAA" {
				continue
			}
			ip, err := netip.ParseAddr(r.Value)
			if err != nil {
				continue
			}
			out = append(out, desired{ip: ip.Unmap(), target: z.FQDN(r), source: z.Name + "/" + r.ID, zone: z})
		}
	}
	return out
}

func createReverseZone(d *store.Data, want desired, o Options, now time.Time) *store.Zone {
	pfx := PrefixFor(want.ip, o.V4Prefix, o.V6Prefix)
	name, err := ZoneForPrefix(pfx)
	if err != nil {
		return nil
	}
	soa := want.zone.SOA
	soa.Serial = 0
	z := &store.Zone{
		Name:      name,
		Kind:      store.KindReverse,
		CIDR:      pfx.String(),
		TTL:       want.zone.TTL,
		SOA:       soa,
		Auto:      true,
		CreatedAt: now,
	}
	d.Zones = append(d.Zones, z)
	return z
}

func manualPTR(z *store.Zone, rel string) bool {
	for _, r := range z.Records {
		if r.Type == "PTR" && !r.Auto && strings.EqualFold(r.Name, rel) {
			return true
		}
	}
	return false
}

func findAuto(d *store.Data, source string) *store.Record {
	for _, z := range d.Zones {
		for _, r := range z.Records {
			if r.Auto && r.Source == source {
				return r
			}
		}
	}
	return nil
}

func removeFromAll(d *store.Data, rec *store.Record) {
	for _, z := range d.Zones {
		z.RemoveRecord(rec.ID)
	}
}
