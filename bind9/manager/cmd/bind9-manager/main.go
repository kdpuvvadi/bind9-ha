package main

import (
	"fmt"
	"log/slog"
	"os"
	"time"

	"bind9-manager/internal/bind"
	"bind9-manager/internal/config"
	"bind9-manager/internal/render"
	"bind9-manager/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: bind9-manager init|serve")
		os.Exit(2)
	}
	paths := config.NewPaths("/data")
	opts, err := config.Load(paths.Options)
	if err != nil {
		slog.Error("load options", "err", err)
		os.Exit(1)
	}
	setupLogging(opts.LogLevel)
	switch os.Args[1] {
	case "init":
		err = initBind(opts, paths)
	case "serve":
		err = serve(opts, paths)
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		slog.Error(os.Args[1], "err", err)
		os.Exit(1)
	}
}

// initBind prepares keys and renders the configuration before named starts.
func initBind(opts config.Options, paths config.Paths) error {
	if err := paths.MkdirAll(); err != nil {
		return err
	}
	if _, err := bind.EnsureKey(paths.RNDCKey(), "rndc-key"); err != nil {
		return err
	}
	if _, err := bind.EnsureKey(paths.ManagerKey(), "manager-key"); err != nil {
		return err
	}
	st, err := store.Open(paths.Store)
	if err != nil {
		return err
	}
	return st.Update(func(d *store.Data) error {
		render.BumpChanged(d, time.Now())
		return render.Write(opts, d, paths, &bind.Checker{})
	})
}
