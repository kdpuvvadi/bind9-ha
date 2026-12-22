package monitor

import (
	"path/filepath"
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
	applyStats(&s, cur, &prev, countersOf(cur))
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
	applyStats(&r, restarted, &cur, countersOf(restarted))
	if r.QPS != 0 {
		t.Fatalf("rate across restart must be 0, got %v", r.QPS)
	}
}

func TestTotalsSurviveRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	boot1 := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	now := boot1.Add(time.Hour)

	tot := &Totals{Path: path}
	tot.Observe(bind.Stats{BootTime: boot1, Queries: 100, NXDomain: 10}, now)
	got, since := tot.Observe(bind.Stats{BootTime: boot1, Queries: 300, NXDomain: 30}, now)
	if got.Queries != 300 || !since.Equal(boot1) {
		t.Fatalf("first run: %+v since %v", got, since)
	}

	// The manager restarts too: a fresh Totals reads the file.
	tot = &Totals{Path: path}
	boot2 := boot1.Add(2 * time.Hour)
	got, _ = tot.Observe(bind.Stats{BootTime: boot2, Queries: 5, NXDomain: 1}, boot2.Add(time.Minute))
	if got.Queries != 305 || got.NXDomain != 31 {
		t.Fatalf("after restart: %+v", got)
	}

	tot.Reset(boot2.Add(2 * time.Minute))
	got, since = tot.Observe(bind.Stats{BootTime: boot2, Queries: 25}, boot2.Add(3*time.Minute))
	if got.Queries != 20 || !since.Equal(boot2.Add(2*time.Minute)) {
		t.Fatalf("after reset: %+v since %v", got, since)
	}
	boot3 := boot2.Add(time.Hour)
	got, _ = (&Totals{Path: path}).Observe(bind.Stats{BootTime: boot3, Queries: 7}, boot3)
	if got.Queries != 27 {
		t.Fatalf("restart after reset: %+v", got)
	}
}
