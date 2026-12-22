package forwarder

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

// Proxy is a plain DNS listener on loopback that named forwards to. It
// sends each query to the encrypted upstreams, starting with the last one
// that answered and failing over in order.
type Proxy struct {
	Addr      string
	Upstreams []Forwarder
	Options   Options
	// AttemptTimeout bounds each upstream try so failover finishes before
	// named gives up on the relay.
	AttemptTimeout time.Duration
	// OnAnswer, if set, is told which upstream answered each question.
	OnAnswer func(q dns.Question, upstream string)

	clients []Client
	pref    atomic.Int32
	servers []*dns.Server
	addr    net.Addr
}

// Start binds UDP and TCP and serves in the background.
func (p *Proxy) Start() error {
	if len(p.Upstreams) == 0 {
		return errors.New("no encrypted upstreams")
	}
	for _, f := range p.Upstreams {
		p.clients = append(p.clients, NewClient(f, p.Options))
	}
	pc, err := net.ListenPacket("udp", p.Addr)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", pc.LocalAddr().String())
	if err != nil {
		_ = pc.Close()
		return err
	}
	p.addr = pc.LocalAddr()
	p.servers = []*dns.Server{
		{PacketConn: pc, Handler: p},
		{Listener: ln, Handler: p},
	}
	for _, s := range p.servers {
		go func(s *dns.Server) {
			if err := s.ActivateAndServe(); err != nil {
				slog.Error("upstream relay stopped", "err", err)
			}
		}(s)
	}
	return nil
}

// LocalAddr is the bound UDP address after Start.
func (p *Proxy) LocalAddr() net.Addr { return p.addr }

// Close stops listening and closes upstream connections.
func (p *Proxy) Close() {
	for _, s := range p.servers {
		_ = s.Shutdown()
	}
	for _, c := range p.clients {
		c.Close()
	}
}

func (p *Proxy) attemptTimeout() time.Duration {
	if p.AttemptTimeout > 0 {
		return p.AttemptTimeout
	}
	return 3 * time.Second
}

// ServeDNS implements dns.Handler.
func (p *Proxy) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	resp := p.Resolve(r)
	if _, udp := w.LocalAddr().(*net.UDPAddr); udp {
		size := dns.MinMsgSize
		if opt := r.IsEdns0(); opt != nil {
			size = max(int(opt.UDPSize()), dns.MinMsgSize)
		}
		resp.Truncate(size)
	}
	_ = w.WriteMsg(resp)
}

// Resolve sends r upstream and returns the answer, or SERVFAIL.
func (p *Proxy) Resolve(r *dns.Msg) *dns.Msg {
	n := len(p.clients)
	start := int(p.pref.Load())
	for i := range n {
		idx := (start + i) % n
		ctx, cancel := context.WithTimeout(context.Background(), p.attemptTimeout())
		resp, err := p.clients[idx].Exchange(ctx, r)
		cancel()
		if err == nil {
			if idx != start {
				p.pref.Store(int32(idx))
			}
			if p.OnAnswer != nil && len(r.Question) > 0 {
				p.OnAnswer(r.Question[0], p.Upstreams[idx].Raw)
			}
			return resp
		}
		slog.Debug("upstream failed", "upstream", p.Upstreams[idx].Raw, "err", err)
	}
	m := new(dns.Msg)
	m.SetRcode(r, dns.RcodeServerFailure)
	return m
}
