package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAcceptsStringIntegers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "options.json")
	body := `{"forwarders":["8.8.8.8"],"reverse_v4_prefix":"16","reverse_v6_prefix":48,"sensor_mode":"rest"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if o.ReverseV4Prefix != 16 || o.ReverseV6Prefix != 48 || o.PublishInterval != 30 {
		t.Fatalf("ints: %+v", o)
	}
	if o.SensorMode != "rest" || len(o.Forwarders) != 1 || !o.AutoPTR {
		t.Fatalf("other fields: %+v", o)
	}
}

func TestValidateUpstreams(t *testing.T) {
	o := Defaults()
	o.Forwarders = []string{"1.1.1.1", "https://cloudflare-dns.com/dns-query", "tls://9.9.9.9#dns.quad9.net"}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	plain, encrypted := o.Upstreams()
	if len(plain) != 1 || len(encrypted) != 2 {
		t.Fatalf("plain %v, encrypted %v", plain, encrypted)
	}

	o.BootstrapDNS = nil
	if err := o.Validate(); err == nil {
		t.Fatal("a DoH hostname needs bootstrap servers")
	}
	o.Forwarders = []string{"tls://9.9.9.9#dns.quad9.net"}
	if err := o.Validate(); err != nil {
		t.Fatalf("an IP upstream needs no bootstrap: %v", err)
	}

	o = Defaults()
	o.BootstrapDNS = []string{"dns.google"}
	if err := o.Validate(); err == nil {
		t.Fatal("bootstrap servers must be IPs")
	}
	o = Defaults()
	o.Forwarders = []string{"dns.google"}
	if err := o.Validate(); err == nil {
		t.Fatal("plain hostname forwarders are not allowed")
	}
}

func TestLoadRejectsNonNumeric(t *testing.T) {
	path := filepath.Join(t.TempDir(), "options.json")
	if err := os.WriteFile(path, []byte(`{"reverse_v4_prefix":"abc"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error")
	}
}
