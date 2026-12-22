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
  "opcodes": {"QUERY": 953, "UPDATE": 40, "NOTIFY": 0},
  "nsstats": {"Requestv4": 990, "Requestv6": 3, "QrySuccess": 900, "QryNXDOMAIN": 50,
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
	if s.Version != "9.18.33" || s.Queries != 953 || s.NXDomain != 50 || s.ServFail != 3 || s.RecursClients != 2 {
		t.Fatalf("counters: %+v", s)
	}
	if s.CacheHits != 600 || s.CacheMisses != 400 || s.CacheBytes != 1024 || s.CacheRRsets != 205 {
		t.Fatalf("cache: %+v", s)
	}
	if got := s.CurrentTime.Sub(s.BootTime).Hours(); got != 1 {
		t.Fatalf("uptime: %v", got)
	}
}

func TestQueryCountFallbacks(t *testing.T) {
	s, _ := ParseStats(strings.NewReader(`{"nsstats": {"Requestv4": 50, "QryUDP": 30, "QryTCP": 5}}`))
	if s.Queries != 35 {
		t.Fatalf("QryUDP+QryTCP: %d", s.Queries)
	}
	s, _ = ParseStats(strings.NewReader(`{"nsstats": {"Requestv4": 50, "Requestv6": 2}}`))
	if s.Queries != 52 {
		t.Fatalf("requests: %d", s.Queries)
	}
}
