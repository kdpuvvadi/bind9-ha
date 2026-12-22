package service

import (
	"testing"

	"bind9-manager/internal/store"
)

func TestNormalizeRecord(t *testing.T) {
	z := &store.Zone{Name: "home.lan"}
	good := []*store.Record{
		{Name: "NAS", Type: "a", Value: "192.168.1.2"},
		{Name: "", Type: "AAAA", Value: "FD00::1"},
		{Name: "www", Type: "CNAME", Value: "nas"},
		{Name: "@", Type: "MX", Priority: 10, Value: "mail.home.lan."},
		{Name: "_http._tcp", Type: "SRV", Priority: 0, Weight: 5, Port: 80, Value: "nas"},
		{Name: "@", Type: "TXT", Value: "hello world"},
		{Name: "@", Type: "CAA", Value: `0 issue "letsencrypt.org"`},
		{Name: "*", Type: "A", Value: "10.0.0.1"},
	}
	for _, r := range good {
		if err := normalizeRecord(z, r); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if good[0].Name != "nas" || good[0].Type != "A" || good[1].Name != "@" || good[1].Value != "fd00::1" {
		t.Fatalf("not normalized: %+v %+v", good[0], good[1])
	}

	bad := []*store.Record{
		{Name: "x", Type: "A", Value: "fd00::1"},
		{Name: "x", Type: "AAAA", Value: "10.0.0.1"},
		{Name: "x", Type: "A", Value: "300.1.1.1"},
		{Name: "x", Type: "SPF", Value: "v=spf1"},
		{Name: "x", Type: "A", Value: ""},
		{Name: "x.other.org.", Type: "A", Value: "10.0.0.1"},
		{Name: "@", Type: "CAA", Value: "nonsense"},
	}
	for _, r := range bad {
		if err := normalizeRecord(z, r); err == nil {
			t.Errorf("%+v: expected error", r)
		}
	}
}

func TestCNAMEConflicts(t *testing.T) {
	z := &store.Zone{Name: "home.lan", Records: []*store.Record{{ID: "1", Name: "nas", Type: "A", Value: "10.0.0.1"}}}
	if err := checkCNAMEConflicts(z, &store.Record{ID: "2", Name: "nas", Type: "CNAME", Value: "x"}); err == nil {
		t.Fatal("CNAME next to A must fail")
	}
	if err := checkCNAMEConflicts(z, &store.Record{ID: "2", Name: "nas", Type: "AAAA", Value: "fd00::1"}); err != nil {
		t.Fatal(err)
	}
	if err := checkCNAMEConflicts(z, &store.Record{ID: "3", Name: "@", Type: "CNAME", Value: "x"}); err == nil {
		t.Fatal("apex CNAME must fail")
	}
}
