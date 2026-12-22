package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bind9-manager/internal/config"
	"bind9-manager/internal/store"
)

type okValidator struct{ fail bool }

func (v okValidator) CheckConf(string) error { return nil }
func (v okValidator) CheckZone(string, string) error {
	if v.fail {
		return errors.New("rejected")
	}
	return nil
}

type countingReloader struct{ n int }

func (r *countingReloader) Reload() error { r.n++; return nil }

func newTestService(t *testing.T) (*Service, *countingReloader) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	rl := &countingReloader{}
	s := New(st, config.Defaults(), config.NewPaths(dir), okValidator{}, rl)
	s.Now = func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }
	return s, rl
}

func TestCreateZoneWithGlueAndPTR(t *testing.T) {
	s, rl := newTestService(t)
	z, err := s.CreateZone(ZoneRequest{Name: "Home.Lan.", NSAddress: "192.168.1.2"})
	if err != nil {
		t.Fatal(err)
	}
	if z.Name != "home.lan" || z.SOA.PrimaryNS != "ns1.home.lan" || z.SOA.AdminEmail != "hostmaster@home.lan" {
		t.Fatalf("defaults: %+v", z)
	}
	d := s.Store.Snapshot()
	rz := d.FindZone("1.168.192.in-addr.arpa")
	if rz == nil || len(rz.Records) != 1 || rz.Records[0].Value != "ns1.home.lan." {
		t.Fatalf("expected auto PTR for glue, got %+v", rz)
	}
	if rl.n != 1 {
		t.Fatalf("expected one reload, got %d", rl.n)
	}
	b, err := os.ReadFile(s.Paths.ZoneFile("home.lan"))
	if err != nil || !strings.Contains(string(b), "2026122200 ; serial") {
		t.Fatalf("zone file: %v\n%s", err, b)
	}
}

func TestCreateZoneRequiresGlueForInZoneNS(t *testing.T) {
	s, _ := newTestService(t)
	_, err := s.CreateZone(ZoneRequest{Name: "home.lan"})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected validation error, got %v", err)
	}
	if _, err := s.CreateZone(ZoneRequest{Name: "home.lan", PrimaryNS: "ns.example.net"}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateReverseZoneFromCIDRAdoptsAutoZone(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.CreateZone(ZoneRequest{Name: "home.lan", NSAddress: "10.0.0.2"}); err != nil {
		t.Fatal(err)
	}
	z, err := s.CreateZone(ZoneRequest{CIDR: "10.0.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if z.Name != "0.0.10.in-addr.arpa" || z.Auto {
		t.Fatalf("expected adopted manual zone, got %+v", z)
	}
	if _, err := s.CreateZone(ZoneRequest{CIDR: "10.0.0.0/24"}); err == nil {
		t.Fatal("duplicate zone must fail")
	}
}

func TestRecordLifecycleUpdatesSerialAndPTR(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.CreateZone(ZoneRequest{Name: "home.lan", PrimaryNS: "ns.example.net"}); err != nil {
		t.Fatal(err)
	}
	rec, err := s.AddRecord("home.lan", store.Record{Name: "nas", Type: "A", Value: "192.168.1.20"})
	if err != nil {
		t.Fatal(err)
	}
	d := s.Store.Snapshot()
	if d.FindZone("home.lan").SOA.Serial != 2026122201 {
		t.Fatalf("serial not bumped: %d", d.FindZone("home.lan").SOA.Serial)
	}
	rz := d.FindZone("1.168.192.in-addr.arpa")
	if rz == nil || rz.Records[0].Name != "20" {
		t.Fatalf("PTR missing: %+v", rz)
	}
	if err := s.DeleteRecord(rz.Name, rz.Records[0].ID); err == nil {
		t.Fatal("auto PTR must not be deletable")
	}
	if _, err := s.UpdateRecord("home.lan", rec.ID, store.Record{Name: "nas", Type: "A", Value: "192.168.1.21"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Store.Snapshot().FindZone("1.168.192.in-addr.arpa").Records[0].Name; got != "21" {
		t.Fatalf("PTR not moved: %s", got)
	}
	if err := s.DeleteRecord("home.lan", rec.ID); err != nil {
		t.Fatal(err)
	}
	if s.Store.Snapshot().FindZone("1.168.192.in-addr.arpa") != nil {
		t.Fatal("auto reverse zone should be gone")
	}
}

func TestValidationFailureLeavesStoreUntouched(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.CreateZone(ZoneRequest{Name: "home.lan", PrimaryNS: "ns.example.net"}); err != nil {
		t.Fatal(err)
	}
	s.Checker = okValidator{fail: true}
	if _, err := s.AddRecord("home.lan", store.Record{Name: "x", Type: "A", Value: "10.0.0.1"}); err == nil {
		t.Fatal("expected validation failure")
	}
	if n := len(s.Store.Snapshot().FindZone("home.lan").Records); n != 0 {
		t.Fatalf("store changed despite failure: %d records", n)
	}
}
