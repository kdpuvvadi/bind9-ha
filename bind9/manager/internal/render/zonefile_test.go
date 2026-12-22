package render

import (
	"strings"
	"testing"

	"bind9-manager/internal/store"
)

func testZone() *store.Zone {
	return &store.Zone{
		Name: "example.com",
		TTL:  3600,
		SOA: store.SOA{
			PrimaryNS: "ns1.example.com", AdminEmail: "host.master@example.com",
			Serial: 2026122200, Refresh: 3600, Retry: 600, Expire: 604800, Minimum: 300,
		},
		Records: []*store.Record{
			{Name: "ns1", Type: "A", Value: "192.168.1.2"},
			{Name: "@", Type: "MX", Priority: 10, Value: "mail"},
			{Name: "_sip._tcp", Type: "SRV", Priority: 1, Weight: 5, Port: 5060, Value: "sip.example.com.", TTL: 60},
			{Name: "@", Type: "TXT", Value: `v=spf1 "quoted" -all`},
		},
	}
}

func TestZoneFile(t *testing.T) {
	out := ZoneFile(testZone())
	for _, want := range []string{
		"$ORIGIN example.com.\n",
		"$TTL 3600\n",
		`ns1.example.com. host\.master.example.com. (`,
		"2026122200 ; serial",
		"@\tIN\tNS\tns1.example.com.\n",
		"ns1\t\tIN\tA\t192.168.1.2\n",
		"@\t\tIN\tMX\t10 mail\n",
		"_sip._tcp\t60\tIN\tSRV\t1 5 5060 sip.example.com.\n",
		`"v=spf1 \"quoted\" -all"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestZoneFileUsesExplicitApexNS(t *testing.T) {
	z := testZone()
	z.Records = append(z.Records, &store.Record{Name: "@", Type: "NS", Value: "ns.other.net."})
	out := ZoneFile(z)
	if strings.Contains(out, "NS\tns1.example.com.") {
		t.Fatal("default NS must not be added when an apex NS exists")
	}
	if strings.Index(out, "ns.other.net.") > strings.Index(out, "192.168.1.2") {
		t.Fatal("NS records must come first")
	}
}

func TestQuoteTXTSplitsLongValues(t *testing.T) {
	got := QuoteTXT(strings.Repeat("a", 300))
	if strings.Count(got, `"`) != 4 {
		t.Fatalf("expected two strings, got %s", got)
	}
}
