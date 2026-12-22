package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"bind9-manager/internal/api"
	"bind9-manager/internal/bind"
	"bind9-manager/internal/cache"
	"bind9-manager/internal/config"
	"bind9-manager/internal/forwarder"
	"bind9-manager/internal/monitor"
	"bind9-manager/internal/override"
	"bind9-manager/internal/publish"
	"bind9-manager/internal/querylog"
	"bind9-manager/internal/querytap"
	"bind9-manager/internal/render"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
	"bind9-manager/internal/supervisor"
	"bind9-manager/internal/upstream"
	"bind9-manager/web"
)

func setupLogging(level string) {
	l := slog.LevelInfo
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warning":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l})))
}

func serve(opts config.Options, paths config.Paths) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(paths.Store)
	if err != nil {
		return err
	}
	rndc := bind.NewRNDC(paths.RNDCKey())
	svc := service.New(st, opts, paths, &bind.Checker{}, rndc)
	sup := supervisor.FromEnv()

	key, err := bind.ReadKey(paths.ManagerKey())
	if err != nil {
		return err
	}
	engine := &override.Engine{
		Resolver: &override.DNSResolver{Server: "127.0.0.1:53"},
		Updater: &override.RPZUpdater{
			Server: "127.0.0.1:53", Zone: render.RPZZone,
			KeyName: key.Name, KeySecret: key.Secret,
		},
		Flusher:    rndc,
		ServeStale: func() bool { return svc.CacheSettings().ServeStale },
		IsManaged:  func(h string) bool { return st.Snapshot().ZoneFor(h) != nil },
	}
	svc.OnOverridesChange(engine.SetRules)
	svc.OnChange(func() { engine.SetRules(svc.Overrides()) })
	go func() {
		if waitForNamed(ctx, rndc) {
			engine.Start(ctx, svc.Overrides())
		}
	}()

	cacheCtl := &cache.Controller{RNDC: rndc, DumpPath: paths.CacheDump(), AfterFlush: engine.RefreshMatching}

	qlog := &querylog.Log{Dir: paths.QueryLog}
	qlog.SetRetention(svc.QueryLogSettings().RetentionDays)
	svc.OnChange(func() { qlog.SetRetention(svc.QueryLogSettings().RetentionDays) })
	go qlog.Run(ctx)
	tap := &querytap.Collector{
		Log:           qlog.Append,
		Relay:         netip.MustParseAddr(render.DoQRelay),
		UpstreamRelay: netip.AddrPortFrom(netip.MustParseAddr(render.UpstreamRelayAddr), render.UpstreamRelayPort),
		Delay:         500 * time.Millisecond,
	}
	go func() {
		if err := tap.Run(ctx, paths.DnstapSocket()); err != nil {
			slog.Error("query log socket not started; the query log stays empty", "err", err)
		}
	}()

	plainUp, encryptedUp := opts.Upstreams()
	upstreamOpts := forwarder.Options{Bootstrap: opts.Bootstrap()}
	if len(encryptedUp) > 0 {
		relay := &forwarder.Proxy{
			Addr:      net.JoinHostPort(render.UpstreamRelayAddr, strconv.Itoa(render.UpstreamRelayPort)),
			Upstreams: encryptedUp,
			Options:   upstreamOpts,
			OnAnswer:  tap.Answered,
		}
		if err := relay.Start(); err != nil {
			slog.Error("encrypted upstream relay not started; named can't use the DoT, DoH or DoQ upstreams", "err", err)
		} else {
			slog.Info("encrypted upstream relay listening", "addr", relay.LocalAddr(), "upstreams", len(encryptedUp))
			defer relay.Close()
		}
	}
	prober := upstream.NewProber(append(plainUp, encryptedUp...), upstreamOpts)
	defer prober.Close()

	mon := &monitor.Monitor{
		StatsURL:    "http://127.0.0.1:8053",
		Upstreams:   prober,
		ForwardOnly: opts.ForwardOnly,
		Store:       st,
		Overrides:   engine,
		Interval:    time.Duration(opts.PublishInterval) * time.Second,
		Totals:      &monitor.Totals{Path: paths.StatsFile()},
	}
	pub := publish.Setup(opts.SensorMode, sup, publish.Commands{
		Reload:     rndc.Reload,
		FlushCache: cacheCtl.FlushAll,
	})
	publisherMode := "off"
	if pub != nil {
		publisherMode = pub.Mode()
		defer pub.Close()
		mon.OnSnapshot(func(s monitor.Snapshot) {
			if err := pub.Publish(s); err != nil {
				slog.Warn("publish sensors", "err", err)
			}
		})
	}
	go mon.Run(ctx)
	svc.OnChange(func() { mon.Collect(ctx) })

	enc := &encryption{opts: opts, paths: paths, svc: svc, qlog: qlog, tap: tap}
	go enc.Run(ctx)

	srv := &api.Server{
		Svc: svc, Supervisor: sup, Static: web.FS(),
		Cache: cacheCtl, Overrides: engine, RNDC: rndc,
		Monitor: mon, Context: ctx, Publisher: publisherMode, QueryLog: qlog,
		Encryption: enc.Status,
	}
	addr := os.Getenv("BIND9_LISTEN")
	if addr == "" {
		addr = ":8099"
	}
	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdown)
	}()
	slog.Info("web UI listening", "addr", addr)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// waitForNamed blocks until rndc can reach named or ctx ends.
func waitForNamed(ctx context.Context, rndc *bind.RNDC) bool {
	for {
		if _, err := rndc.Status(); err == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}
