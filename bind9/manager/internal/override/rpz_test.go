package override

import (
	"net"
	"sync"
	"testing"

	"github.com/miekg/dns"
)

const testSecret = "c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0MTI="

type fakePolicyServer struct {
	mu      sync.Mutex
	updates []*dns.Msg
	badSig  int
}

func startPolicyServer(t *testing.T) (*fakePolicyServer, string) {
	t.Helper()
	fs := &fakePolicyServer{}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{
		Listener:      l,
		TsigSecret:    map[string]string{"manager-key.": testSecret},
		MsgAcceptFunc: func(dns.Header) dns.MsgAcceptAction { return dns.MsgAccept },
		Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
			fs.mu.Lock()
			defer fs.mu.Unlock()
			m := new(dns.Msg)
			m.SetReply(req)
			if req.IsTsig() == nil || w.TsigStatus() != nil {
				fs.badSig++
				m.Rcode = dns.RcodeRefused
				_ = w.WriteMsg(m)
				return
			}
			if req.Question[0].Qtype == dns.TypeAXFR {
				soa := rr("ttl-override.rpz. 60 IN SOA localhost. hostmaster.localhost. 1 3600 600 86400 60")
				m.Answer = []dns.RR{soa,
					rr("ttl-override.rpz. 60 IN NS localhost."),
					rr("32.1.0.0.127.rpz-client-ip.ttl-override.rpz. 60 IN CNAME rpz-passthru."),
					rr("www.google.com.ttl-override.rpz. 3600 IN A 192.0.2.1"),
					rr("www.google.com.ttl-override.rpz. 3600 IN AAAA 2001:db8::1"),
					rr("old.example.ttl-override.rpz. 600 IN A 192.0.2.2"),
					soa}
			} else {
				fs.updates = append(fs.updates, req)
			}
			m.SetTsig("manager-key.", dns.HmacSHA256, 300, int64(req.IsTsig().TimeSigned))
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return fs, l.Addr().String()
}

func TestRPZUpdater(t *testing.T) {
	fs, addr := startPolicyServer(t)
	u := &RPZUpdater{Server: addr, Zone: "ttl-override.rpz", KeyName: "manager-key", KeySecret: testSecret}

	if err := u.Replace("WWW.Google.com", []dns.RR{rr("www.google.com. 3600 IN A 192.0.2.1")}); err != nil {
		t.Fatal(err)
	}
	if err := u.Remove("www.google.com."); err != nil {
		t.Fatal(err)
	}
	if fs.badSig != 0 || len(fs.updates) != 2 {
		t.Fatalf("updates=%d badSig=%d", len(fs.updates), fs.badSig)
	}
	up := fs.updates[0]
	if up.Question[0].Name != "ttl-override.rpz." || len(up.Ns) != 2 {
		t.Fatalf("unexpected update: %v", up)
	}
	if up.Ns[0].Header().Class != dns.ClassANY || up.Ns[1].Header().Name != "www.google.com.ttl-override.rpz." {
		t.Fatalf("update sections: %v", up.Ns)
	}

	hosts, err := u.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || hosts[0] != "www.google.com." || hosts[1] != "old.example." {
		t.Fatalf("hosts: %v", hosts)
	}

	bad := *u
	bad.KeySecret = "d3JvbmdzZWNyZXR3cm9uZ3NlY3JldHdyb25nc2VjcmU="
	if err := bad.Remove("x.test"); err == nil {
		t.Fatal("expected failure with wrong key")
	}
}
