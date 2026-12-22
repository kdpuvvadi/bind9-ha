package bind

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Stats is a summary of named's statistics channel.
type Stats struct {
	Version       string    `json:"version"`
	BootTime      time.Time `json:"boot_time"`
	ConfigTime    time.Time `json:"config_time"`
	CurrentTime   time.Time `json:"current_time"`
	Queries       uint64    `json:"queries"`
	Success       uint64    `json:"success"`
	NXDomain      uint64    `json:"nxdomain"`
	ServFail      uint64    `json:"servfail"`
	Recursion     uint64    `json:"recursion"`
	RecursClients uint64    `json:"recursive_clients"`
	CacheHits     uint64    `json:"cache_hits"`
	CacheMisses   uint64    `json:"cache_misses"`
	CacheBytes    uint64    `json:"cache_bytes"`
	CacheRRsets   uint64    `json:"cache_rrsets"`
}

type rawStats struct {
	Version     string            `json:"version"`
	BootTime    time.Time         `json:"boot-time"`
	ConfigTime  time.Time         `json:"config-time"`
	CurrentTime time.Time         `json:"current-time"`
	NSStats     map[string]uint64 `json:"nsstats"`
	Opcodes     map[string]uint64 `json:"opcodes"`
	Views       map[string]struct {
		Resolver struct {
			Cache      map[string]uint64 `json:"cache"`
			CacheStats map[string]uint64 `json:"cachestats"`
		} `json:"resolver"`
	} `json:"views"`
}

// ParseStats decodes a /json/v1/server document.
func ParseStats(r io.Reader) (Stats, error) {
	var raw rawStats
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return Stats{}, err
	}
	ns := raw.NSStats
	s := Stats{
		Version:       raw.Version,
		BootTime:      raw.BootTime,
		ConfigTime:    raw.ConfigTime,
		CurrentTime:   raw.CurrentTime,
		Queries:       queryCount(raw),
		Success:       ns["QrySuccess"],
		NXDomain:      ns["QryNXDOMAIN"],
		ServFail:      ns["QrySERVFAIL"],
		Recursion:     ns["QryRecursion"],
		RecursClients: ns["RecursClients"],
	}
	if v, ok := raw.Views["_default"]; ok {
		cs := v.Resolver.CacheStats
		s.CacheHits = cs["QueryHits"]
		s.CacheMisses = cs["QueryMisses"]
		s.CacheBytes = cs["TreeMemInUse"] + cs["HeapMemInUse"]
		for _, n := range v.Resolver.Cache {
			s.CacheRRsets += n
		}
	}
	return s, nil
}

// queryCount counts QUERY-opcode requests only. Requestv4/v6 also include
// the dynamic updates and zone transfers the override engine sends.
func queryCount(raw rawStats) uint64 {
	if n, ok := raw.Opcodes["QUERY"]; ok {
		return n
	}
	if n := raw.NSStats["QryUDP"] + raw.NSStats["QryTCP"]; n > 0 {
		return n
	}
	return raw.NSStats["Requestv4"] + raw.NSStats["Requestv6"]
}

// FetchStats reads the statistics channel at baseURL (e.g.
// http://127.0.0.1:8053).
func FetchStats(ctx context.Context, baseURL string) (Stats, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/json/v1/server", nil)
	if err != nil {
		return Stats{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Stats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Stats{}, fmt.Errorf("statistics channel: %s", resp.Status)
	}
	return ParseStats(resp.Body)
}
