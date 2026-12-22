package upstream

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/miekg/dns"

	"bind9-manager/internal/forwarder"
)

func startServer(t *testing.T, rcode int) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetRcode(r, rcode)
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func TestProbeAll(t *testing.T) {
	good := startServer(t, dns.RcodeSuccess)
	refused := startServer(t, dns.RcodeRefused)
	list, err := forwarder.ParseAll([]string{good, refused, "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	p := NewProber(list, forwarder.Options{})
	defer p.Close()
	res := p.ProbeAll(context.Background(), 500*time.Millisecond)
	if !res[0].Up || res[0].Server != good || res[0].Protocol != "dns" {
		t.Fatalf("good: %+v", res[0])
	}
	if res[1].Up || res[1].Error == "" {
		t.Fatalf("refused: %+v", res[1])
	}
	if res[2].Up {
		t.Fatalf("unreachable: %+v", res[2])
	}
}
