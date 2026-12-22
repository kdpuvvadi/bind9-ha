// Package doq serves DNS over QUIC (RFC 9250), which named does not
// support, by relaying each query to named over loopback.
package doq

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"

	"bind9-manager/internal/acl"
	"bind9-manager/internal/querylog"
)

// errProtocol is DOQ_PROTOCOL_ERROR.
const errProtocol quic.ApplicationErrorCode = 0x2

// Server relays DNS-over-QUIC queries to named.
type Server struct {
	Addr     string // listen address, e.g. ":853"
	Upstream string // named, e.g. "127.0.0.1:53"
	// Relay is the local address used towards named. named's ACLs allow it,
	// so this server enforces AllowQuery and AllowRecursion itself.
	Relay          string
	CertFile       string
	KeyFile        string
	AllowQuery     acl.List
	AllowRecursion acl.List
	// Protocol names the transport in the query log; the default is "doq".
	Protocol string
	// Tag, if set, gets the local address and message ID of each query
	// sent to named, so the query log can show the real client.
	Tag func(local netip.AddrPort, id uint16, client netip.Addr)
	// Log, if set, records queries answered without named: refused by the
	// ACLs, or failed because named didn't answer.
	Log     func(querylog.Entry)
	Timeout time.Duration

	ln    *quic.Listener
	certs certCache
}

// Listen opens the UDP socket.
func (s *Server) Listen() error {
	s.certs = certCache{certFile: s.CertFile, keyFile: s.KeyFile}
	if _, err := s.certs.get(nil); err != nil {
		return err
	}
	tlsConf := &tls.Config{
		MinVersion:     tls.VersionTLS13,
		NextProtos:     []string{"doq"},
		GetCertificate: s.certs.get,
	}
	ln, err := quic.ListenAddr(s.Addr, tlsConf, &quic.Config{
		MaxIdleTimeout:     30 * time.Second,
		MaxIncomingStreams: 256,
	})
	if err != nil {
		return err
	}
	s.ln = ln
	return nil
}

// LocalAddr returns the bound address after Listen.
func (s *Server) LocalAddr() net.Addr { return s.ln.Addr() }

// Serve accepts connections until ctx ends.
func (s *Server) Serve(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		_ = s.ln.Close()
	}()
	for {
		conn, err := s.ln.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.serveConn(ctx, conn)
	}
}

func (s *Server) serveConn(ctx context.Context, conn *quic.Conn) {
	client := addrOf(conn.RemoteAddr())
	for {
		st, err := conn.AcceptStream(ctx)
		if err != nil {
			return
		}
		go s.serveStream(conn, st, client)
	}
}

func (s *Server) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return 10 * time.Second
}

func (s *Server) serveStream(conn *quic.Conn, st *quic.Stream, client netip.Addr) {
	defer st.Close()
	_ = st.SetDeadline(time.Now().Add(s.timeout()))
	var size [2]byte
	if _, err := io.ReadFull(st, size[:]); err != nil {
		return
	}
	buf := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(st, buf); err != nil {
		return
	}
	req := new(dns.Msg)
	if err := req.Unpack(buf); err != nil || len(req.Question) != 1 {
		_ = conn.CloseWithError(errProtocol, "malformed query")
		return
	}
	out, err := s.Resolve(req, client).Pack()
	if err != nil {
		return
	}
	msg := make([]byte, 2+len(out))
	binary.BigEndian.PutUint16(msg, uint16(len(out)))
	copy(msg[2:], out)
	_, _ = st.Write(msg)
}

func (s *Server) protocol() string {
	if s.Protocol != "" {
		return s.Protocol
	}
	return "doq"
}

