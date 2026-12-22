// Package config loads the app options written by the Supervisor and the
// filesystem layout used by the manager and named.
package config

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"bind9-manager/internal/forwarder"
)

// Options mirrors the schema in bind9/config.yaml.
type Options struct {
	Forwarders       []string `json:"forwarders"`
	ForwardOnly      bool     `json:"forward_only"`
	BootstrapDNS     []string `json:"bootstrap_dns"`
	AllowRecursion   []string `json:"allow_recursion"`
	AllowQuery       []string `json:"allow_query"`
	DNSSECValidation string   `json:"dnssec_validation"`
	AutoPTR          bool     `json:"auto_ptr"`
	AutoReverseZones bool     `json:"auto_reverse_zones"`
	ReverseV4Prefix  int      `json:"reverse_v4_prefix"`
	ReverseV6Prefix  int      `json:"reverse_v6_prefix"`
	SensorMode       string   `json:"sensor_mode"`
	PublishInterval  int      `json:"publish_interval"`
	LogLevel         string   `json:"log_level"`
	DoT              bool     `json:"dot"`
	DoH              bool     `json:"doh"`
	DoQ              bool     `json:"doq"`
	DoHProxy         bool     `json:"doh_proxy"`
	TrustedProxies   []string `json:"trusted_proxies"`
	CertFile         string   `json:"certfile"`
	KeyFile          string   `json:"keyfile"`
}

// Encrypted reports whether any encrypted DNS listener is requested. The
// reverse-proxy DoH listener is not one: the proxy does the encryption.
func (o Options) Encrypted() bool { return o.DoT || o.DoH || o.DoQ }

// Relayed reports whether a manager listener forwards queries to named
// from render.DoQRelay.
func (o Options) Relayed() bool { return o.DoQ || o.DoHProxy }

// UnmarshalJSON accepts integer options as numbers or numeric strings: the
// Supervisor stores list(8|16|24) selections as strings.
func (o *Options) UnmarshalJSON(b []byte) error {
	type plain Options
	aux := struct {
		*plain
		ReverseV4Prefix json.Number `json:"reverse_v4_prefix"`
		ReverseV6Prefix json.Number `json:"reverse_v6_prefix"`
		PublishInterval json.Number `json:"publish_interval"`
	}{plain: (*plain)(o)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		num  json.Number
		dst  *int
	}{
		{"reverse_v4_prefix", aux.ReverseV4Prefix, &o.ReverseV4Prefix},
		{"reverse_v6_prefix", aux.ReverseV6Prefix, &o.ReverseV6Prefix},
		{"publish_interval", aux.PublishInterval, &o.PublishInterval},
	} {
		if f.num == "" {
			continue
		}
		n, err := strconv.Atoi(f.num.String())
		if err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		*f.dst = n
	}
	return nil
}

// Defaults returns the same defaults as config.yaml, used when options.json
// is missing (local development).
func Defaults() Options {
	return Options{
		Forwarders:       []string{"1.1.1.1", "9.9.9.9"},
		BootstrapDNS:     []string{"1.1.1.1", "9.9.9.9"},
		AllowRecursion:   []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"},
		AllowQuery:       []string{"any"},
		DNSSECValidation: "auto",
		AutoPTR:          true,
		AutoReverseZones: true,
		ReverseV4Prefix:  24,
		ReverseV6Prefix:  64,
		SensorMode:       "auto",
		PublishInterval:  30,
		LogLevel:         "info",
		TrustedProxies:   []string{DefaultTrustedProxies},
		CertFile:         "fullchain.pem",
		KeyFile:          "privkey.pem",
	}
}

// DefaultTrustedProxies is Home Assistant's internal app network, where the
// NGINX and Nginx Proxy Manager apps run.
const DefaultTrustedProxies = "172.30.32.0/23"

// DoHProxyPort is the container port of the plain-HTTP DoH listener.
const DoHProxyPort = 8080

// Load reads options from path, falling back to defaults if it does not exist.
func Load(path string) (Options, error) {
	o := Defaults()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return o, fmt.Errorf("parse %s: %w", path, err)
	}
	return o, o.Validate()
}

// Validate checks constraints the Supervisor schema cannot express.
func (o Options) Validate() error {
	switch o.ReverseV4Prefix {
	case 8, 16, 24:
	default:
		return fmt.Errorf("reverse_v4_prefix must be 8, 16 or 24")
	}
	if o.ReverseV6Prefix < 4 || o.ReverseV6Prefix > 124 || o.ReverseV6Prefix%4 != 0 {
		return fmt.Errorf("reverse_v6_prefix must be a multiple of 4 between 4 and 124")
	}
	if !oneOf(o.DNSSECValidation, "auto", "yes", "no") {
		return fmt.Errorf("dnssec_validation must be auto, yes or no")
	}
	if !oneOf(o.SensorMode, "auto", "mqtt", "rest", "off") {
		return fmt.Errorf("sensor_mode must be auto, mqtt, rest or off")
	}
	if !oneOf(o.LogLevel, "debug", "info", "warning", "error") {
		return fmt.Errorf("log_level must be debug, info, warning or error")
	}
	if o.PublishInterval < 10 || o.PublishInterval > 3600 {
		return fmt.Errorf("publish_interval must be between 10 and 3600 seconds")
	}
	fwds, err := forwarder.ParseAll(o.Forwarders)
	if err != nil {
		return fmt.Errorf("forwarders: %w", err)
	}
	if _, err := forwarder.NewBootstrap(nonEmpty(o.BootstrapDNS)); err != nil {
		return err
	}
	for _, f := range fwds {
		if _, isIP := f.Addr(); f.Encrypted() && !isIP && len(nonEmpty(o.BootstrapDNS)) == 0 {
			return fmt.Errorf("bootstrap_dns: needed to look up %s", f.Host)
		}
	}
	for _, p := range o.TrustedProxies {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, err := netip.ParsePrefix(p); err != nil {
			if _, err := netip.ParseAddr(p); err != nil {
				return fmt.Errorf("trusted_proxies: %q is not an IP address or CIDR", p)
			}
		}
	}
	if o.CertFile == "" || o.KeyFile == "" {
		return fmt.Errorf("certfile and keyfile are required")
	}
	for _, f := range []string{o.CertFile, o.KeyFile} {
		if strings.Contains(f, "..") || filepath.IsAbs(f) {
			return fmt.Errorf("certfile and keyfile must be names inside /ssl")
		}
	}
	return nil
}

