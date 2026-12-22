package acl

import (
	"net/netip"
	"testing"
)

func TestAllows(t *testing.T) {
	l := Parse([]string{"192.168.1.0/24", "10.0.0.5", "localhost", "bogus"})
	for addr, want := range map[string]bool{
		"192.168.1.77":        true,
		"::ffff:192.168.1.77": true,
		"10.0.0.5":            true,
		"10.0.0.6":            false,
		"127.0.0.1":           true,
		"8.8.8.8":             false,
	} {
		if got := l.Allows(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: got %v want %v", addr, got, want)
		}
	}
	if !Parse([]string{"any"}).Allows(netip.MustParseAddr("8.8.8.8")) {
		t.Error("any must match everything")
	}
	if Parse([]string{"none"}).Allows(netip.MustParseAddr("127.0.0.1")) {
		t.Error("none must match nothing")
	}
	if !Parse([]string{"localnets"}).Allows(netip.MustParseAddr("100.101.1.2")) {
		t.Error("localnets should include CGNAT (Tailscale) addresses")
	}
}
