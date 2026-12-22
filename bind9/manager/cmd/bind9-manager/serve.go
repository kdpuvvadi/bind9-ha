package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bind9-manager/internal/api"
	"bind9-manager/internal/bind"
	"bind9-manager/internal/config"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
	"bind9-manager/internal/supervisor"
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

	srv := &api.Server{Svc: svc, Supervisor: sup, Static: web.FS()}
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