func nonEmpty(list []string) []string {
	var out []string
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Upstreams splits the forwarders into those named queries directly and
// the encrypted ones that go through the relay. Validate has already
// checked them.
func (o Options) Upstreams() (plain, encrypted []forwarder.Forwarder) {
	all, _ := forwarder.ParseAll(o.Forwarders)
	for _, f := range all {
		if f.Encrypted() {
			encrypted = append(encrypted, f)
		} else {
			plain = append(plain, f)
		}
	}
	return plain, encrypted
}

// Bootstrap returns the resolver for encrypted upstream hostnames.
func (o Options) Bootstrap() *forwarder.Bootstrap {
	b, err := forwarder.NewBootstrap(nonEmpty(o.BootstrapDNS))
	if err != nil {
		b, _ = forwarder.NewBootstrap(nil)
	}
	return b
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// Paths is the on-disk layout under the app's /data volume.
type Paths struct {
	Data    string
	Options string
	Store   string
	Bind    string
	Conf    string
	Zones   string
	Keys    string
	Dynamic string
	Cache   string
	Log     string
	// QueryLog holds the manager's daily query log files.
	QueryLog string
	// SSL is Home Assistant's certificate folder (read-only).
	SSL string
	// TLS holds copies of the certificate that the named user can read.
	TLS string
}

// SSLCert and SSLKey are the configured files in Home Assistant's /ssl.
func (p Paths) SSLCert(o Options) string { return filepath.Join(p.SSL, o.CertFile) }
func (p Paths) SSLKey(o Options) string  { return filepath.Join(p.SSL, o.KeyFile) }

// TLSCert and TLSKey are the copies named can read.
func (p Paths) TLSCert() string { return filepath.Join(p.TLS, "cert.pem") }
func (p Paths) TLSKey() string  { return filepath.Join(p.TLS, "key.pem") }

// NewPaths builds the layout rooted at dataDir. BIND9_DATA overrides the
// root for local development.
func NewPaths(dataDir string) Paths {
	if env := os.Getenv("BIND9_DATA"); env != "" {
		dataDir = env
	}
	bind := filepath.Join(dataDir, "bind")
	ssl := "/ssl"
	if env := os.Getenv("BIND9_SSL"); env != "" {
		ssl = env
	}
	return Paths{
		Data:     dataDir,
		Options:  filepath.Join(dataDir, "options.json"),
		Store:    filepath.Join(dataDir, "store.json"),
		Bind:     bind,
		Conf:     filepath.Join(bind, "named.conf"),
		Zones:    filepath.Join(bind, "zones"),
		Keys:     filepath.Join(bind, "keys"),
		Dynamic:  filepath.Join(bind, "dynamic"),
		Cache:    filepath.Join(bind, "cache"),
		Log:      filepath.Join(bind, "log"),
		QueryLog: filepath.Join(dataDir, "querylog"),
		SSL:      ssl,
		TLS:      filepath.Join(bind, "tls"),
	}
}

// RNDCKey and ManagerKey are the TSIG key files included by named.conf.
func (p Paths) RNDCKey() string    { return filepath.Join(p.Keys, "rndc.key") }
func (p Paths) ManagerKey() string { return filepath.Join(p.Keys, "manager.key") }

// ZoneFile is the file backing a managed zone.
func (p Paths) ZoneFile(zone string) string {
	return filepath.Join(p.Zones, strings.TrimSuffix(zone, ".")+".zone")
}

// RPZFile backs the dynamic TTL override policy zone.
func (p Paths) RPZFile() string { return filepath.Join(p.Dynamic, "ttl-override.rpz.zone") }

// StatsFile keeps query counters across restarts.
func (p Paths) StatsFile() string { return filepath.Join(p.Data, "stats.json") }

// DnstapSocket is the unix socket the manager listens on for named's
// dnstap stream.
func (p Paths) DnstapSocket() string { return filepath.Join(p.Log, "dnstap.sock") }

// CacheDump is where `rndc dumpdb -cache` writes.
func (p Paths) CacheDump() string { return filepath.Join(p.Cache, "cache_dump.db") }

// MkdirAll creates every directory in the layout.
func (p Paths) MkdirAll() error {
	for _, d := range []string{p.Bind, p.Zones, p.Keys, p.Dynamic, p.Cache, p.Log, p.QueryLog, p.TLS} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}
