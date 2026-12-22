package forwarder

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// Bootstrap resolves upstream hostnames through plain DNS servers given by
// IP. It never uses the system resolver, which may point back at named and
// so at the relay itself.
type Bootstrap struct {
	Servers []string // host:port
	Timeout time.Duration

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	addrs   []netip.Addr
	expires time.Time
}

const (
	minBootstrapTTL = 5 * time.Minute
	maxBootstrapTTL = 24 * time.Hour
)

// NewBootstrap takes server IPs, optionally with ports.
func NewBootstrap(servers []string) (*Bootstrap, error) {
	b := &Bootstrap{Timeout: 3 * time.Second, cache: map[string]cached{}}
	for _, s := range servers {
		f, err := parsePlain(s)
		if err != nil {
			return nil, fmt.Errorf("bootstrap_dns: %w", err)
		}
		b.Servers = append(b.Servers, f.HostPort())
	}
	return b, nil
}

// Lookup returns the addresses for host, IPv4 first. IP literals are
// returned as is. On failure a stale cached answer is used if available.
func (b *Bootstrap) Lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	b.mu.Lock()
	c, ok := b.cache[host]
	b.mu.Unlock()
	if ok && time.Now().Before(c.expires) {
		return c.addrs, nil
	}
	addrs, ttl, err := b.query(ctx, host)
	if err != nil {
		if ok {
			return c.addrs, nil
		}
		return nil, err
	}
	ttl = min(max(ttl, minBootstrapTTL), maxBootstrapTTL)
	b.mu.Lock()
	b.cache[host] = cached{addrs: addrs, expires: time.Now().Add(ttl)}
	b.mu.Unlock()
	return addrs, nil
}

func (b *Bootstrap) query(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
	if len(b.Servers) == 0 {
		return nil, 0, fmt.Errorf("resolve %s: no bootstrap DNS servers configured", host)
	}
	var lastErr error
	for _, server := range b.Servers {
		var addrs []netip.Addr
		ttl := maxBootstrapTTL
		for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
			m := new(dns.Msg)
			m.SetQuestion(dns.Fqdn(host), qtype)
			c := &dns.Client{Timeout: b.Timeout}
			resp, _, err := c.ExchangeContext(ctx, m, server)
			if err == nil && resp.Truncated {
				c.Net = "tcp"
				resp, _, err = c.ExchangeContext(ctx, m, server)
			}
			if err != nil {
				lastErr = err
				continue
			}
			for _, rr := range resp.Answer {
				var ip net.IP
				switch v := rr.(type) {
				case *dns.A:
					ip = v.A
				case *dns.AAAA:
					ip = v.AAAA
				default:
					continue
				}
				if a, ok := netip.AddrFromSlice(ip); ok {
					addrs = append(addrs, a.Unmap())
					ttl = min(ttl, time.Duration(rr.Header().Ttl)*time.Second)
				}
			}
		}
		if len(addrs) > 0 {
			return addrs, ttl, nil
		}
		if lastErr == nil {
			lastErr = errors.New("no addresses found")
		}
	}
	return nil, 0, fmt.Errorf("resolve %s: %w", host, lastErr)
}

// dial connects to the first reachable address of host.
func (b *Bootstrap) dial(ctx context.Context, network, host string, port int) (net.Conn, error) {
	addrs, err := b.Lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	var d net.Dialer
	var lastErr error
	for _, a := range addrs {
		conn, err := d.DialContext(ctx, network, netip.AddrPortFrom(a, uint16(port)).String())
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}
