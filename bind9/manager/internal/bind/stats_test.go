package bind

import (
	"strings"
	"testing"
)

const sampleStats = `{
  "json-stats-version": "1.7",
  "boot-time": "2026-12-22T04:00:00.000Z",
  "config-time": "2026-12-22T04:10:00.000Z",
  "current-time": "2026-12-22T05:00:00.000Z",
  "version": "9.18.33",
  "opcodes": {"QUERY": 1003},
  "nsstats": {"Requestv4": 1000, "Requestv6": 3, "QrySuccess": 900, "QryNXDOMAIN": 50,
              "QrySERVFAIL": 3, "QryRecursion": 400, "RecursClients": 2},
  "views": {"_default": {"resolver": {
      "cache": {"A": 120, "AAAA": 80, "!AAAA": 5},
      "cachestats": {"QueryHits": 600, "QueryMisses": 400, "TreeMemInUse": 1000, "HeapMemInUse": 24}
  }}}
}`

func TestParseStats(t *testing.T) {
	s, err := ParseStats(strings.NewReader(sampleStats))
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != "9.18.33" || s.Queries != 1003 || s.NXDomain != 50 || s.ServFail != 3 || s.RecursClients != 2 {
		t.Fatalf("counters: %+v", s)
	}
	if s.CacheHits != 600 || s.CacheMisses != 400 || s.CacheBytes != 1024 || s.CacheRRsets != 205 {
		t.Fatalf("cache: %+v", s)
	}
	if got := s.CurrentTime.Sub(s.BootTime).Hours(); got != 1 {
		t.Fatalf("uptime: %v", got)
	}
}
