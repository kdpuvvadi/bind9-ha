package override

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Resolver looks up a hostname's current upstream answer.
type Resolver interface {
	Resolve(ctx context.Context, host string) (Answer, error)
}

// DNSResolver queries a recursive server (named on localhost, which the
// policy zone passes through) for A and AAAA records.
type DNSResolver struct {
	Server  string
	Timeout time.Duration
}

// Resolve queries A and AAAA, follows the CNAME chain in each answer and
// returns the address records re-owned by host. MinTTL is the lowest TTL
// across every record in the chain, since that bounds how long the
// upstream answer stays valid.
func (r *DNSResolver) Resolve(ctx context.Context, host string) (Answer, error) {
	host = dns.Fqdn(strings.ToLower(host))
	timeout := r.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	ans := Answer{MinTTL: math.MaxUint32}
	nx := 0
	for _, qt := range []uint16{dns.TypeA, dns.TypeAAAA} {
		m := new(dns.Msg)
		m.SetQuestion(host, qt)
		m.RecursionDesired = true
		m.SetEdns0(1232, false)
		c := &dns.Client{Timeout: timeout}
		resp, _, err := c.ExchangeContext(ctx, m, r.Server)
		if err == nil && resp.Truncated {
			c.Net = "tcp"
			resp, _, err = c.ExchangeContext(ctx, m, r.Server)
		}
		if err != nil {
			return Answer{}, err
		}
		switch resp.Rcode {
		case dns.RcodeSuccess:
		case dns.RcodeNameError:
			nx++
			continue
		default:
			return Answer{}, fmt.Errorf("upstream returned %s", dns.RcodeToString[resp.Rcode])
		}
		for _, rr := range resp.Answer {
			if rr.Header().Ttl < ans.MinTTL {
				ans.MinTTL = rr.Header().Ttl
			}
			if rr.Header().Rrtype != qt {
				continue
			}
			c := dns.Copy(rr)
			c.Header().Name = host
			ans.Records = append(ans.Records, c)
		}
	}
	ans.NXDomain = nx == 2
	if len(ans.Records) == 0 {
		ans.MinTTL = 0
	}
	return ans, nil
}
