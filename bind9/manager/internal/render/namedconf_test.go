package render

import (
	"strings"
	"testing"

	"bind9-manager/internal/config"
	"bind9-manager/internal/store"
)

func TestNamedConf(t *testing.T) {
	o := config.Defaults()
	o.ForwardOnly = true
	o.AllowRecursion = []string{"192.168.1.10/24", "localhost"}
	d := &store.Data{Zones: []*store.Zone{{Name: "example.com"}}}
	out, err := NamedConf(o, d, config.NewPaths("/data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`include "/data/bind/keys/rndc.key";`,
		`acl "recursion_clients" { 192.168.1.0/24; localhost; };`,
		"forwarders { 1.1.1.1; 9.9.9.9; };",
		"forward only;",
		"dnssec-validation auto;",
		`zone "example.com" {`,
		`file "/data/bind/zones/example.com.zone";`,
		`include "/data/bind/keys/manager.key";`,
		`response-policy { zone "ttl-override.rpz"; } break-dnssec yes;`,
		`allow-update { key "manager-key"; };`,
		"querylog yes;",
		`file "/data/bind/log/queries.log" versions 2 size 20m;`,
		"category queries { query_log; };",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestNamedConfWithoutForwarders(t *testing.T) {
	o := config.Defaults()
	o.Forwarders = nil
	out, err := NamedConf(o, &store.Data{}, config.NewPaths("/data"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "forwarders") {
		t.Fatal("no forwarders block expected for full recursion")
	}
}

func TestNamedConfRejectsBadInput(t *testing.T) {
	o := config.Defaults()
	o.Forwarders = []string{"dns.google"}
	if _, err := NamedConf(o, &store.Data{}, config.NewPaths("/data")); err == nil {
		t.Fatal("expected error for hostname forwarder")
	}
	o = config.Defaults()
	o.AllowQuery = []string{"10.0.0.0/33"}
	if _, err := NamedConf(o, &store.Data{}, config.NewPaths("/data")); err == nil {
		t.Fatal("expected error for bad CIDR")
	}
}
