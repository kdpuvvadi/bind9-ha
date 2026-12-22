// Package forwarder parses upstream DNS server addresses and talks to them
// over plain DNS, DNS over TLS, DNS over HTTPS or DNS over QUIC.
//
// named only forwards over plain DNS here, so encrypted upstreams go through
// a local relay (Proxy) that named uses as a forwarder.
package forwarder

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Proto is the transport used to reach an upstream.
type Proto string

const (
	Plain Proto = "dns"
	TLS   Proto = "tls"
	HTTPS Proto = "https"
	QUIC  Proto = "quic"
)

// Forwarder is one parsed upstream.
type Forwarder struct {
	Raw   string
	Proto Proto
	// Host is an IP address or, for encrypted upstreams, a hostname.
	Host string
	Port int
	// Name is the TLS server name checked against the certificate.
	Name string
	// Path is the DNS-over-HTTPS endpoint, such as /dns-query.
	Path string
}

var defaultPorts = map[Proto]int{Plain: 53, TLS: 853, HTTPS: 443, QUIC: 853}

// Parse accepts:
//
//	1.1.1.1, 1.1.1.1:5353, 2606:4700::1111, [2606:4700::1111]:53
//	tls://dns.quad9.net, tls://9.9.9.9#dns.quad9.net, tls://host:853
//	https://cloudflare-dns.com/dns-query
//	quic://dns.adguard-dns.com
//
// "#name" sets the certificate name when connecting by IP; without it an IP
// must be listed in the certificate.
func Parse(s string) (Forwarder, error) {
	s = strings.TrimSpace(s)
	f := Forwarder{Raw: s}
	scheme, rest, found := strings.Cut(s, "://")
	if !found {
		return parsePlain(s)
	}
	switch strings.ToLower(scheme) {
	case "dns", "udp":
		p, err := parsePlain(rest)
		p.Raw = s
		return p, err
	case "tls":
		f.Proto = TLS
	case "https":
		f.Proto = HTTPS
	case "quic":
		f.Proto = QUIC
	default:
		return f, fmt.Errorf("%q: unknown scheme %q (use tls://, https:// or quic://)", s, scheme)
	}

	rest, name, _ := strings.Cut(rest, "#")
	u, err := url.Parse(string(f.Proto) + "://" + rest)
	if err != nil || u.Hostname() == "" {
		return f, fmt.Errorf("%q: not a valid address", s)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return f, fmt.Errorf("%q: not a valid address", s)
	}
	f.Host = u.Hostname()
	f.Port = defaultPorts[f.Proto]
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return f, fmt.Errorf("%q: invalid port", s)
		}
		f.Port = n
	}
	switch f.Proto {
	case HTTPS:
		f.Path = u.EscapedPath()
		if f.Path == "" || f.Path == "/" {
			f.Path = "/dns-query"
		}
	default:
		if u.Path != "" && u.Path != "/" {
			return f, fmt.Errorf("%q: %s:// addresses take no path", s, f.Proto)
		}
	}
	f.Name = strings.TrimSpace(name)
	_, isIP := f.Addr()
	switch {
	case f.Name == "":
		// An IP is checked against the certificate's IP addresses.
		f.Name = f.Host
	case !validHostname(f.Name):
		return f, fmt.Errorf("%q: %q is not a valid certificate name", s, f.Name)
	}
	if !isIP && !validHostname(f.Host) {
		return f, fmt.Errorf("%q: %q is not a valid hostname", s, f.Host)
	}
	return f, nil
}

func parsePlain(s string) (Forwarder, error) {
	f := Forwarder{Raw: s, Proto: Plain, Port: 53}
	host := s
	if h, p, err := net.SplitHostPort(s); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return f, fmt.Errorf("%q: invalid port", s)
		}
		host, f.Port = h, n
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return f, fmt.Errorf("%q is not an IP address; plain DNS servers need an IP, or use tls://, https:// or quic:// with a hostname", s)
	}
	f.Host = a.Unmap().String()
	return f, nil
}

func validHostname(h string) bool {
	if h == "" || len(h) > 253 || !strings.Contains(h, ".") {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(h, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// Addr returns Host as an IP address, if it is one.
func (f Forwarder) Addr() (netip.Addr, bool) {
	a, err := netip.ParseAddr(f.Host)
	return a, err == nil
}

// Encrypted reports whether the upstream needs the relay.
func (f Forwarder) Encrypted() bool { return f.Proto != Plain }

// HostPort is Host and Port joined for dialing.
func (f Forwarder) HostPort() string { return net.JoinHostPort(f.Host, strconv.Itoa(f.Port)) }

// URL is the DNS-over-HTTPS URL.
func (f Forwarder) URL() string {
	host := f.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if f.Port != 443 {
		host += ":" + strconv.Itoa(f.Port)
	}
	return "https://" + host + f.Path
}

// ParseAll parses every non-empty entry.
func ParseAll(list []string) ([]Forwarder, error) {
	var out []Forwarder
	for _, s := range list {
		if strings.TrimSpace(s) == "" {
			continue
		}
		f, err := Parse(s)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}
