package querytap

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	dnstap "github.com/dnstap/golang-dnstap"
	"google.golang.org/protobuf/proto"
)

// Run listens on the unix socket at path, which named's dnstap-output
// connects to, and feeds every message to the collector until ctx ends.
func (c *Collector) Run(ctx context.Context, path string) error {
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	// named drops privileges before connecting.
	_ = os.Chmod(path, 0o666)

	frames := make(chan []byte, 1024)
	var conns sync.Map
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		conns.Range(func(k, _ any) bool {
			_ = k.(net.Conn).Close()
			return true
		})
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
					return
				}
				slog.Warn("dnstap accept", "err", err)
				time.Sleep(time.Second)
				continue
			}
			go func() {
				conns.Store(conn, struct{}{})
				defer func() {
					conns.Delete(conn)
					_ = conn.Close()
				}()
				in, err := dnstap.NewFrameStreamInputTimeout(conn, true, 5*time.Second)
				if err != nil {
					slog.Warn("dnstap handshake", "err", err)
					return
				}
				slog.Debug("named connected to the dnstap socket")
				in.ReadInto(frames)
			}()
		}
	}()

	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Flush(time.Now().Add(time.Hour))
			return nil
		case f := <-frames:
			var d dnstap.Dnstap
			if err := proto.Unmarshal(f, &d); err != nil {
				continue
			}
			if m := d.GetMessage(); m != nil {
				c.Handle(m, time.Now())
			}
		case now := <-tick.C:
			c.Flush(now)
		}
	}
}
