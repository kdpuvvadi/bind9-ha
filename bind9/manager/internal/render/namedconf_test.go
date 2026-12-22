package render

import (
	"os"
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
		"querylog no;",
		"dnstap { client response; forwarder query; resolver query; };",
		`dnstap-output unix "/data/bind/log/dnstap.sock";`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	d.QueryLog = store.QueryLogSettings{Enabled: false, RetentionDays: 7}
	out, _ = NamedConf(o, d, config.NewPaths("/data"))
	if strings.Contains(out, "dnstap-output") {
		t.Errorf("dnstap rendered with the query log off:\n%s", out)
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

func TestNamedConfEncrypted(t *testing.T) {
	o := config.Defaults()
	o.DoT, o.DoH, o.DoQ = true, true, true
	o.AllowRecursion = []string{"10.0.0.0/8"}
	p := config.NewPaths(t.TempDir())

	out, err := NamedConf(o, &store.Data{}, p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "tls app-tls") {
		t.Fatal("TLS listeners must be skipped until the certificate is copied")
	}
	if !strings.Contains(out, `acl "recursion_clients" { 10.0.0.0/8; 127.0.0.2; };`) {
		t.Errorf("DoQ relay missing from recursion ACL:\n%s", out)
	}

	if err := os.MkdirAll(p.TLS, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{p.TLSCert(), p.TLSKey()} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err = NamedConf(o, &store.Data{}, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"tls app-tls {",
		`cert-file "` + slash(p.TLSCert()) + `";`,
		`endpoints { "/dns-query"; };`,
		"listen-on port 853 tls app-tls { any; };",
		"listen-on port 443 tls app-tls http app-http { any; };",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestNamedConfDNSSECYesUsesBuiltInKey(t *testing.T) {
	o := config.Defaults()
	o.DNSSECValidation = "yes"
	out, err := NamedConf(o, &store.Data{}, config.NewPaths("/data"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "dnssec-validation auto;") {
		t.Fatalf("want dnssec-validation auto:\n%s", out)
	}
}

func TestNamedConfDoHProxyAllowsRelay(t *testing.T) {
	o := config.Defaults()
	o.DoHProxy = true
	o.AllowQuery = []string{"192.168.0.0/16"}
	out, err := NamedConf(o, &store.Data{}, config.NewPaths(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `acl "query_clients" { 192.168.0.0/16; 127.0.0.2; };`) {
		t.Errorf("relay address missing from query ACL:\n%s", out)
	}
	if strings.Contains(out, "tls app-tls") || strings.Contains(out, "port 443") {
		t.Errorf("the reverse-proxy listener needs no TLS or port 443 in named:\n%s", out)
	}
}

func TestNamedConfEncryptedUpstreams(t *testing.T) {
	o := config.Defaults()
	o.Forwarders = []string{"192.168.1.1:5353", "https://cloudflare-dns.com/dns-query", "tls://9.9.9.9#dns.quad9.net", "8.8.8.8"}
	out, err := NamedConf(o, &store.Data{}, config.NewPaths("/data"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "forwarders { 192.168.1.1 port 5353; 8.8.8.8; 127.0.0.1 port 5300; };") {
		t.Fatalf("forwarders not rendered as expected:\n%s", out)
	}

	o.Forwarders = []string{"quic://dns.adguard-dns.com"}
	out, _ = NamedConf(o, &store.Data{}, config.NewPaths("/data"))
	if !strings.Contains(out, "forwarders { 127.0.0.1 port 5300; };") {
		t.Fatalf("encrypted-only forwarders should use just the relay:\n%s", out)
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
