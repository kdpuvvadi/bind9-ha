package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"bind9-manager/internal/acl"
	"bind9-manager/internal/config"
	"bind9-manager/internal/dohproxy"
	"bind9-manager/internal/doq"
	"bind9-manager/internal/querylog"
	"bind9-manager/internal/querytap"
	"bind9-manager/internal/render"
	"bind9-manager/internal/service"
	"bind9-manager/internal/tlscert"
)

// encryption keeps the certificate copy current and runs the DNS-over-QUIC
// relay. named serves DoT and DoH itself.
type encryption struct {
	opts  config.Options
	paths config.Paths
	svc   *service.Service
	qlog  *querylog.Log
	tap   *querytap.Collector

	mu     sync.Mutex
	doqUp  bool
	doqErr string
	dohUp  bool
	dohErr string
}

func (e *encryption) Status() tlscert.Status {
	st := tlscert.Status{}
	e.mu.Lock()
	st.DoHProxy = e.dohUp
	if e.dohErr != "" {
		st.Error = "DNS over HTTP for a reverse proxy: " + e.dohErr
	}
	e.mu.Unlock()
	if !e.opts.Encrypted() {
		return st
	}
	info, err := tlscert.Load(e.paths.TLSCert())
	if err != nil {
		st.Error = "No usable certificate at " + e.paths.SSLCert(e.opts) + "."
		return st
	}
	st.Cert = &info
	st.DoT, st.DoH = e.opts.DoT, e.opts.DoH && render.DoHSupported()
	if e.opts.DoH && !st.DoH {
		st.Error = "This BIND build has no DNS-over-HTTPS support."
	}
	e.mu.Lock()
	st.DoQ = e.doqUp
	if e.doqErr != "" {
		st.Error = "DNS over QUIC: " + e.doqErr
	}
	e.mu.Unlock()
	return st
}

func (e *encryption) Run(ctx context.Context) {
	if e.opts.DoHProxy {
		go e.runDoHProxy(ctx)
	}
	if !e.opts.Encrypted() {
		return
	}
	if e.opts.DoQ {
		go e.runDoQ(ctx)
	}
	// Let's Encrypt renewals replace the files in /ssl; re-copy and reload.
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if syncCert(e.opts, e.paths) {
			slog.Info("certificate changed, reloading named")
			if err := e.svc.Rebuild(); err != nil {
				slog.Error("reload after certificate change", "err", err)
			}
		}
	}
}

// relay forwards queries to named from render.DoQRelay, applying the
// configured ACLs, and tells the query log the real client and protocol.
func (e *encryption) relay(protocol string) *doq.Server {
	return &doq.Server{
		Upstream:       "127.0.0.1:53",
		Relay:          render.DoQRelay,
		AllowQuery:     acl.Parse(e.opts.AllowQuery),
		AllowRecursion: acl.Parse(e.opts.AllowRecursion),
		Protocol:       protocol,
		Tag: func(local netip.AddrPort, id uint16, client netip.Addr) {
			e.tap.Tag(local.Port(), id, client, protocol)
		},
		Log: func(entry querylog.Entry) {
			if e.svc.QueryLogSettings().Enabled {
				e.qlog.Append(entry)
			}
		},
	}
}

func (e *encryption) runDoHProxy(ctx context.Context) {
	addr := ":" + strconv.Itoa(config.DoHProxyPort)
	mux := http.NewServeMux()
	mux.Handle("/dns-query", &dohproxy.Handler{
		Resolver: e.relay("doh-proxy"),
		Trusted:  acl.Parse(e.opts.TrustedProxies),
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	for {
		ln, err := net.Listen("tcp", addr)
		e.mu.Lock()
		e.dohUp, e.dohErr = err == nil, ""
		if err != nil {
			e.dohErr = err.Error()
		}
		e.mu.Unlock()
		if err == nil {
			slog.Info("DNS over HTTP for a reverse proxy listening", "addr", ln.Addr())
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("DNS over HTTP listener stopped", "err", err)
				e.mu.Lock()
				e.dohUp, e.dohErr = false, err.Error()
				e.mu.Unlock()
			}
			return
		}
		slog.Warn("DNS over HTTP listener not started, retrying", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func (e *encryption) runDoQ(ctx context.Context) {
	srv := e.relay("doq")
	srv.Addr = ":853"
	srv.CertFile, srv.KeyFile = e.paths.TLSCert(), e.paths.TLSKey()
	for {
		err := srv.Listen()
		e.mu.Lock()
		e.doqUp = err == nil
		e.doqErr = ""
		if err != nil {
			e.doqErr = err.Error()
		}
		e.mu.Unlock()
		if err == nil {
			break
		}
		slog.Warn("DNS over QUIC listener not started, retrying", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
	slog.Info("DNS over QUIC listening", "addr", srv.LocalAddr())
	if err := srv.Serve(ctx); err != nil {
		slog.Error("DNS over QUIC stopped", "err", err)
		e.mu.Lock()
		e.doqUp, e.doqErr = false, err.Error()
		e.mu.Unlock()
	}
}
