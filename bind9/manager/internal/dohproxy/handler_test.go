package dohproxy

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/miekg/dns"

	"bind9-manager/internal/acl"
)

type fakeResolver struct{ client netip.Addr }

func (f *fakeResolver) Resolve(req *dns.Msg, client netip.Addr) *dns.Msg {
	f.client = client
	m := new(dns.Msg)
	m.SetReply(req)
	rr, _ := dns.NewRR(req.Question[0].Name + " 60 IN A 192.0.2.7")
	m.Answer = append(m.Answer, rr)
	return m
}

func packed(t *testing.T) []byte {
	t.Helper()
	m := new(dns.Msg)
	m.SetQuestion("host.example.", dns.TypeA)
	m.Id = 0
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func do(h http.Handler, r *http.Request, remote string) *httptest.ResponseRecorder {
	r.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func answerOf(t *testing.T, rec *httptest.ResponseRecorder) *dns.Msg {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != mediaType {
		t.Fatalf("status %d, type %q: %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	b, _ := io.ReadAll(rec.Body)
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil || len(m.Answer) != 1 {
		t.Fatalf("bad answer: %v %v", err, m)
	}
	return m
}

func TestHandler(t *testing.T) {
	res := &fakeResolver{}
	h := &Handler{Resolver: res, Trusted: acl.Parse([]string{"172.30.32.0/23"})}
	body := packed(t)

	post := httptest.NewRequest(http.MethodPost, "/dns-query", bytes.NewReader(body))
	post.Header.Set("Content-Type", mediaType)
	post.Header.Set("X-Real-IP", "192.168.1.50")
	answerOf(t, do(h, post, "172.30.33.4:51000"))
	if res.client.String() != "192.168.1.50" {
		t.Errorf("client from X-Real-IP = %s", res.client)
	}

	get := httptest.NewRequest(http.MethodGet, "/dns-query?dns="+base64.RawURLEncoding.EncodeToString(body), nil)
	get.Header.Set("X-Forwarded-For", "203.0.113.9, 192.168.1.60")
	answerOf(t, do(h, get, "172.30.33.4:51000"))
	if res.client.String() != "192.168.1.60" {
		t.Errorf("client from X-Forwarded-For = %s", res.client)
	}

	plain := httptest.NewRequest(http.MethodGet, "/dns-query?dns="+base64.RawURLEncoding.EncodeToString(body), nil)
	answerOf(t, do(h, plain, "172.30.33.4:51000"))
	if res.client.String() != "172.30.33.4" {
		t.Errorf("client without headers = %s", res.client)
	}

	direct := httptest.NewRequest(http.MethodGet, "/dns-query?dns="+base64.RawURLEncoding.EncodeToString(body), nil)
	direct.Header.Set("X-Real-IP", "10.0.0.1")
	if rec := do(h, direct, "192.168.1.70:40000"); rec.Code != http.StatusForbidden {
		t.Errorf("untrusted peer: status %d", rec.Code)
	}

	bad := httptest.NewRequest(http.MethodPost, "/dns-query", bytes.NewReader(body))
	bad.Header.Set("Content-Type", "text/plain")
	if rec := do(h, bad, "172.30.33.4:51000"); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("wrong content type: status %d", rec.Code)
	}
	if rec := do(h, httptest.NewRequest(http.MethodGet, "/dns-query?dns=!!", nil), "172.30.33.4:1"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad parameter: status %d", rec.Code)
	}
}
