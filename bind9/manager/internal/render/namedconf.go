package render

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"bind9-manager/internal/config"
	"bind9-manager/internal/forwarder"
	"bind9-manager/internal/store"
)

var aclKeywords = map[string]bool{"any": true, "none": true, "localhost": true, "localnets": true}

type confZone struct {
	Name string
	File string
}

type confData struct {
	RNDCKey        string
	ManagerKey     string
	RPZZone        string
	RPZFile        string
	Directory      string
	DumpFile       string
	AllowQuery     []string
	AllowRecursion []string
	Forwarders     []string
	ForwardOnly    bool
	DNSSEC         string
	Cache          store.CacheSettings
	QueryLog       bool
	DnstapSocket   string
	Zones          []confZone
	TLSCert        string
	TLSKey         string
	DoT            bool
	DoH            bool
}

// DoQRelay is the loopback address the manager's DNS-over-QUIC listener
// uses to forward queries. It is not 127.0.0.1, so TTL overrides apply.
const DoQRelay = "127.0.0.2"

// UpstreamRelayAddr and UpstreamRelayPort are where the manager relays
// queries to DoT, DoH and DoQ upstreams. named lists it as a forwarder.
const (
	UpstreamRelayAddr = "127.0.0.1"
	UpstreamRelayPort = 5300
)

// DoHSupported reports whether named can serve DNS over HTTPS.
var DoHSupported = func() bool { return true }

var confTmpl = template.Must(template.New("named.conf").Parse(`// Managed by bind9-manager. Manual edits are overwritten.
include "{{.RNDCKey}}";
include "{{.ManagerKey}}";

controls {
	inet 127.0.0.1 port 953 allow { 127.0.0.1; } keys { "rndc-key"; };
};

statistics-channels {
	inet 127.0.0.1 port 8053 allow { 127.0.0.1; };
};

// named runs with -f (not -g, which ignores this block). Log messages go to
// stderr for the app log; queries reach the manager through dnstap.
logging {
	channel app_log { stderr; severity info; };
	category default { app_log; };
	category lame-servers { null; };
};

acl "query_clients" { {{range .AllowQuery}}{{.}}; {{end}}};
acl "recursion_clients" { {{range .AllowRecursion}}{{.}}; {{end}}};
{{if or .DoT .DoH}}
// Certificate copied from Home Assistant's /ssl folder.
tls app-tls {
	cert-file "{{.TLSCert}}";
	key-file "{{.TLSKey}}";
};
{{- end}}
{{- if .DoH}}

http app-http {
	endpoints { "/dns-query"; };
};
{{- end}}

options {
	directory "{{.Directory}}";
	dump-file "{{.DumpFile}}";
	listen-on { any; };
	listen-on-v6 { any; };
{{- if .DoT}}
	listen-on port 853 tls app-tls { any; };
	listen-on-v6 port 853 tls app-tls { any; };
{{- end}}
{{- if .DoH}}
	listen-on port 443 tls app-tls http app-http { any; };
	listen-on-v6 port 443 tls app-tls http app-http { any; };
{{- end}}
	allow-query { query_clients; };
	recursion yes;
	allow-recursion { recursion_clients; };
	allow-query-cache { recursion_clients; };
	allow-transfer { none; };
	dnssec-validation {{.DNSSEC}};
{{- if .Forwarders}}
	forwarders { {{range .Forwarders}}{{.}}; {{end}}};
	forward {{if .ForwardOnly}}only{{else}}first{{end}};
{{- end}}
	min-cache-ttl {{.Cache.MinCacheTTL}};
	max-cache-ttl {{.Cache.MaxCacheTTL}};
	min-ncache-ttl {{.Cache.MinNCacheTTL}};
	max-ncache-ttl {{.Cache.MaxNCacheTTL}};
	max-cache-size {{.Cache.MaxCacheSize}};
{{- if .Cache.ServeStale}}
	stale-cache-enable yes;
	stale-answer-enable yes;
	max-stale-ttl {{.Cache.MaxStaleTTL}};
{{- else}}
	stale-cache-enable no;
	stale-answer-enable no;
{{- end}}
	response-policy { zone "{{.RPZZone}}"; } break-dnssec yes;
	querylog no;
{{- if .QueryLog}}
	// Client responses for the query log, and upstream queries to tell
	// cached answers from forwarded or recursive ones.
	dnstap { client response; forwarder query; resolver query; };
	dnstap-output unix "{{.DnstapSocket}}";
	dnstap-identity none;
	dnstap-version none;
{{- end}}
	version none;
	hostname none;
	server-id none;
};

// Per-hostname TTL overrides, maintained by bind9-manager via TSIG-signed
// dynamic updates. Queries from localhost bypass it (rpz-client-ip passthru).
zone "{{.RPZZone}}" {
	type primary;
	file "{{.RPZFile}}";
	allow-update { key "manager-key"; };
	allow-transfer { key "manager-key"; };
	allow-query { localhost; };
	notify no;
};
{{range .Zones}}
zone "{{.Name}}" {
	type primary;
	file "{{.File}}";
	allow-update { none; };
};
{{end}}`))