// Resolve applies AllowQuery and AllowRecursion for client and forwards req
// to named. Other listeners that relay to named use it too.
func (s *Server) Resolve(req *dns.Msg, client netip.Addr) *dns.Msg {
	start := time.Now()
	if !s.AllowQuery.Allows(client) {
		return s.answerHere(req, client, dns.RcodeRefused, start)
	}
	fwd := req.Copy()
	if !s.AllowRecursion.Allows(client) {
		fwd.RecursionDesired = false
	}
	resp, err := s.exchange(fwd, client)
	if err != nil {
		slog.Debug("doq relay", "name", req.Question[0].Name, "err", err)
		return s.answerHere(req, client, dns.RcodeServerFailure, start)
	}
	resp.Id = req.Id
	resp.RecursionDesired = req.RecursionDesired
	return resp
}

// answerHere replies with rcode without asking named, and logs it since
// named's dnstap stream won't include it.
func (s *Server) answerHere(req *dns.Msg, client netip.Addr, rcode int, start time.Time) *dns.Msg {
	if s.Log != nil {
		q := req.Question[0]
		flags := "-"
		if req.RecursionDesired {
			flags = "+"
		}
		s.Log(querylog.Entry{
			Time:      start.UTC(),
			Client:    client.String(),
			Name:      strings.TrimSuffix(q.Name, "."),
			Type:      dns.TypeToString[q.Qtype],
			Flags:     flags,
			Protocol:  s.protocol(),
			Rcode:     dns.RcodeToString[rcode],
			ElapsedUS: time.Since(start).Microseconds(),
		})
	}
	return reply(req, rcode)
}

func (s *Server) exchange(m *dns.Msg, client netip.Addr) (*dns.Msg, error) {
	relay := net.ParseIP(s.Relay)
	udp := &dns.Client{Net: "udp", Timeout: s.timeout(), UDPSize: dns.MaxMsgSize,
		Dialer: &net.Dialer{Timeout: s.timeout(), LocalAddr: &net.UDPAddr{IP: relay}}}
	resp, err := s.exchangeVia(udp, m, client)
	if err == nil && !resp.Truncated {
		return resp, nil
	}
	tcp := &dns.Client{Net: "tcp", Timeout: s.timeout(),
		Dialer: &net.Dialer{Timeout: s.timeout(), LocalAddr: &net.TCPAddr{IP: relay}}}
	return s.exchangeVia(tcp, m, client)
}

func (s *Server) exchangeVia(c *dns.Client, m *dns.Msg, client netip.Addr) (*dns.Msg, error) {
	conn, err := c.Dial(s.Upstream)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if s.Tag != nil {
		if local, err := netip.ParseAddrPort(conn.LocalAddr().String()); err == nil {
			s.Tag(local, m.Id, client)
		}
	}
	resp, _, err := c.ExchangeWithConn(m, conn)
	return resp, err
}

func reply(req *dns.Msg, rcode int) *dns.Msg {
	m := new(dns.Msg)
	m.SetRcode(req, rcode)
	return m
}

func addrOf(a net.Addr) netip.Addr {
	if u, ok := a.(*net.UDPAddr); ok {
		if ip, ok := netip.AddrFromSlice(u.IP); ok {
			return ip.Unmap()
		}
	}
	return netip.Addr{}
}

// certCache reloads the certificate when the file changes, checking at
// most once a minute.
type certCache struct {
	certFile, keyFile string

	mu      sync.Mutex
	cert    *tls.Certificate
	mod     time.Time
	checked time.Time
}

func (c *certCache) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cert != nil && time.Since(c.checked) < time.Minute {
		return c.cert, nil
	}
	c.checked = time.Now()
	fi, err := os.Stat(c.certFile)
	if err == nil && (c.cert == nil || !fi.ModTime().Equal(c.mod)) {
		var cert tls.Certificate
		if cert, err = tls.LoadX509KeyPair(c.certFile, c.keyFile); err == nil {
			c.cert, c.mod = &cert, fi.ModTime()
		} else if c.cert != nil {
			slog.Warn("reload DoQ certificate", "err", err)
		}
	}
	if c.cert == nil {
		if err == nil {
			err = errors.New("no certificate")
		}
		return nil, err
	}
	return c.cert, nil
}
