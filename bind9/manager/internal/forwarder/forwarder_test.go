package forwarder

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"bind9-manager/internal/acl"
	"bind9-manager/internal/doq"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in                string
		proto             Proto
		host, name, path  string
		port              int
		wantErrSubstrings string
	}{
		{in: "1.1.1.1", proto: Plain, host: "1.1.1.1", port: 53},
		{in: "1.1.1.1:5353", proto: Plain, host: "1.1.1.1", port: 5353},
		{in: "[2606:4700::1111]:53", proto: Plain, host: "2606:4700::1111", port: 53},
		{in: "2606:4700::1111", proto: Plain, host: "2606:4700::1111", port: 53},
		{in: "tls://dns.quad9.net", proto: TLS, host: "dns.quad9.net", name: "dns.quad9.net", port: 853},
		{in: "tls://9.9.9.9#dns.quad9.net", proto: TLS, host: "9.9.9.9", name: "dns.quad9.net", port: 853},
		{in: "tls://1.1.1.1", proto: TLS, host: "1.1.1.1", name: "1.1.1.1", port: 853},
		{in: "tls://[2620:fe::fe]:8853#dns.quad9.net", proto: TLS, host: "2620:fe::fe", name: "dns.quad9.net", port: 8853},
		{in: "https://cloudflare-dns.com/dns-query", proto: HTTPS, host: "cloudflare-dns.com", name: "cloudflare-dns.com", path: "/dns-query", port: 443},
		{in: "https://dns.google", proto: HTTPS, host: "dns.google", name: "dns.google", path: "/dns-query", port: 443},
		{in: "https://doh.example.net:8443/custom", proto: HTTPS, host: "doh.example.net", name: "doh.example.net", path: "/custom", port: 8443},
		{in: "quic://dns.adguard-dns.com", proto: QUIC, host: "dns.adguard-dns.com", name: "dns.adguard-dns.com", port: 853},
		{in: "dns.google", wantErrSubstrings: "not an IP address"},
		{in: "ftp://x.example", wantErrSubstrings: "unknown scheme"},
		{in: "tls://dns.example.com/path", wantErrSubstrings: "take no path"},
		{in: "tls://bad_host.example", wantErrSubstrings: "not a valid hostname"},
		{in: "quic://dns.example.com:99999", wantErrSubstrings: "invalid port"},
	}
	for _, c := range cases {
		f, err := Parse(c.in)
		if c.wantErrSubstrings != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErrSubstrings) {
				t.Errorf("Parse(%q) error = %v, want %q", c.in, err, c.wantErrSubstrings)
			}
			continue
		}
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if f.Proto != c.proto || f.Host != c.host || f.Port != c.port || f.Name != c.name || f.Path != c.path {
			t.Errorf("Parse(%q) = %+v", c.in, f)
		}
	}
	if u := mustParse(t, "https://doh.example.net:8443/custom").URL(); u != "https://doh.example.net:8443/custom" {
		t.Errorf("URL = %s", u)
	}
}

func mustParse(t *testing.T, s string) Forwarder {
	t.Helper()
	f, err := Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// answer replies with 127.0.0.1 for dns.test (so bootstrap finds the test
// servers) and 192.0.2.7 for everything else.
func answer(r *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(r)
	q := r.Question[0]
	if q.Qtype == dns.TypeA {
		ip := "192.0.2.7"
		if q.Name == "dns.test." {
			ip = "127.0.0.1"
		}
		rr, _ := dns.NewRR(q.Name + " 60 IN A " + ip)
		m.Answer = append(m.Answer, rr)
	}
	return m
}

func startPlain(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		_ = w.WriteMsg(answer(r))
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

type testCert struct {
	tls      tls.Certificate
	pool     *x509.CertPool
	certFile string
	keyFile  string
}

func newCert(t *testing.T) testCert {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "dns.test"},
		DNSNames:     []string{"dns.test"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	kb, _ := x509.MarshalECPrivateKey(key)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	c := testCert{tls: pair, pool: x509.NewCertPool(),
		certFile: filepath.Join(dir, "cert.pem"), keyFile: filepath.Join(dir, "key.pem")}
	c.pool.AppendCertsFromPEM(certPEM)
	_ = os.WriteFile(c.certFile, certPEM, 0o644)
	_ = os.WriteFile(c.keyFile, keyPEM, 0o600)
	return c
}

func startTLS(t *testing.T, cert testCert, hits *atomic.Int32) int {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert.tls}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{Listener: ln, Net: "tcp-tls", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		hits.Add(1)
		_ = w.WriteMsg(answer(r))
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return ln.Addr().(*net.TCPAddr).Port
}

func startHTTPS(t *testing.T, cert testCert) int {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/dns-query" || r.Header.Get("Content-Type") != "application/dns-message" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(r.Body)
		q := new(dns.Msg)
		if err := q.Unpack(b); err != nil || q.Id != 0 {
			http.Error(w, "bad message", http.StatusBadRequest)
			return
		}
		out, _ := answer(q).Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(out)
	}))
	srv.EnableHTTP2 = true
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert.tls}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

