package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"bind9-manager/internal/acl"
	"bind9-manager/internal/config"
	"bind9-manager/internal/doq"
	"bind9-manager/internal/querylog"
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

	mu     sync.Mutex
	doqUp  bool
	doqErr string
}

func (e *encryption) Status() tlscert.Status {
	st := tlscert.Status{}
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

func (e *encryption) runDoQ(ctx context.Context) {
	srv := &doq.Server{
		Addr:           ":853",
		Upstream:       "127.0.0.1:53",
		Relay:          render.DoQRelay,
		CertFile:       e.paths.TLSCert(),
		KeyFile:        e.paths.TLSKey(),
		AllowQuery:     acl.Parse(e.opts.AllowQuery),
		AllowRecursion: acl.Parse(e.opts.AllowRecursion),
		Log: func(entry querylog.Entry) {
			if e.svc.QueryLogSettings().Enabled {
				e.qlog.Append(entry)
			}
		},
	}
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
