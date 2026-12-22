// Package upstream checks the health and latency of forwarders.
package upstream

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/miekg/dns"

	"bind9-manager/internal/forwarder"
)

// Result is the outcome of probing one forwarder.
type Result struct {
	Server    string    `json:"server"`
	Protocol  string    `json:"protocol"`
	Up        bool      `json:"up"`
	LatencyMS float64   `json:"latency_ms"`
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// Prober checks each forwarder over its own transport, reusing connections
// between rounds like the relay does.
type Prober struct {
	forwarders []forwarder.Forwarder
	clients    []forwarder.Client
}

// NewProber builds clients for the given forwarders.
func NewProber(list []forwarder.Forwarder, o forwarder.Options) *Prober {
	p := &Prober{forwarders: list}
	for _, f := range list {
		p.clients = append(p.clients, forwarder.NewClient(f, o))
	}
	return p
}

// Len is the number of forwarders.
func (p *Prober) Len() int {
	if p == nil {
		return 0
	}
	return len(p.forwarders)
}

// ProbeAll probes every forwarder concurrently, preserving order.
func (p *Prober) ProbeAll(ctx context.Context, timeout time.Duration) []Result {
	if p == nil {
		return nil
	}
	out := make([]Result, len(p.clients))
	var wg sync.WaitGroup
	for i := range p.clients {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out[i] = probe(ctx, p.clients[i], p.forwarders[i], timeout)
		}(i)
	}
	wg.Wait()
	return out
}

// Close releases upstream connections.
func (p *Prober) Close() {
	if p == nil {
		return
	}
	for _, c := range p.clients {
		c.Close()
	}
}

// probe sends a recursive query for the root NS set and measures the round
// trip. Any well-formed answer except SERVFAIL/REFUSED counts as up.
func probe(ctx context.Context, c forwarder.Client, f forwarder.Forwarder, timeout time.Duration) Result {
	res := Result{Server: f.Raw, Protocol: string(f.Proto), CheckedAt: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	m := new(dns.Msg)
	m.SetQuestion(".", dns.TypeNS)
	m.RecursionDesired = true
	start := time.Now()
	resp, err := c.Exchange(ctx, m)
	switch {
	case err != nil:
		res.Error = err.Error()
	case resp.Rcode == dns.RcodeServerFailure || resp.Rcode == dns.RcodeRefused:
		res.Error = fmt.Sprintf("answered %s", dns.RcodeToString[resp.Rcode])
	default:
		res.Up = true
		res.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
	}
	return res
}
