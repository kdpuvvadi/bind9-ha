// Package querytap builds query log entries from named's dnstap stream:
// each client response with its answers and timing, plus how named got the
// answer (cache, a local zone, a forwarder or recursion).
package querytap

import (
	"net/netip"
	"strings"
	"sync"
	"time"

	dnstap "github.com/dnstap/golang-dnstap"
	"github.com/miekg/dns"

	"bind9-manager/internal/querylog"
)

// keep is how long upstream queries, relay tags and encrypted-upstream
// answers are remembered for matching.
const keep = time.Minute

// Collector correlates dnstap messages into query log entries.
type Collector struct {
	Log func(querylog.Entry)
	// Relay is the address the manager's DoQ and reverse-proxy DoH
	// listeners use towards named; Tag supplies the real client for those.
	Relay netip.Addr
	// UpstreamRelay is the manager's relay for encrypted forwarders;
	// Answered supplies the upstream that actually answered.
	UpstreamRelay netip.AddrPort
	// Delay holds each response briefly, because named's threads can send
	// the upstream query for it slightly out of order.
	Delay time.Duration

	mu       sync.Mutex
	waiting  []waiting
	upstream map[string][]upQuery
	tags     map[tagKey]tag
	answered map[string]answer
}

type waiting struct {
	arrived       time.Time
	entry         querylog.Entry
	key           string
	qtime, rtime  time.Time
	authoritative bool
}

type upQuery struct {
	at        time.Time
	server    netip.AddrPort
	forwarder bool
}

type tagKey struct{ port, id uint16 }

type tag struct {
	client   netip.Addr
	protocol string
	at       time.Time
}

type answer struct {
	upstream string
	at       time.Time
}

func questionKey(name string, qtype uint16) string {
	return strings.ToLower(strings.TrimSuffix(name, ".")) + "|" + dns.TypeToString[qtype]
}

// Tag records that the relay query leaving from local port with this
// message ID came from client over protocol.
func (c *Collector) Tag(port, id uint16, client netip.Addr, protocol string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tags == nil {
		c.tags = map[tagKey]tag{}
	}
	c.tags[tagKey{port, id}] = tag{client: client, protocol: protocol, at: time.Now()}
}

// Answered records which encrypted upstream answered a question.
func (c *Collector) Answered(q dns.Question, upstream string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.answered == nil {
		c.answered = map[string]answer{}
	}
	c.answered[questionKey(q.Name, q.Qtype)] = answer{upstream: upstream, at: time.Now()}
}

// Handle processes one dnstap message.
func (c *Collector) Handle(m *dnstap.Message, now time.Time) {
	switch m.GetType() {
	case dnstap.Message_CLIENT_RESPONSE:
		c.clientResponse(m, now)
	case dnstap.Message_FORWARDER_QUERY, dnstap.Message_RESOLVER_QUERY:
		c.upstreamQuery(m)
	}
}

func msgTime(sec uint64, nsec uint32) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(int64(sec), int64(nsec)).UTC()
}

func addrOf(b []byte) netip.Addr {
	a, _ := netip.AddrFromSlice(b)
	return a.Unmap()
}

func (c *Collector) upstreamQuery(m *dnstap.Message) {
	q := new(dns.Msg)
	if err := q.Unpack(m.GetQueryMessage()); err != nil || len(q.Question) == 0 {
		return
	}
	at := msgTime(m.GetQueryTimeSec(), m.GetQueryTimeNsec())
	if at.IsZero() {
		at = time.Now().UTC()
	}
	key := questionKey(q.Question[0].Name, q.Question[0].Qtype)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.upstream == nil {
		c.upstream = map[string][]upQuery{}
	}
	c.upstream[key] = append(c.upstream[key], upQuery{
		at:        at,
		server:    netip.AddrPortFrom(addrOf(m.GetResponseAddress()), uint16(m.GetResponsePort())),
		forwarder: m.GetType() == dnstap.Message_FORWARDER_QUERY,
	})
}

var protocols = map[dnstap.SocketProtocol]string{
	dnstap.SocketProtocol_UDP: "udp",
	dnstap.SocketProtocol_TCP: "tcp",
	dnstap.SocketProtocol_DOT: "dot",
	dnstap.SocketProtocol_DOH: "doh",
}

