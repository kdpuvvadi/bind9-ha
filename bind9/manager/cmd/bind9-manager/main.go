package main

import (
	"fmt"
	"log/slog"
	"os"

	"bind9-manager/internal/config"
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
	switch os.Args[1] {
	case "init":
		err = paths.MkdirAll()
	case "serve":
		slog.Info("starting", "forwarders", opts.Forwarders)
		select {}
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		slog.Error(os.Args[1], "err", err)
		os.Exit(1)
	}
}
