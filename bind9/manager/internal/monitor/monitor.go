// Package monitor periodically collects server health and statistics into
// a snapshot used by the status API and the Home Assistant sensors.
package monitor

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"time"

	"bind9-manager/internal/bind"
	"bind9-manager/internal/override"
	"bind9-manager/internal/store"
	"bind9-manager/internal/upstream"
)

// ZoneInfo summarizes a zone for sensors.
type ZoneInfo struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Records int    `json:"records"`
}

// Snapshot is the combined server state at one point in time.
type Snapshot struct {
	Time             time.Time         `json:"time"`
	Running          bool              `json:"running"`
	Error            string            `json:"error,omitempty"`
	Version          string            `json:"version"`
	BootTime         time.Time         `json:"boot_time"`
	UptimeSeconds    int64             `json:"uptime_seconds"`
	QueriesTotal     uint64            `json:"queries_total"`
	StatsSince       time.Time         `json:"stats_since"`
	QPS              float64           `json:"queries_per_second"`
	NXDomainRate     float64           `json:"nxdomain_rate"`
	ServFailRate     float64           `json:"servfail_rate"`
	CacheHitRatio    float64           `json:"cache_hit_ratio"`
	CacheBytes       uint64            `json:"cache_bytes"`
	CacheRRsets      uint64            `json:"cache_rrsets"`
	RecursiveClients uint64            `json:"recursive_clients"`
	Mode             string            `json:"mode"`
	Upstreams        []upstream.Result `json:"upstreams"`
	HealthyUpstreams int               `json:"healthy_upstreams"`
	Zones            []ZoneInfo        `json:"zones"`
	Overrides        []override.Status `json:"overrides"`
	ActiveOverrides  int               `json:"active_overrides"`
}

// Monitor collects snapshots on an interval.
type Monitor struct {
	StatsURL    string
	Forwarders  []string
	ForwardOnly bool
	Store       *store.Store
	Overrides   interface{ Statuses() []override.Status }
	Interval    time.Duration
	// Totals, if set, keeps counters across named restarts.
	Totals *Totals

	mu        sync.Mutex
	last      Snapshot
	prev      *bind.Stats
	listeners []func(Snapshot)
}

// OnSnapshot registers a callback for every collected snapshot.
func (m *Monitor) OnSnapshot(fn func(Snapshot)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeners = append(m.listeners, fn)
}

// Last returns the most recent snapshot.
func (m *Monitor) Last() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// Run collects until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) {
	interval := m.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if m.Totals != nil {
		go m.trackTotals(ctx)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		m.Collect(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// trackTotals samples counters more often than full snapshots so that little
// is lost when named stops, plus once more on shutdown.
func (m *Monitor) trackTotals(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	sample := func(ctx context.Context) {
		if s, err := bind.FetchStats(ctx, m.StatsURL); err == nil {
			m.Totals.Observe(s, time.Now())
		}
	}
	for {
		select {
		case <-ctx.Done():
			final, cancel := context.WithTimeout(context.Background(), time.Second)
			sample(final)
			cancel()
			return
		case <-t.C:
			sample(ctx)
		}
	}
}

// ResetTotals zeroes the cumulative counters.
func (m *Monitor) ResetTotals() {
	if m.Totals != nil {
		m.Totals.Reset(time.Now())
	}
}

// Collect gathers a fresh snapshot, stores it and notifies listeners.
func (m *Monitor) Collect(ctx context.Context) Snapshot {
	snap := Snapshot{Time: time.Now(), Mode: "recursive"}
	if len(m.Forwarders) > 0 {
		snap.Mode = "forward first"
		if m.ForwardOnly {
			snap.Mode = "forward only"
		}
	}

	stats, err := bind.FetchStats(ctx, m.StatsURL)
	m.mu.Lock()
	prev := m.prev
	if err == nil {
		m.prev = &stats
	}
	m.mu.Unlock()
	if err != nil {
		snap.Error = err.Error()
		slog.Debug("statistics channel unavailable", "err", err)
	} else {
		totals, since := countersOf(stats), stats.BootTime
		if m.Totals != nil {
			totals, since = m.Totals.Observe(stats, time.Now())
		}
		applyStats(&snap, stats, prev, totals)
		snap.StatsSince = since
	}

	snap.Upstreams = upstream.ProbeAll(ctx, m.Forwarders, 2*time.Second)
	for _, u := range snap.Upstreams {
		if u.Up {
			snap.HealthyUpstreams++
		}
	}
	if m.Store != nil {
		for _, z := range m.Store.Snapshot().Zones {
			snap.Zones = append(snap.Zones, ZoneInfo{Name: z.Name, Kind: z.Kind, Records: len(z.Records)})
		}
	}
	if m.Overrides != nil {
		snap.Overrides = m.Overrides.Statuses()
		for _, o := range snap.Overrides {
			if o.State == override.StateOverride || o.State == override.StateStale {
				snap.ActiveOverrides++
			}
		}
	}

	m.mu.Lock()
	m.last = snap
	listeners := append([]func(Snapshot){}, m.listeners...)
	m.mu.Unlock()
	for _, l := range listeners {
		l(snap)
	}
	return snap
}

// applyStats fills cumulative counters and ratios from totals, and the query
// rate (since the previous sample) from the raw named counters.
func applyStats(snap *Snapshot, s bind.Stats, prev *bind.Stats, t Counters) {
	snap.Running = true
	snap.Version = s.Version
	snap.BootTime = s.BootTime
	snap.UptimeSeconds = int64(s.CurrentTime.Sub(s.BootTime).Seconds())
	snap.QueriesTotal = t.Queries
	snap.RecursiveClients = s.RecursClients
	snap.CacheBytes = s.CacheBytes
	snap.CacheRRsets = s.CacheRRsets
	snap.NXDomainRate = percent(t.NXDomain, t.Queries)
	snap.ServFailRate = percent(t.ServFail, t.Queries)
	snap.CacheHitRatio = percent(t.CacheHits, t.CacheHits+t.CacheMisses)
	if prev != nil && s.BootTime.Equal(prev.BootTime) && s.Queries >= prev.Queries {
		if dt := s.CurrentTime.Sub(prev.CurrentTime).Seconds(); dt > 0 {
			snap.QPS = round(float64(s.Queries-prev.Queries)/dt, 2)
		}
	}
}

func percent(n, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return round(float64(n)*100/float64(total), 1)
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}
