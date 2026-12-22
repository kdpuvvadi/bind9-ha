package forwarder

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"
)

// Client sends queries to one upstream.
type Client interface {
	Exchange(ctx context.Context, m *dns.Msg) (*dns.Msg, error)
	Close()
}

// Options configure how clients connect.
type Options struct {
	Bootstrap *Bootstrap
	// RootCAs verifies upstream certificates; nil uses the system roots.
	RootCAs *x509.CertPool
	Timeout time.Duration
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return 5 * time.Second
}

func (o Options) tlsConfig(f Forwarder, protos ...string) *tls.Config {
	return &tls.Config{ServerName: f.Name, RootCAs: o.RootCAs, MinVersion: tls.VersionTLS12, NextProtos: protos}
}

// NewClient returns a client for f.
func NewClient(f Forwarder, o Options) Client {
	if o.Bootstrap == nil {
		o.Bootstrap = &Bootstrap{cache: map[string]cached{}}
	}
	switch f.Proto {
	case TLS:
		return &tlsClient{f: f, o: o}
	case HTTPS:
		return newHTTPSClient(f, o)
	case QUIC:
		return &quicClient{f: f, o: o}
	default:
		return &plainClient{f: f, o: o}
	}
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

type plainClient struct {
	f Forwarder
	o Options
}

func (c *plainClient) Exchange(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	ctx, cancel := withTimeout(ctx, c.o.timeout())
	defer cancel()
	cl := &dns.Client{Timeout: c.o.timeout(), UDPSize: dns.MaxMsgSize}
	resp, _, err := cl.ExchangeContext(ctx, m, c.f.HostPort())
	if err == nil && resp.Truncated {
		cl.Net = "tcp"
		resp, _, err = cl.ExchangeContext(ctx, m, c.f.HostPort())
	}
	return resp, err
}

func (c *plainClient) Close() {}

// tlsClient keeps a few idle connections; DoT servers allow many queries
// per connection, which saves a handshake per query.
type tlsClient struct {
	f Forwarder
	o Options

	mu   sync.Mutex
	idle []idleConn
}

type idleConn struct {
	conn *dns.Conn
	at   time.Time
}

const (
	maxIdleTLS  = 4
	tlsIdleTime = 20 * time.Second
)

func (c *tlsClient) Exchange(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	ctx, cancel := withTimeout(ctx, c.o.timeout())
	defer cancel()
	for {
		conn, reused, err := c.get(ctx)
		if err != nil {
			return nil, err
		}
		deadline, _ := ctx.Deadline()
		_ = conn.SetDeadline(deadline)
		resp, err := exchangeConn(conn, m)
		if err == nil {
			_ = conn.SetDeadline(time.Time{})
			c.put(conn)
			return resp, nil
		}
		_ = conn.Close()
		// A pooled connection may have been closed by the server; retry
		// once on a fresh one.
		if !reused || ctx.Err() != nil {
			return nil, err
		}
	}
}

func exchangeConn(conn *dns.Conn, m *dns.Msg) (*dns.Msg, error) {
	if err := conn.WriteMsg(m); err != nil {
		return nil, err
	}
	for {
		resp, err := conn.ReadMsg()
		if err != nil {
			return nil, err
		}
		if resp.Id == m.Id {
			return resp, nil
		}
	}
}

func (c *tlsClient) get(ctx context.Context) (*dns.Conn, bool, error) {
	c.mu.Lock()
	for len(c.idle) > 0 {
		ic := c.idle[len(c.idle)-1]
		c.idle = c.idle[:len(c.idle)-1]
		if time.Since(ic.at) < tlsIdleTime {
			c.mu.Unlock()
			return ic.conn, true, nil
		}
		_ = ic.conn.Close()
	}
	c.mu.Unlock()
	raw, err := c.o.Bootstrap.dial(ctx, "tcp", c.f.Host, c.f.Port)
	if err != nil {
		return nil, false, err
	}
	tc := tls.Client(raw, c.o.tlsConfig(c.f))
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, false, err
	}
	return &dns.Conn{Conn: tc}, false, nil
}

