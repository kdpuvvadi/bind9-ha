// Package upstream checks the health and latency of forwarders.
package upstream

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// Result is the outcome of probing one forwarder.
type Result struct {
	Server    string    `json:"server"`
	Up        bool      `json:"up"`
	LatencyMS float64   `json:"latency_ms"`
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// Probe sends a recursive query for the root NS set and measures the
// round trip. Any well-formed answer except SERVFAIL/REFUSED counts as up.
func Probe(ctx context.Context, server string, timeout time.Duration) Result {
	addr := server
	if _, _, err := net.SplitHostPort(server); err != nil {
		addr = net.JoinHostPort(server, "53")
	}
	res := Result{Server: server, CheckedAt: time.Now()}
	m := new(dns.Msg)
	m.SetQuestion(".", dns.TypeNS)
	m.RecursionDesired = true
	c := &dns.Client{Timeout: timeout}
	resp, rtt, err := c.ExchangeContext(ctx, m, addr)
	switch {
	case err != nil:
		res.Error = err.Error()
	case resp.Rcode == dns.RcodeServerFailure || resp.Rcode == dns.RcodeRefused:
		res.Error = fmt.Sprintf("answered %s", dns.RcodeToString[resp.Rcode])
	default:
		res.Up = true
		res.LatencyMS = float64(rtt.Microseconds()) / 1000
	}
	return res
}

// ProbeAll probes every server concurrently, preserving order.
func ProbeAll(ctx context.Context, servers []string, timeout time.Duration) []Result {
	out := make([]Result, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Add(1)
		go func(i int, s string) {
			defer wg.Done()
			out[i] = Probe(ctx, s, timeout)
		}(i, s)
	}
	wg.Wait()
	return out
}
