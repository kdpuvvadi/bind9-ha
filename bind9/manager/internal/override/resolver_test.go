package override

import (
	"context"
	"net"
	"testing"

	"github.com/miekg/dns"
)

func startDNS(t *testing.T, h dns.HandlerFunc) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: h}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func TestResolverFlattensCNAME(t *testing.T) {
	addr := startDNS(t, func(w dns.ResponseWriter, req *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(req)
		q := req.Question[0]
		switch {
		case q.Name == "missing.test.":
			m.Rcode = dns.RcodeNameError
		case q.Name == "broken.test.":
			m.Rcode = dns.RcodeServerFailure
		case q.Qtype == dns.TypeA:
			m.Answer = []dns.RR{rr("www.test. 3600 IN CNAME edge.cdn.test."), rr("edge.cdn.test. 60 IN A 192.0.2.10")}
		case q.Qtype == dns.TypeAAAA:
			m.Answer = []dns.RR{rr("www.test. 3600 IN CNAME edge.cdn.test."), rr("edge.cdn.test. 120 IN AAAA 2001:db8::10")}
		}
		_ = w.WriteMsg(m)
	})
	r := &DNSResolver{Server: addr}

	ans, err := r.Resolve(context.Background(), "WWW.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Records) != 2 || ans.MinTTL != 60 || ans.NXDomain {
		t.Fatalf("got %+v", ans)
	}
	for _, rec := range ans.Records {
		if rec.Header().Name != "www.test." {
			t.Fatalf("record not re-owned: %s", rec)
		}
	}

	if ans, err := r.Resolve(context.Background(), "missing.test"); err != nil || !ans.NXDomain {
		t.Fatalf("nxdomain: %+v %v", ans, err)
	}
	if _, err := r.Resolve(context.Background(), "broken.test"); err == nil {
		t.Fatal("expected SERVFAIL error")
	}
}
