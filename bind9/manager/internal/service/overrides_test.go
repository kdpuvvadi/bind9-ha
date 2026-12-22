package service

import (
	"testing"

	"bind9-manager/internal/store"
)

func TestOverrideCRUD(t *testing.T) {
	s, _ := newTestService(t)
	if _, err := s.CreateZone(ZoneRequest{Name: "home.lan", PrimaryNS: "ns.example.net"}); err != nil {
		t.Fatal(err)
	}
	var seen [][]*store.Override
	s.OnOverridesChange(func(r []*store.Override) { seen = append(seen, r) })

	o, err := s.CreateOverride(OverrideRequest{Hostname: "WWW.Google.com.", MinTTL: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if o.Hostname != "www.google.com" || !o.Enabled {
		t.Fatalf("got %+v", o)
	}
	bad := []OverrideRequest{
		{Hostname: "www.google.com", MinTTL: 3600},
		{Hostname: "nas.home.lan", MinTTL: 3600},
		{Hostname: "*.google.com", MinTTL: 3600},
		{Hostname: "example.org", MinTTL: 10},
		{Hostname: "example.org", MinTTL: 100000},
		{Hostname: "localhost", MinTTL: 600},
	}
	for _, req := range bad {
		if _, err := s.CreateOverride(req); err == nil {
			t.Errorf("%+v: expected error", req)
		}
	}

	off := false
	up, err := s.UpdateOverride(o.ID, OverrideRequest{MinTTL: 7200, Enabled: &off})
	if err != nil || up.MinTTL != 7200 || up.Enabled || up.Hostname != "www.google.com" {
		t.Fatalf("update: %+v %v", up, err)
	}
	if err := s.DeleteOverride(o.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOverride(o.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if len(seen) != 3 || len(seen[2]) != 0 {
		t.Fatalf("listener calls: %d", len(seen))
	}
}
