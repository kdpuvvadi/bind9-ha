package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestUpdatePersistsAndRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) error {
		d.Zones = append(d.Zones, &Zone{Name: "example.com", Kind: KindForward})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.Update(func(d *Data) error {
		d.Zones = nil
		return errors.New("boom")
	})
	if got := len(s.Snapshot().Zones); got != 1 {
		t.Fatalf("failed update must not apply, got %d zones", got)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Snapshot().FindZone("Example.COM.") == nil {
		t.Fatal("zone not persisted")
	}
}

func TestZoneForPicksMostSpecific(t *testing.T) {
	d := &Data{Zones: []*Zone{{Name: "example.com"}, {Name: "lab.example.com"}}}
	if z := d.ZoneFor("nas.lab.example.com."); z == nil || z.Name != "lab.example.com" {
		t.Fatalf("got %v", z)
	}
	if z := d.ZoneFor("badexample.com"); z != nil {
		t.Fatalf("must match on label boundary, got %v", z.Name)
	}
}

func TestValidHostname(t *testing.T) {
	for _, ok := range []string{"example.com", "Example.COM.", "_sip._tcp.home.lan", "*.lab.home.lan", "lan", "1.168.192.in-addr.arpa"} {
		if !ValidHostname(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "bad name", "bad!.com", "-x.com", "a..b", "x.*.com", "."} {
		if ValidHostname(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestRecordFQDN(t *testing.T) {
	z := &Zone{Name: "example.com"}
	cases := map[string]string{"@": "example.com.", "NAS": "nas.example.com.", "x.example.com.": "x.example.com."}
	for name, want := range cases {
		if got := z.FQDN(&Record{Name: name}); got != want {
			t.Errorf("%s: got %s want %s", name, got, want)
		}
	}
}
