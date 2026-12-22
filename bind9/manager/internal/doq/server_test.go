package doq

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"

	"bind9-manager/internal/acl"
	"bind9-manager/internal/querylog"
)

func writeCert(t *testing.T) (string, string) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "dns.test"},
		DNSNames:     []string{"dns.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	kb, _ := x509.MarshalECPrivateKey(key)
	dir := t.TempDir()
	cert, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	_ = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	_ = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	return cert, keyFile
}

type seen struct {
	mu   sync.Mutex
	src  string
	port int
	id   uint16
	rd   bool
	hits int
}

func startUpstream(t *testing.T) (string, *seen) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &seen{}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		s.mu.Lock()
		ra := w.RemoteAddr().(*net.UDPAddr)
		s.src, s.port, s.id, s.rd = ra.IP.String(), ra.Port, r.Id, r.RecursionDesired
		s.hits++
		s.mu.Unlock()
		m := new(dns.Msg)
		m.SetReply(r)
		rr, _ := dns.NewRR(r.Question[0].Name + " 60 IN A 192.0.2.7")
		m.Answer = append(m.Answer, rr)
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String(), s
}

func query(t *testing.T, addr, name string) *dns.Msg {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := quic.DialAddr(ctx, addr, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"doq"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseWithError(0, "")
	st, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m := new(dns.Msg)
	m.SetQuestion(name, dns.TypeA)
	m.Id = 0
	b, _ := m.Pack()
	msg := binary.BigEndian.AppendUint16(nil, uint16(len(b)))
	if _, err := st.Write(append(msg, b...)); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	raw, err := io.ReadAll(st)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 2 || int(binary.BigEndian.Uint16(raw)) != len(raw)-2 {
		t.Fatalf("bad framing: %d bytes", len(raw))
	}
	resp := new(dns.Msg)
	if err := resp.Unpack(raw[2:]); err != nil {
		t.Fatal(err)
	}
	return resp
}

// startRelay runs a relay with the given query ACL. The ACLs are fixed once
// Serve starts, so tests start a new server instead of changing them.
func startRelay(t *testing.T, upstream string, allowQuery []string, log func(querylog.Entry), tag func(netip.AddrPort, uint16, netip.Addr)) *Server {
	t.Helper()
	cert, key := writeCert(t)
	srv := &Server{
		Addr:           "127.0.0.1:0",
		Upstream:       upstream,
		Relay:          "127.0.0.2",
		CertFile:       cert,
		KeyFile:        key,
		AllowQuery:     acl.Parse(allowQuery),
		AllowRecursion: acl.Parse([]string{"10.0.0.0/8"}),
		Log:            log,
		Tag:            tag,
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()
	return srv
}

func TestRelay(t *testing.T) {
	upstream, s := startUpstream(t)
	var mu sync.Mutex
	var logged []querylog.Entry
	var tagged []netip.AddrPort
	var taggedClient netip.Addr
	var taggedID uint16
	logf := func(e querylog.Entry) {
		mu.Lock()
		logged = append(logged, e)
		mu.Unlock()
	}
	srv := startRelay(t, upstream, []string{"any"}, logf, func(local netip.AddrPort, id uint16, client netip.Addr) {
		mu.Lock()
		tagged, taggedID, taggedClient = append(tagged, local), id, client
		mu.Unlock()
	})

	resp := query(t, srv.LocalAddr().String(), "host.example.")
	if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 || resp.Id != 0 {
		t.Fatalf("unexpected response: %v", resp)
	}
	s.mu.Lock()
	if s.src != "127.0.0.2" {
		t.Errorf("relay source = %s, want 127.0.0.2", s.src)
	}
	if s.rd {
		t.Error("recursion must be stripped for clients outside allow_recursion")
	}
	mu.Lock()
	if len(tagged) != 1 || int(tagged[0].Port()) != s.port || taggedID != s.id || taggedClient.String() != "127.0.0.1" {
		t.Errorf("tagged %v id %d client %v; upstream saw port %d id %d", tagged, taggedID, taggedClient, s.port, s.id)
	}
	if len(logged) != 0 {
		t.Errorf("answers from named come through dnstap, but the relay logged %+v", logged)
	}
	mu.Unlock()
	s.mu.Unlock()

	refusing := startRelay(t, upstream, []string{"10.0.0.0/8"}, logf, nil)
	if resp := query(t, refusing.LocalAddr().String(), "host.example."); resp.Rcode != dns.RcodeRefused {
		t.Fatalf("rcode = %s, want REFUSED", dns.RcodeToString[resp.Rcode])
	}
	mu.Lock()
	if len(logged) != 1 || logged[0].Rcode != "REFUSED" || logged[0].Protocol != "doq" || logged[0].Name != "host.example" {
		t.Errorf("refused query logged as %+v", logged)
	}
	mu.Unlock()
	s.mu.Lock()
	if s.hits != 1 {
		t.Errorf("refused query reached upstream (%d hits)", s.hits)
	}
	s.mu.Unlock()
}
