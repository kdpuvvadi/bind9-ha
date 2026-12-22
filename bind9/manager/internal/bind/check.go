package bind

import (
	"bytes"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
)

// Checker validates configuration with named-checkconf and named-checkzone.
// When the tools are not installed (local development) checks are skipped.
type Checker struct {
	warnOnce sync.Once
}

func (c *Checker) run(tool string, args ...string) error {
	if _, err := exec.LookPath(tool); err != nil {
		c.warnOnce.Do(func() { slog.Warn("BIND check tools not found, skipping validation", "tool", tool) })
		return nil
	}
	var out bytes.Buffer
	cmd := exec.Command(tool, args...)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s", cleanCheckOutput(out.String(), err))
	}
	return nil
}

// CheckConf validates named.conf.
func (c *Checker) CheckConf(path string) error {
	return c.run("named-checkconf", path)
}

// CheckZone validates a zone file for the given origin.
func (c *Checker) CheckZone(zone, file string) error {
	return c.run("named-checkzone", "-k", "fail", "-n", "fail", "-i", "local", zone, file)
}

// SupportsDoH reports whether named was built with DNS-over-HTTPS. It
// assumes support when named is not installed (local development).
func SupportsDoH() bool {
	out, err := exec.Command("named", "-V").CombinedOutput()
	if err != nil {
		return true
	}
	return !strings.Contains(string(out), "--disable-doh")
}

func cleanCheckOutput(out string, err error) string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "zone ") && strings.HasSuffix(l, "not loaded due to errors.") {
			continue
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return err.Error()
	}
	return strings.Join(lines, "; ")
}