// NamedConf renders named.conf for the given options and zones.
func NamedConf(o config.Options, d *store.Data, p config.Paths) (string, error) {
	query, err := aclList(o.AllowQuery, "allow_query")
	if err != nil {
		return "", err
	}
	recursion, err := aclList(o.AllowRecursion, "allow_recursion")
	if err != nil {
		return "", err
	}
	fwds, err := forwarder.ParseAll(o.Forwarders)
	if err != nil {
		return "", fmt.Errorf("forwarders: %w", err)
	}
	var forwarders []string
	relay := false
	for _, f := range fwds {
		switch {
		case f.Encrypted():
			relay = true
		case f.Port != 53:
			forwarders = append(forwarders, fmt.Sprintf("%s port %d", f.Host, f.Port))
		default:
			forwarders = append(forwarders, f.Host)
		}
	}
	if relay {
		forwarders = append(forwarders, fmt.Sprintf("%s port %d", UpstreamRelayAddr, UpstreamRelayPort))
	}
	// BIND 9.20 rejects "yes" without a trust-anchors block; "auto"
	// validates the same way using the built-in root key.
	dnssec := o.DNSSECValidation
	if dnssec == "" || dnssec == "yes" {
		dnssec = "auto"
	}
	cd := confData{
		RNDCKey:        slash(p.RNDCKey()),
		ManagerKey:     slash(p.ManagerKey()),
		RPZZone:        RPZZone,
		RPZFile:        slash(p.RPZFile()),
		Directory:      slash(p.Cache),
		DumpFile:       slash(p.CacheDump()),
		AllowQuery:     query,
		AllowRecursion: recursion,
		Forwarders:     forwarders,
		ForwardOnly:    o.ForwardOnly,
		DNSSEC:         dnssec,
		Cache:          d.Cache,
		DnstapSocket:   slash(p.DnstapSocket()),
		TLSCert:        slash(p.TLSCert()),
		TLSKey:         slash(p.TLSKey()),
	}
	if (o.DoT || o.DoH) && fileExists(p.TLSCert()) && fileExists(p.TLSKey()) {
		cd.DoT, cd.DoH = o.DoT, o.DoH && DoHSupported()
	}
	if o.Relayed() {
		// The QUIC and reverse-proxy DoH listeners enforce the ACLs themselves.
		cd.AllowQuery = append(cd.AllowQuery, DoQRelay)
		cd.AllowRecursion = append(cd.AllowRecursion, DoQRelay)
	}
	ql := d.QueryLog
	if ql == (store.QueryLogSettings{}) {
		ql = store.DefaultQueryLogSettings()
	}
	cd.QueryLog = ql.Enabled
	if cd.Cache == (store.CacheSettings{}) {
		cd.Cache = store.DefaultCacheSettings()
	}
	if err := ValidateCache(cd.Cache); err != nil {
		return "", err
	}
	for _, z := range d.Zones {
		cd.Zones = append(cd.Zones, confZone{Name: z.Name, File: slash(p.ZoneFile(z.Name))})
	}
	var b strings.Builder
	if err := confTmpl.Execute(&b, cd); err != nil {
		return "", err
	}
	return b.String(), nil
}

func aclList(in []string, field string) ([]string, error) {
	var out []string
	for _, e := range in {
		e = strings.TrimSpace(e)
		switch {
		case e == "":
			continue
		case aclKeywords[e]:
			out = append(out, e)
		case strings.Contains(e, "/"):
			pfx, err := netip.ParsePrefix(e)
			if err != nil {
				return nil, fmt.Errorf("%s: %q is not a valid CIDR", field, e)
			}
			out = append(out, pfx.Masked().String())
		default:
			a, err := netip.ParseAddr(e)
			if err != nil {
				return nil, fmt.Errorf("%s: %q is not a valid address", field, e)
			}
			out = append(out, a.String())
		}
	}
	if len(out) == 0 {
		out = []string{"none"}
	}
	return out, nil
}

func slash(p string) string { return filepath.ToSlash(p) }

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
