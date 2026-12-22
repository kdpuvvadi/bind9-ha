package ptr

import (
	"net/netip"
	"strings"
	"testing"
)

func TestReverseNameV4(t *testing.T) {
	got := ReverseName(netip.MustParseAddr("192.168.1.20"))
	if got != "20.1.168.192.in-addr.arpa" {
		t.Fatal(got)
	}
	if got := ReverseName(netip.MustParseAddr("::ffff:10.0.0.1")); got != "1.0.0.10.in-addr.arpa" {
		t.Fatalf("mapped address: %s", got)
	}
}

func TestReverseNameV6(t *testing.T) {
	got := ReverseName(netip.MustParseAddr("2001:db8::567:89ab"))
	want := "b.a.9.8.7.6.5.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestZoneForPrefix(t *testing.T) {
	cases := map[string]string{
		"192.168.1.0/24":  "1.168.192.in-addr.arpa",
		"10.20.0.0/16":    "20.10.in-addr.arpa",
		"10.0.0.0/8":      "10.in-addr.arpa",
		"2001:db8::/32":   "8.b.d.0.1.0.0.2.ip6.arpa",
		"2001:db8:1::/48": "1.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa",
	}
	for cidr, want := range cases {
		got, err := ZoneForPrefix(netip.MustParsePrefix(cidr))
		if err != nil || got != want {
			t.Errorf("%s: got %q err %v, want %q", cidr, got, err, want)
		}
	}
	for _, bad := range []string{"192.168.1.0/25", "10.0.0.0/32", "2001:db8::/33"} {
		if _, err := ZoneForPrefix(netip.MustParsePrefix(bad)); err == nil {
			t.Errorf("%s: expected error", bad)
		}
	}
}

func TestPrefixForZoneRoundTrip(t *testing.T) {
	for _, cidr := range []string{"192.168.1.0/24", "10.0.0.0/8", "2001:db8::/32", "fd00:1234:5600::/40"} {
		p := netip.MustParsePrefix(cidr)
		zone, err := ZoneForPrefix(p)
		if err != nil {
			t.Fatal(err)
		}
		back, err := PrefixForZone(zone + ".")
		if err != nil || back != p {
			t.Errorf("%s -> %s -> %v (%v)", cidr, zone, back, err)
		}
	}
}

func TestReverseNameFallsInsideZone(t *testing.T) {
	ip := netip.MustParseAddr("fd00::1")
	zone, _ := ZoneForPrefix(PrefixFor(ip, 24, 64))
	if !strings.HasSuffix(ReverseName(ip), "."+zone) {
		t.Fatalf("%s not under %s", ReverseName(ip), zone)
	}
}
