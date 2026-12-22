// Package dohproxy serves DNS over plain HTTP for a TLS-terminating reverse
// proxy, such as the NGINX app, that already owns port 443.
//
// named can serve unencrypted DoH itself, but only over HTTP/2, which nginx
// cannot proxy to. This handler accepts HTTP/1.1 and HTTP/2 and relays each
// query to named.
package dohproxy

import (
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/miekg/dns"

	"bind9-manager/internal/acl"
)

// Resolver answers a query on behalf of client.
type Resolver interface {
	Resolve(req *dns.Msg, client netip.Addr) *dns.Msg
}

// Handler serves RFC 8484 GET and POST requests at any path it is mounted on.
type Handler struct {
	Resolver Resolver
	// Trusted lists the proxies allowed to connect. Others are refused, so
	// clients can't bypass the proxy and send queries unencrypted.
	Trusted acl.List
}

const mediaType = "application/dns-message"

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, ok := remoteAddr(r.RemoteAddr)
	if !ok || !h.Trusted.Allows(peer) {
		http.Error(w, "this address is not in trusted_proxies", http.StatusForbidden)
		return
	}
	var wire []byte
	switch r.Method {
	case http.MethodGet:
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(r.URL.Query().Get("dns"), "="))
		if err != nil || len(b) == 0 {
			http.Error(w, "missing or invalid dns parameter", http.StatusBadRequest)
			return
		}
		wire = b
	case http.MethodPost:
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, mediaType) {
			http.Error(w, "Content-Type must be "+mediaType, http.StatusUnsupportedMediaType)
			return
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, dns.MaxMsgSize+1))
		if err != nil || len(b) == 0 || len(b) > dns.MaxMsgSize {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		wire = b
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	req := new(dns.Msg)
	if err := req.Unpack(wire); err != nil || len(req.Question) != 1 {
		http.Error(w, "malformed DNS message", http.StatusBadRequest)
		return
	}
	out, err := h.Resolver.Resolve(req, clientAddr(r, peer)).Pack()
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// clientAddr is the address the proxy reports, falling back to the proxy
// itself. X-Forwarded-For's last entry is the one the proxy added.
func clientAddr(r *http.Request, peer netip.Addr) netip.Addr {
	if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
		return a.Unmap()
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if a, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
			return a.Unmap()
		}
	}
	return peer
}

func remoteAddr(s string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		host = s
	}
	a, err := netip.ParseAddr(host)
	return a.Unmap(), err == nil
}
