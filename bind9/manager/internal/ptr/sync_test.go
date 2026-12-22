package ptr

import (
	"testing"
	"time"

	"bind9-manager/internal/store"
)

var opts = Options{Enabled: true, AutoReverse: true, V4Prefix: 24, V6Prefix: 64}

func forward(records ...*store.Record) *store.Data {
	return &store.Data{Zones: []*store.Zone{{
		Name: "home.lan", Kind: store.KindForward, TTL: 3600,
		SOA:     store.SOA{PrimaryNS: "ns1.home.lan", AdminEmail: "admin@home.lan"},
		Records: records,
	}}}
}

func ptrs(d *store.Data, zone string) map[string]string {
	out := map[string]string{}
	if z := d.FindZone(zone); z != nil {
		for _, r := range z.Records {
			if r.Type == "PTR" {
				out[r.Name] = r.Value
			}
		}
	}
	return out
}

func TestSyncCreatesReverseZoneAndPTR(t *testing.T) {
	d := forward(
		&store.Record{ID: "a1", Name: "nas", Type: "A", Value: "192.168.1.20"},
		&store.Record{ID: "a2", Name: "nas", Type: "AAAA", Value: "fd00::20"},
	)
	Sync(d, opts, time.Now())
	if got := ptrs(d, "1.168.192.in-addr.arpa"); got["20"] != "nas.home.lan." {
		t.Fatalf("v4 PTR: %v", got)
	}
	z := d.FindZone("1.168.192.in-addr.arpa")
	if !z.Auto || z.CIDR != "192.168.1.0/24" || z.SOA.PrimaryNS != "ns1.home.lan" {
		t.Fatalf("auto zone: %+v", z)
	}
	v6 := ptrs(d, "0.0.0.0.0.0.0.0.0.0.0.0.0.0.d.f.ip6.arpa")
	if v6["0.2.0.0.0.0.0.0.0.0.0.0.0.0.0.0"] != "nas.home.lan." {
		t.Fatalf("v6 PTR: %v", v6)
	}
}

func TestSyncUsesMostSpecificExistingZone(t *testing.T) {
	d := forward(&store.Record{ID: "a1", Name: "nas", Type: "A", Value: "10.1.2.3"})
	d.Zones = append(d.Zones,
		&store.Zone{Name: "10.in-addr.arpa", Kind: store.KindReverse},
		&store.Zone{Name: "1.10.in-addr.arpa", Kind: store.KindReverse},
	)
	Sync(d, opts, time.Now())
	if got := ptrs(d, "1.10.in-addr.arpa"); got["3.2"] != "nas.home.lan." {
		t.Fatalf("got %v", got)
	}
	if d.FindZone("2.1.10.in-addr.arpa") != nil {
		t.Fatal("must not auto-create when a covering zone exists")
	}
}

func TestSyncFollowsIPChangeAndDeletion(t *testing.T) {
	rec := &store.Record{ID: "a1", Name: "nas", Type: "A", Value: "192.168.1.20"}
	d := forward(rec)
	Sync(d, opts, time.Now())

	rec.Value = "192.168.5.7"
	Sync(d, opts, time.Now())
	if d.FindZone("1.168.192.in-addr.arpa") != nil {
		t.Fatal("empty auto zone must be removed after IP change")
	}
	if got := ptrs(d, "5.168.192.in-addr.arpa"); got["7"] != "nas.home.lan." || len(got) != 1 {
		t.Fatalf("got %v", got)
	}

	rec.Name = "storage"
	Sync(d, opts, time.Now())
	if got := ptrs(d, "5.168.192.in-addr.arpa"); got["7"] != "storage.home.lan." {
		t.Fatalf("rename not followed: %v", got)
	}

	d.Zones[0].Records = nil
	Sync(d, opts, time.Now())
	if len(d.Zones) != 1 {
		t.Fatalf("expected only the forward zone, got %d zones", len(d.Zones))
	}
}

func TestSyncProtectsManualPTR(t *testing.T) {
	d := forward(&store.Record{ID: "a1", Name: "nas", Type: "A", Value: "192.168.1.20"})
	d.Zones = append(d.Zones, &store.Zone{Name: "1.168.192.in-addr.arpa", Kind: store.KindReverse,
		Records: []*store.Record{{ID: "m1", Name: "20", Type: "PTR", Value: "custom.example."}}})
	rep := Sync(d, opts, time.Now())
	if got := ptrs(d, "1.168.192.in-addr.arpa"); got["20"] != "custom.example." || len(got) != 1 {
		t.Fatalf("manual PTR overwritten: %v", got)
	}
	if len(rep.Conflicts) != 0 {
		t.Fatalf("a manual PTR is not a conflict, got %v", rep.Conflicts)
	}
}

func TestSyncBackfillsWhenReverseZoneAdded(t *testing.T) {
	d := forward(&store.Record{ID: "a1", Name: "nas", Type: "A", Value: "172.16.0.9"})
	noAuto := opts
	noAuto.AutoReverse = false
	rep := Sync(d, noAuto, time.Now())
	if len(rep.Conflicts) != 1 || len(d.Zones) != 1 {
		t.Fatalf("expected unplaced address, got %v", rep.Conflicts)
	}
	d.Zones = append(d.Zones, &store.Zone{Name: "16.172.in-addr.arpa", Kind: store.KindReverse})
	Sync(d, noAuto, time.Now())
	if got := ptrs(d, "16.172.in-addr.arpa"); got["9.0"] != "nas.home.lan." {
		t.Fatalf("backfill: %v", got)
	}
}

func TestSyncDuplicateAddress(t *testing.T) {
	d := forward(
		&store.Record{ID: "a1", Name: "nas", Type: "A", Value: "192.168.1.20"},
		&store.Record{ID: "a2", Name: "files", Type: "A", Value: "192.168.1.20"},
	)
	rep := Sync(d, opts, time.Now())
	if got := ptrs(d, "1.168.192.in-addr.arpa"); len(got) != 1 || got["20"] != "nas.home.lan." {
		t.Fatalf("got %v", got)
	}
	if len(rep.Conflicts) != 0 {
		t.Fatalf("a shared address is not a conflict, got %v", rep.Conflicts)
	}
}

func TestSyncSharedAddressPrefersApex(t *testing.T) {
	d := forward(
		&store.Record{ID: "a1", Name: "ns1", Type: "A", Value: "10.20.30.5"},
		&store.Record{ID: "a2", Name: "@", Type: "A", Value: "10.20.30.5"},
	)
	Sync(d, opts, time.Now())
	if got := ptrs(d, "30.20.10.in-addr.arpa"); len(got) != 1 || got["5"] != "home.lan." {
		t.Fatalf("got %v", got)
	}
}

func TestSyncDisabledRemovesAutoPTRs(t *testing.T) {
	d := forward(&store.Record{ID: "a1", Name: "nas", Type: "A", Value: "192.168.1.20"})
	Sync(d, opts, time.Now())
	Sync(d, Options{}, time.Now())
	if len(d.Zones) != 1 {
		t.Fatal("auto zone must be removed when auto PTR is disabled")
	}
}
