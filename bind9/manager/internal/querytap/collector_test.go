package querytap

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	dnstap "github.com/dnstap/golang-dnstap"
	"github.com/miekg/dns"
	"google.golang.org/protobuf/proto"

	"bind9-manager/internal/querylog"
)

var t0 = time.Date(2026, 12, 22, 11, 5, 42, 0, time.UTC)

func ts(t time.Time) (*uint64, *uint32) {
	s, n := uint64(t.Unix()), uint32(t.Nanosecond())
	return &s, &n
}

func pack(t *testing.T, m *dns.Msg) []byte {
	t.Helper()
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func clientResponse(t *testing.T, client string, port uint32, proto dnstap.SocketProtocol, r *dns.Msg, q, rt time.Time) *dnstap.Message {
	typ := dnstap.Message_CLIENT_RESPONSE
	qs, qn := ts(q)
	rs, rn := ts(rt)
	return &dnstap.Message{
		Type: &typ, SocketProtocol: &proto,
		QueryAddress: netip.MustParseAddr(client).AsSlice(), QueryPort: &port,
		QueryTimeSec: qs, QueryTimeNsec: qn, ResponseTimeSec: rs, ResponseTimeNsec: rn,
		ResponseMessage: pack(t, r),
	}
}

func upstreamQuery(t *testing.T, typ dnstap.Message_Type, server string, name string, qtype uint16, at time.Time) *dnstap.Message {
	ap := netip.MustParseAddrPort(server)
	port := uint32(ap.Port())
	s, n := ts(at)
	q := new(dns.Msg)
	q.SetQuestion(name, qtype)
	return &dnstap.Message{
		Type: &typ, ResponseAddress: ap.Addr().AsSlice(), ResponsePort: &port,
		QueryTimeSec: s, QueryTimeNsec: n, QueryMessage: pack(t, q),
	}
}

func response(name string, qtype uint16, rcode int, answers ...string) *dns.Msg {
	q := new(dns.Msg)
	q.SetQuestion(name, qtype)
	q.SetEdns0(1232, false)
	r := new(dns.Msg)
	r.SetRcode(q, rcode)
	r.SetEdns0(1232, false)
	for _, a := range answers {
		rr, _ := dns.NewRR(a)
		r.Answer = append(r.Answer, rr)
	}
	return r
}

func collect(c *Collector) *[]querylog.Entry {
	var out []querylog.Entry
	c.Log = func(e querylog.Entry) { out = append(out, e) }
	return &out
}

func TestSources(t *testing.T) {
	c := &Collector{UpstreamRelay: netip.MustParseAddrPort("127.0.0.1:5300")}
	got := collect(c)

	// Forwarded to a plain server.
	c.Handle(upstreamQuery(t, dnstap.Message_FORWARDER_QUERY, "1.1.1.1:53", "amazon.in.", dns.TypeA, t0.Add(time.Millisecond)), t0)
	c.Handle(clientResponse(t, "10.20.20.104", 5000, dnstap.SocketProtocol_UDP,
		response("amazon.in.", dns.TypeA, dns.RcodeSuccess, "amazon.in. 2400 IN A 3.253.170.100", "amazon.in. 2400 IN A 3.253.168.43"),
		t0, t0.Add(14*time.Millisecond)), t0)
	// Same name later: no upstream query, so from cache.
	c.Handle(clientResponse(t, "10.20.20.104", 5001, dnstap.SocketProtocol_DOT,
		response("amazon.in.", dns.TypeA, dns.RcodeSuccess, "amazon.in. 2390 IN A 3.253.170.100"),
		t0.Add(10*time.Second), t0.Add(10*time.Second+50*time.Microsecond)), t0)
	// Through the encrypted upstream relay.
	c.Answered(dns.Question{Name: "Example.org.", Qtype: dns.TypeAAAA}, "tls://1.1.1.1#cloudflare-dns.com")
	c.Handle(upstreamQuery(t, dnstap.Message_FORWARDER_QUERY, "127.0.0.1:5300", "example.org.", dns.TypeAAAA, t0.Add(time.Millisecond)), t0)
	c.Handle(clientResponse(t, "10.0.0.2", 5002, dnstap.SocketProtocol_DOH,
		response("example.org.", dns.TypeAAAA, dns.RcodeSuccess), t0, t0.Add(30*time.Millisecond)), t0)
	// Full recursion.
	c.Handle(upstreamQuery(t, dnstap.Message_RESOLVER_QUERY, "192.5.6.30:53", "nx.example.net.", dns.TypeA, t0.Add(time.Millisecond)), t0)
	c.Handle(clientResponse(t, "10.0.0.2", 5003, dnstap.SocketProtocol_TCP,
		response("nx.example.net.", dns.TypeA, dns.RcodeNameError), t0, t0.Add(80*time.Millisecond)), t0)
	// A zone served here.
	local := response("nas.home.lan.", dns.TypeA, dns.RcodeSuccess, "nas.home.lan. 3600 IN A 192.168.1.10")
	local.Authoritative = true
	c.Handle(clientResponse(t, "10.0.0.2", 5004, dnstap.SocketProtocol_UDP, local, t0, t0.Add(100*time.Microsecond)), t0)

	c.Delay = time.Second
	c.Flush(t0.Add(500 * time.Millisecond))
	if len(*got) != 0 {
		t.Fatalf("logged before the delay: %+v", *got)
	}
	c.Flush(t0.Add(time.Second))
	if len(*got) != 5 {
		t.Fatalf("got %d entries: %+v", len(*got), *got)
	}
	e := (*got)[0]
	if e.Client != "10.20.20.104" || e.Name != "amazon.in" || e.Type != "A" || e.Protocol != "udp" || e.Rcode != "NOERROR" ||
		e.ElapsedUS != 14000 || e.Source != "forwarder" || e.Upstream != "1.1.1.1:53" || !e.Time.Equal(t0) || e.Flags != "+E" ||
		len(e.Answers) != 2 || e.Answers[0] != (querylog.Answer{Type: "A", Value: "3.253.170.100", TTL: 2400}) {
		t.Errorf("forwarded: %+v", e)
	}
	if e := (*got)[1]; e.Source != "cache" || e.Upstream != "" || e.Protocol != "dot" || e.ElapsedUS != 50 {
		t.Errorf("cached: %+v", e)
	}
	if e := (*got)[2]; e.Source != "forwarder" || e.Upstream != "tls://1.1.1.1#cloudflare-dns.com" || e.Protocol != "doh" {
		t.Errorf("encrypted upstream: %+v", e)
	}
	if e := (*got)[3]; e.Source != "recursion" || e.Upstream != "192.5.6.30" || e.Rcode != "NXDOMAIN" || e.Flags != "+ET" {
		t.Errorf("recursion: %+v", e)
	}
	if e := (*got)[4]; e.Source != "local" {
		t.Errorf("local zone: %+v", e)
	}
}

func TestRelayTagsRealClient(t *testing.T) {
	relay := netip.MustParseAddr("127.0.0.2")
	c := &Collector{Relay: relay}
	got := collect(c)
	r := response("github.com.", dns.TypeA, dns.RcodeSuccess)
	r.Id = 4242
	c.Tag(40001, 4242, netip.MustParseAddr("192.168.1.50"), "doq")
	c.Handle(clientResponse(t, "127.0.0.2", 40001, dnstap.SocketProtocol_UDP, r, t0, t0.Add(time.Millisecond)), t0)
	// An untagged relay query keeps the relay address.
	c.Handle(clientResponse(t, "127.0.0.2", 40002, dnstap.SocketProtocol_UDP, r, t0, t0.Add(time.Millisecond)), t0)
	c.Flush(t0)
	if len(*got) != 2 || (*got)[0].Client != "192.168.1.50" || (*got)[0].Protocol != "doq" || (*got)[1].Client != "127.0.0.2" {
		t.Fatalf("got %+v", *got)
	}
	if len(c.tags) != 0 {
		t.Fatal("tag not consumed")
	}
}

func TestPruneForgetsOldState(t *testing.T) {
	c := &Collector{}
	c.Handle(upstreamQuery(t, dnstap.Message_FORWARDER_QUERY, "1.1.1.1:53", "old.example.", dns.TypeA, t0), t0)
	c.Flush(t0.Add(2 * keep))
	if len(c.upstream) != 0 {
		t.Fatalf("upstream queries kept: %v", c.upstream)
	}
}

func TestRunReadsFrameStream(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "dnstap.sock")
	var mu sync.Mutex
	var got []querylog.Entry
	c := &Collector{Log: func(e querylog.Entry) {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, sock) }()

	var out *dnstap.FrameStreamSockOutput
	deadline := time.Now().Add(3 * time.Second)
	for {
		var err error
		if out, err = dnstap.NewFrameStreamSockOutput(&net.UnixAddr{Name: sock, Net: "unix"}); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	go out.RunOutputLoop()
	now := time.Now()
	typ := dnstap.Dnstap_MESSAGE
	frame, _ := proto.Marshal(&dnstap.Dnstap{Type: &typ, Message: clientResponse(t, "10.0.0.9", 1234, dnstap.SocketProtocol_UDP,
		response("frame.example.", dns.TypeA, dns.RcodeSuccess), now, now.Add(time.Millisecond))})
	out.GetOutputChannel() <- frame
	out.Close()

	for time.Now().Before(deadline.Add(2 * time.Second)) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "frame.example" || got[0].Client != "10.0.0.9" {
		t.Fatalf("got %+v", got)
	}
}
