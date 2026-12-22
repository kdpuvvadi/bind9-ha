package monitor

import (
	"testing"
	"time"

	"bind9-manager/internal/bind"
)

func TestApplyStats(t *testing.T) {
	boot := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	prev := bind.Stats{BootTime: boot, CurrentTime: boot.Add(time.Hour), Queries: 1000}
	cur := bind.Stats{
		Version: "9.18.33", BootTime: boot, CurrentTime: boot.Add(time.Hour + 30*time.Second),
		Queries: 1150, NXDomain: 115, ServFail: 3, CacheHits: 300, CacheMisses: 100, RecursClients: 4,
	}
	var s Snapshot
	applyStats(&s, cur, &prev)
	if s.QPS != 5 || s.NXDomainRate != 10 || s.ServFailRate != 0.3 || s.CacheHitRatio != 75 {
		t.Fatalf("got %+v", s)
	}
	if s.UptimeSeconds != 3630 || !s.Running || s.RecursiveClients != 4 {
		t.Fatalf("got %+v", s)
	}

	restarted := cur
	restarted.BootTime = boot.Add(2 * time.Hour)
	restarted.Queries = 10
	var r Snapshot
	applyStats(&r, restarted, &cur)
	if r.QPS != 0 {
		t.Fatalf("rate across restart must be 0, got %v", r.QPS)
	}
}
