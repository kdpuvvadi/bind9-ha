package service

import (
	"strings"
	"testing"

	"bind9-manager/internal/render"
	"bind9-manager/internal/store"
)

const foreignZone = `$ORIGIN example.org.
$TTL 7200
@	IN SOA ns1.example.org. dns\.admin.example.org. ( 2024010101 3600 900 604800 300 )
	IN NS ns1
	IN MX 10 mail
ns1	IN A 192.0.2.53
www	300 IN A 192.0.2.80
www	IN AAAA 2001:db8::80
mail	IN A 192.0.2.25
blog	IN CNAME www
_sip._tcp	IN SRV 10 60 5060 sip.example.org.
@	IN TXT "v=spf1 mx -all"
@	IN CAA 0 issue "letsencrypt.org"
@	IN DNSKEY 257 3 13 AAAA
other.net.	IN A 192.0.2.1
`

func TestImportZoneFromAnotherServer(t *testing.T) {
	s, _ := newTestService(t)
	res, err := s.ImportZone("", foreignZone, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Zone != "example.org" || !res.Created || res.Added != 10 {
		t.Fatalf("result: %+v", res)
	}
	if len(res.Skipped) != 2 {
		t.Fatalf("expected DNSKEY and out-of-zone records skipped: %v", res.Skipped)
	}
	z := s.Store.Snapshot().FindZone("example.org")
	if z.TTL != 7200 || z.SOA.PrimaryNS != "ns1.example.org" || z.SOA.AdminEmail != "dns.admin@example.org" || z.SOA.Retry != 900 {
		t.Fatalf("zone: %+v", z)
	}
	var www *store.Record
	for _, r := range z.Records {
		if r.Name == "www" && r.Type == "A" {
			www = r
		}
		if r.Type == "TXT" && r.Value != "v=spf1 mx -all" {
			t.Errorf("TXT value = %q", r.Value)
		}
		if r.Type == "MX" && (r.Priority != 10 || r.Value != "mail.example.org.") {
			t.Errorf("MX = %+v", r)
		}
	}
	if www == nil || www.TTL != 300 {
		t.Fatalf("www: %+v", www)
	}
	if rz := s.Store.Snapshot().FindZone("2.0.192.in-addr.arpa"); rz == nil {
		t.Fatal("imported A records should get automatic PTRs")
	}
}

func TestImportZoneRoundTrip(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.ImportZone("", foreignZone, ""); err != nil {
		t.Fatal(err)
	}
	exported := render.ZoneFile(s.Store.Snapshot().FindZone("example.org"))

	s2, _ := newTestService(t)
	res, err := s2.ImportZone("example.org", exported, "")
	if err != nil {
		t.Fatal(err)
	}
	a := s.Store.Snapshot().FindZone("example.org")
	b := s2.Store.Snapshot().FindZone("example.org")
	if res.Added != len(a.Records) || len(b.Records) != len(a.Records) || len(res.Skipped) != 0 {
		t.Fatalf("round trip: added %d of %d, skipped %v", res.Added, len(a.Records), res.Skipped)
	}
}

func TestImportZoneMergeAndReplace(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.CreateZone(ZoneRequest{Name: "home.lan", NSAddress: "192.168.1.2"}); err != nil {
		t.Fatal(err)
	}
	file := "nas IN A 192.168.1.10\nns1 IN A 192.168.1.2\n"
	res, err := s.ImportZone("home.lan", file, ImportMerge)
	if err != nil || res.Created || res.Added != 1 {
		t.Fatalf("merge: %+v %v", res, err)
	}
	res, err = s.ImportZone("home.lan", "tv IN A 192.168.1.20\n", ImportReplace)
	if err != nil || res.Added != 1 {
		t.Fatalf("replace: %+v %v", res, err)
	}
	z := s.Store.Snapshot().FindZone("home.lan")
	if len(z.Records) != 1 || z.Records[0].Name != "tv" {
		t.Fatalf("after replace: %+v", z.Records)
	}
	if _, err := s.ImportZone("home.lan", "x IN A not-an-ip\n", ImportMerge); err == nil {
		t.Fatal("expected parse error")
	}
	if _, err := s.ImportZone("", "www IN A 192.0.2.1\n", ""); err == nil || !strings.Contains(err.Error(), "zone name") {
		t.Fatalf("expected missing zone name error, got %v", err)
	}
}

func TestRestore(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.CreateZone(ZoneRequest{Name: "old.lan", NSAddress: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	backup := &store.Data{
		Zones: []*store.Zone{{
			Name: "home.lan", Kind: store.KindForward, TTL: 3600,
			SOA: store.SOA{PrimaryNS: "ns1.home.lan", AdminEmail: "hostmaster@home.lan", Refresh: 3600, Retry: 600, Expire: 1209600, Minimum: 300},
			Records: []*store.Record{
				{ID: "a1", Name: "ns1", Type: "A", Value: "192.168.1.2"},
				{ID: "p1", Name: "2", Type: "PTR", Value: "ns1.home.lan.", Auto: true},
			},
		}},
		Overrides: []*store.Override{{Hostname: "api.example.com", MinTTL: 3600, Enabled: true}},
		QueryLog:  store.QueryLogSettings{Enabled: false, RetentionDays: 30},
	}
	if err := s.Restore(backup); err != nil {
		t.Fatal(err)
	}
	d := s.Store.Snapshot()
	if d.FindZone("old.lan") != nil || d.FindZone("home.lan") == nil {
		t.Fatalf("zones: %+v", d.Zones)
	}
	if len(d.FindZone("home.lan").Records) != 1 {
		t.Fatal("auto records in a backup must be dropped and regenerated")
	}
	if d.FindZone("1.168.192.in-addr.arpa") == nil || len(d.Overrides) != 1 || d.QueryLog.RetentionDays != 30 {
		t.Fatalf("restored data: %+v", d)
	}

	bad := &store.Data{Zones: []*store.Zone{{Name: "x.lan", Kind: store.KindForward, Records: []*store.Record{{Name: "a", Type: "A", Value: "nope"}}}}}
	if err := s.Restore(bad); err == nil {
		t.Fatal("expected invalid record error")
	}
	if s.Store.Snapshot().FindZone("home.lan") == nil {
		t.Fatal("failed restore must leave data unchanged")
	}
}
