// Package bind talks to named: rndc control commands, config validation,
// TSIG keys and the statistics channel.
package bind

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// RNDC runs rndc against the local named control channel.
type RNDC struct {
	KeyFile string
	Server  string
	Port    int
}

// NewRNDC returns a client using the given key file.
func NewRNDC(keyFile string) *RNDC {
	return &RNDC{KeyFile: keyFile, Server: "127.0.0.1", Port: 953}
}

// Run executes an rndc command and returns its output.
func (r *RNDC) Run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	full := append([]string{"-k", r.KeyFile, "-s", r.Server, "-p", fmt.Sprint(r.Port)}, args...)
	cmd := exec.CommandContext(ctx, "rndc", full...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	if err != nil {
		return text, fmt.Errorf("rndc %s: %v: %s", strings.Join(args, " "), err, text)
	}
	return text, nil
}

// Reload reloads the configuration and any changed zones.
func (r *RNDC) Reload() error {
	_, err := r.Run("reload")
	return err
}

// Reconfig reloads the configuration and loads new zones only.
func (r *RNDC) Reconfig() error {
	_, err := r.Run("reconfig")
	return err
}

// Status returns the output of `rndc status`.
func (r *RNDC) Status() (string, error) { return r.Run("status") }

// Flush clears the entire resolver cache.
func (r *RNDC) Flush() error {
	_, err := r.Run("flush")
	return err
}

// FlushName removes name from the cache, or the whole tree below it.
func (r *RNDC) FlushName(name string, tree bool) error {
	cmd := "flushname"
	if tree {
		cmd = "flushtree"
	}
	_, err := r.Run(cmd, name)
	return err
}

// DumpCache asks named to write its cache to the configured dump-file.
func (r *RNDC) DumpCache() error {
	_, err := r.Run("dumpdb", "-cache")
	return err
}