func (c *Collector) clientResponse(m *dnstap.Message, now time.Time) {
	r := new(dns.Msg)
	if err := r.Unpack(m.GetResponseMessage()); err != nil || len(r.Question) == 0 {
		return
	}
	q := r.Question[0]
	qtime := msgTime(m.GetQueryTimeSec(), m.GetQueryTimeNsec())
	rtime := msgTime(m.GetResponseTimeSec(), m.GetResponseTimeNsec())
	if rtime.IsZero() {
		rtime = now.UTC()
	}
	e := querylog.Entry{
		Time:     rtime,
		Client:   addrOf(m.GetQueryAddress()).String(),
		Name:     strings.TrimSuffix(q.Name, "."),
		Type:     dns.TypeToString[q.Qtype],
		Protocol: protocols[m.GetSocketProtocol()],
		Rcode:    dns.RcodeToString[r.Rcode],
		Answers:  answers(r),
	}
	if !qtime.IsZero() {
		e.Time = qtime
		e.ElapsedUS = rtime.Sub(qtime).Microseconds()
	}
	e.Flags = flags(r, e.Protocol)
	if c.Relay.IsValid() && addrOf(m.GetQueryAddress()) == c.Relay {
		c.mu.Lock()
		k := tagKey{uint16(m.GetQueryPort()), r.Id}
		if t, ok := c.tags[k]; ok {
			e.Client, e.Protocol = t.client.String(), t.protocol
			delete(c.tags, k)
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.waiting = append(c.waiting, waiting{
		arrived: now, entry: e, key: questionKey(q.Name, q.Qtype),
		qtime: qtime, rtime: rtime, authoritative: r.Authoritative,
	})
	c.mu.Unlock()
}

func answers(r *dns.Msg) []querylog.Answer {
	var out []querylog.Answer
	for _, rr := range r.Answer {
		if len(out) == querylog.MaxAnswers {
			break
		}
		h := rr.Header()
		out = append(out, querylog.Answer{
			Type:  dns.TypeToString[h.Rrtype],
			Value: strings.TrimSpace(strings.TrimPrefix(rr.String(), h.String())),
			TTL:   h.Ttl,
		})
	}
	return out
}

// flags mirrors named's query log notation: + or - for recursion desired,
// then E (EDNS), D (DNSSEC OK), C (checking disabled) and T (TCP).
func flags(r *dns.Msg, protocol string) string {
	var b strings.Builder
	if r.RecursionDesired {
		b.WriteByte('+')
	} else {
		b.WriteByte('-')
	}
	if opt := r.IsEdns0(); opt != nil {
		b.WriteByte('E')
		if opt.Do() {
			b.WriteByte('D')
		}
	}
	if r.CheckingDisabled {
		b.WriteByte('C')
	}
	if protocol == "tcp" {
		b.WriteByte('T')
	}
	return b.String()
}

// Flush logs responses held for at least Delay and forgets stale state.
func (c *Collector) Flush(now time.Time) {
	c.mu.Lock()
	var ready []querylog.Entry
	rest := c.waiting[:0]
	for _, w := range c.waiting {
		if now.Sub(w.arrived) < c.Delay {
			rest = append(rest, w)
			continue
		}
		c.resolveSource(&w)
		ready = append(ready, w.entry)
	}
	clear(c.waiting[len(rest):])
	c.waiting = rest
	c.prune(now)
	c.mu.Unlock()
	if c.Log != nil {
		for _, e := range ready {
			c.Log(e)
		}
	}
}

func (c *Collector) resolveSource(w *waiting) {
	e := &w.entry
	if w.authoritative {
		e.Source = "local"
		return
	}
	from := w.qtime
	if from.IsZero() {
		from = w.rtime.Add(-30 * time.Second)
	}
	var match *upQuery
	for i, u := range c.upstream[w.key] {
		if !u.at.Before(from.Add(-2*time.Millisecond)) && !u.at.After(w.rtime.Add(2*time.Millisecond)) {
			match = &c.upstream[w.key][i]
		}
	}
	switch {
	case match != nil && match.forwarder:
		e.Source = "forwarder"
		e.Upstream = match.server.String()
		if match.server == c.UpstreamRelay {
			if a, ok := c.answered[w.key]; ok {
				e.Upstream = a.upstream
			} else {
				e.Upstream = "encrypted upstream"
			}
		}
	case match != nil:
		e.Source = "recursion"
		e.Upstream = match.server.Addr().String()
	case e.Rcode == "NOERROR" || e.Rcode == "NXDOMAIN":
		e.Source = "cache"
	}
}

func (c *Collector) prune(now time.Time) {
	cutoff := now.Add(-keep)
	for k, list := range c.upstream {
		fresh := list[:0]
		for _, u := range list {
			if !u.at.Before(cutoff) {
				fresh = append(fresh, u)
			}
		}
		if len(fresh) == 0 {
			delete(c.upstream, k)
		} else {
			c.upstream[k] = fresh
		}
	}
	for k, t := range c.tags {
		if t.at.Before(cutoff) {
			delete(c.tags, k)
		}
	}
	for k, a := range c.answered {
		if a.at.Before(cutoff) {
			delete(c.answered, k)
		}
	}
}