func (c *tlsClient) put(conn *dns.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.idle) >= maxIdleTLS {
		_ = conn.Close()
		return
	}
	c.idle = append(c.idle, idleConn{conn: conn, at: time.Now()})
}

func (c *tlsClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ic := range c.idle {
		_ = ic.conn.Close()
	}
	c.idle = nil
}

type httpsClient struct {
	f      Forwarder
	o      Options
	client *http.Client
}

func newHTTPSClient(f Forwarder, o Options) *httpsClient {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return o.Bootstrap.dial(ctx, network, f.Host, f.Port)
		},
		TLSClientConfig:     o.tlsConfig(f),
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: o.timeout(),
	}
	return &httpsClient{f: f, o: o, client: &http.Client{Transport: tr, Timeout: o.timeout()}}
}

func (c *httpsClient) Exchange(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	// RFC 8484 recommends ID 0 so responses are cacheable.
	q := m.Copy()
	q.Id = 0
	body, err := q.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.f.URL(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, dns.MaxMsgSize+1))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DoH server returned %s", res.Status)
	}
	resp := new(dns.Msg)
	if err := resp.Unpack(b); err != nil {
		return nil, fmt.Errorf("DoH response: %w", err)
	}
	resp.Id = m.Id
	return resp, nil
}

func (c *httpsClient) Close() { c.client.CloseIdleConnections() }

// quicClient keeps one connection and opens a stream per query (RFC 9250).
type quicClient struct {
	f Forwarder
	o Options

	mu   sync.Mutex
	conn *quic.Conn
}

func (c *quicClient) Exchange(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	ctx, cancel := withTimeout(ctx, c.o.timeout())
	defer cancel()
	q := m.Copy()
	q.Id = 0
	body, err := q.Pack()
	if err != nil {
		return nil, err
	}
	for {
		conn, reused, err := c.get(ctx)
		if err != nil {
			return nil, err
		}
		resp, err := quicExchange(ctx, conn, body)
		if err == nil {
			resp.Id = m.Id
			return resp, nil
		}
		c.drop(conn)
		if !reused || ctx.Err() != nil {
			return nil, err
		}
	}
}

func quicExchange(ctx context.Context, conn *quic.Conn, body []byte) (*dns.Msg, error) {
	st, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = st.SetDeadline(deadline)
	}
	msg := binary.BigEndian.AppendUint16(nil, uint16(len(body)))
	if _, err := st.Write(append(msg, body...)); err != nil {
		st.CancelRead(0)
		return nil, err
	}
	_ = st.Close()
	var size [2]byte
	if _, err := io.ReadFull(st, size[:]); err != nil {
		return nil, err
	}
	buf := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(st, buf); err != nil {
		return nil, err
	}
	resp := new(dns.Msg)
	if err := resp.Unpack(buf); err != nil {
		return nil, fmt.Errorf("DoQ response: %w", err)
	}
	return resp, nil
}

func (c *quicClient) get(ctx context.Context) (*quic.Conn, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil && c.conn.Context().Err() == nil {
		return c.conn, true, nil
	}
	addrs, err := c.o.Bootstrap.Lookup(ctx, c.f.Host)
	if err != nil {
		return nil, false, err
	}
	lastErr := errors.New("no addresses")
	for _, a := range addrs {
		conn, err := quic.DialAddr(ctx, netip.AddrPortFrom(a, uint16(c.f.Port)).String(),
			c.o.tlsConfig(c.f, "doq"), &quic.Config{MaxIdleTimeout: 30 * time.Second})
		if err == nil {
			c.conn = conn
			return conn, false, nil
		}
		lastErr = err
	}
	return nil, false, lastErr
}

func (c *quicClient) drop(conn *quic.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = conn.CloseWithError(0, "")
	if c.conn == conn {
		c.conn = nil
	}
}

func (c *quicClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.CloseWithError(0, "")
		c.conn = nil
	}
}