func startQUIC(t *testing.T, cert testCert, upstream string) int {
	t.Helper()
	srv := &doq.Server{
		Addr: "127.0.0.1:0", Upstream: upstream, Relay: "127.0.0.1",
		CertFile: cert.certFile, KeyFile: cert.keyFile,
		AllowQuery: acl.Parse([]string{"any"}), AllowRecursion: acl.Parse([]string{"any"}),
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()
	return srv.LocalAddr().(*net.UDPAddr).Port
}

func query(name string) *dns.Msg {
	m := new(dns.Msg)
	m.SetQuestion(name, dns.TypeA)
	return m
}

func checkAnswer(t *testing.T, label string, resp *dns.Msg, err error, id uint16) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if resp.Id != id || len(resp.Answer) != 1 || resp.Answer[0].(*dns.A).A.String() != "192.0.2.7" {
		t.Fatalf("%s: unexpected response %v", label, resp)
	}
}

func TestClients(t *testing.T) {
	plain := startPlain(t)
	cert := newCert(t)
	var tlsHits atomic.Int32
	tlsPort := startTLS(t, cert, &tlsHits)
	httpsPort := startHTTPS(t, cert)
	quicPort := startQUIC(t, cert, plain)

	boot, err := NewBootstrap([]string{plain})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Bootstrap: boot, RootCAs: cert.pool, Timeout: 5 * time.Second}
	for _, addr := range []string{
		plain,
		"tls://dns.test:" + strconv.Itoa(tlsPort),
		"tls://127.0.0.1:" + strconv.Itoa(tlsPort) + "#dns.test",
		"tls://127.0.0.1:" + strconv.Itoa(tlsPort),
		"https://dns.test:" + strconv.Itoa(httpsPort) + "/dns-query",
		"quic://dns.test:" + strconv.Itoa(quicPort),
	} {
		c := NewClient(mustParse(t, addr), opts)
		for i := range 3 {
			q := query("host.example.")
			resp, err := c.Exchange(context.Background(), q)
			checkAnswer(t, addr+" query "+strconv.Itoa(i), resp, err, q.Id)
		}
		c.Close()
	}

	// A certificate for another name must be rejected.
	bad := NewClient(mustParse(t, "tls://127.0.0.1:"+strconv.Itoa(tlsPort)+"#other.test"), opts)
	defer bad.Close()
	if _, err := bad.Exchange(context.Background(), query("host.example.")); err == nil {
		t.Fatal("expected a certificate name mismatch error")
	}
}

func TestProxyFailover(t *testing.T) {
	plain := startPlain(t)
	cert := newCert(t)
	var hits atomic.Int32
	tlsPort := startTLS(t, cert, &hits)
	boot, _ := NewBootstrap([]string{plain})

	// The first upstream refuses connections; the relay must fall back to
	// the second and keep using it.
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadPort := dead.Addr().(*net.TCPAddr).Port
	_ = dead.Close()

	p := &Proxy{
		Addr: "127.0.0.1:0",
		Upstreams: []Forwarder{
			mustParse(t, "tls://127.0.0.1:"+strconv.Itoa(deadPort)+"#dns.test"),
			mustParse(t, "tls://dns.test:"+strconv.Itoa(tlsPort)),
		},
		Options:        Options{Bootstrap: boot, RootCAs: cert.pool},
		AttemptTimeout: 2 * time.Second,
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	for _, network := range []string{"udp", "tcp", "udp"} {
		c := &dns.Client{Net: network, Timeout: 5 * time.Second}
		q := query("host.example.")
		resp, _, err := c.Exchange(q, p.LocalAddr().String())
		checkAnswer(t, "relay over "+network, resp, err, q.Id)
	}
	if p.pref.Load() != 1 {
		t.Errorf("preferred upstream = %d, want 1", p.pref.Load())
	}
	if hits.Load() != 3 {
		t.Errorf("working upstream hits = %d, want 3", hits.Load())
	}
}

func TestBootstrapNeedsIPs(t *testing.T) {
	if _, err := NewBootstrap([]string{"dns.google"}); err == nil {
		t.Fatal("bootstrap servers must be IPs")
	}
}
