package cache

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"bind9-manager/internal/store"
)

// RNDC is the subset of rndc used for cache control.
type RNDC interface {
	Flush() error
	FlushName(name string, tree bool) error
	DumpCache() error
}

// Controller flushes and inspects named's cache.
type Controller struct {
	RNDC     RNDC
	DumpPath string
	// AfterFlush runs after a successful flush; name is empty for a full
	// flush. Used to re-resolve TTL overrides.
	AfterFlush func(name string, tree bool)

	mu       sync.Mutex
	lastDump time.Time
}

// SearchResult is returned by Search.
type SearchResult struct {
	Entries   []Entry   `json:"entries"`
	Truncated bool      `json:"truncated"`
	DumpedAt  time.Time `json:"dumped_at"`
}

// ErrInvalidName is returned for names that are not valid domain names.
var ErrInvalidName = errors.New("invalid domain name")

// FlushAll clears the entire resolver cache.
func (c *Controller) FlushAll() error {
	if err := c.RNDC.Flush(); err != nil {
		return err
	}
	if c.AfterFlush != nil {
		c.AfterFlush("", true)
	}
	return nil
}

// Flush removes one name, or a name and everything below it.
func (c *Controller) Flush(name string, tree bool) error {
	name = dns.Fqdn(strings.ToLower(strings.TrimSpace(name)))
	if !store.ValidHostname(name) {
		return ErrInvalidName
	}
	if err := c.RNDC.FlushName(name, tree); err != nil {
		return err
	}
	if c.AfterFlush != nil {
		c.AfterFlush(name, tree)
	}
	return nil
}

// Search dumps the cache (at most once every 5 seconds) and returns entries
// whose owner name contains query.
func (c *Controller) Search(query string, limit int) (SearchResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	if time.Since(c.lastDump) > 5*time.Second {
		if err := c.dump(); err != nil {
			return SearchResult{}, err
		}
	}
	f, err := os.Open(c.DumpPath)
	if err != nil {
		return SearchResult{}, err
	}
	defer f.Close()
	entries, more := ParseDump(f, query, limit)
	if entries == nil {
		entries = []Entry{}
	}
	return SearchResult{Entries: entries, Truncated: more, DumpedAt: c.lastDump}, nil
}

func (c *Controller) dump() error {
	start := time.Now()
	if err := c.RNDC.DumpCache(); err != nil {
		return err
	}
	deadline := start.Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := os.Stat(c.DumpPath); err == nil && !st.ModTime().Before(start.Truncate(time.Second)) {
			if complete(c.DumpPath) {
				c.lastDump = time.Now()
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for cache dump")
}

func complete(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	const tail = 64
	off := st.Size() - tail
	if off < 0 {
		off = 0
	}
	buf := make([]byte, tail)
	n, _ := f.ReadAt(buf, off)
	return bytes.Contains(buf[:n], []byte("Dump complete"))
}
