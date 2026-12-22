package override

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"bind9-manager/internal/store"
)

// Status is the live state of one override rule.
type Status struct {
	ID           string    `json:"id"`
	Hostname     string    `json:"hostname"`
	MinTTL       uint32    `json:"min_ttl"`
	Enabled      bool      `json:"enabled"`
	State        string    `json:"state"`
	UpstreamTTL  uint32    `json:"upstream_ttl"`
	EffectiveTTL uint32    `json:"effective_ttl"`
	Records      []string  `json:"records"`
	LastResolved time.Time `json:"last_resolved,omitempty"`
	NextRefresh  time.Time `json:"next_refresh,omitempty"`
	Error        string    `json:"error,omitempty"`
}

// Flusher drops a name from named's cache so the next lookup sees the
// upstream's full TTL rather than a partially expired one.
type Flusher interface {
	FlushName(name string, tree bool) error
}

type entry struct {
	rule     store.Override
	timer    *time.Timer
	status   Status
	failures int
	hasEntry bool
	running  bool
	dirty    bool
}

// Engine keeps policy zone entries in sync with override rules.
type Engine struct {
	Resolver   Resolver
	Updater    Updater
	Flusher    Flusher
	ServeStale func() bool
	IsManaged  func(host string) bool
	// StartDelay staggers the first refresh of each rule.
	StartDelay func(i int) time.Duration

	mu      sync.Mutex
	ctx     context.Context
	entries map[string]*entry
}

// Start prepares the engine and removes policy entries left behind by
// rules deleted while the manager was not running.
func (e *Engine) Start(ctx context.Context, rules []*store.Override) {
	e.mu.Lock()
	e.ctx = ctx
	if e.entries == nil {
		e.entries = map[string]*entry{}
	}
	e.mu.Unlock()

	keep := map[string]bool{}
	for _, r := range rules {
		if r.Enabled {
			keep[dns.Fqdn(strings.ToLower(r.Hostname))] = true
		}
	}
	if hosts, err := e.Updater.List(); err != nil {
		slog.Warn("could not list TTL overrides in policy zone", "err", err)
	} else {
		for _, h := range hosts {
			if !keep[h] {
				if err := e.Updater.Remove(h); err != nil {
					slog.Warn("remove orphaned TTL override", "host", h, "err", err)
				}
			}
		}
	}
	e.SetRules(rules)

	go func() {
		<-ctx.Done()
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, en := range e.entries {
			if en.timer != nil {
				en.timer.Stop()
			}
		}
	}()
}

// SetRules reconciles the engine with the stored rules.
func (e *Engine) SetRules(rules []*store.Override) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.entries == nil {
		e.entries = map[string]*entry{}
	}
	seen := map[string]bool{}
	i := 0
	for _, r := range rules {
		seen[r.ID] = true
		en, ok := e.entries[r.ID]
		if !ok {
			en = &entry{rule: *r}
			en.status = Status{ID: r.ID, State: StatePending}
			e.entries[r.ID] = en
		} else if en.rule == *r {
			continue
		} else {
			if en.hasEntry && (en.rule.Hostname != r.Hostname || !r.Enabled) {
				e.removeAsync(en.rule.Hostname)
				en.hasEntry = false
			}
			en.rule = *r
			en.failures = 0
		}
		e.syncStatusLocked(en)
		if !r.Enabled {
			e.stopLocked(en)
			en.status.State = StateDisabled
			en.status.NextRefresh = time.Time{}
			continue
		}
		if en.running {
			en.dirty = true
			continue
		}
		e.scheduleLocked(r.ID, en, e.startDelay(i))
		i++
	}
	for id, en := range e.entries {
		if seen[id] {
			continue
		}
		e.stopLocked(en)
		if en.hasEntry {
			e.removeAsync(en.rule.Hostname)
		}
		delete(e.entries, id)
	}
}

func (e *Engine) startDelay(i int) time.Duration {
	if e.StartDelay != nil {
		return e.StartDelay(i)
	}
	return time.Duration(i) * 200 * time.Millisecond
}

func (e *Engine) removeAsync(host string) {
	host = dns.Fqdn(strings.ToLower(host))
	go func() {
		if err := e.Updater.Remove(host); err != nil {
			slog.Warn("remove TTL override", "host", host, "err", err)
		}
	}()
}

func (e *Engine) syncStatusLocked(en *entry) {
	en.status.ID = en.rule.ID
	en.status.Hostname = en.rule.Hostname
	en.status.MinTTL = en.rule.MinTTL
	en.status.Enabled = en.rule.Enabled
}

func (e *Engine) stopLocked(en *entry) {
	if en.timer != nil {
		en.timer.Stop()
		en.timer = nil
	}
}

func (e *Engine) scheduleLocked(id string, en *entry, d time.Duration) {
	e.stopLocked(en)
	if e.ctx != nil && e.ctx.Err() != nil {
		return
	}
	en.status.NextRefresh = time.Now().Add(d)
	en.timer = time.AfterFunc(d, func() { e.Refresh(id) })
}

// Refresh re-resolves one rule now and reports whether it exists.
func (e *Engine) Refresh(id string) bool {
	e.mu.Lock()
	en, ok := e.entries[id]
	if !ok {
		e.mu.Unlock()
		return false
	}
	if !en.rule.Enabled || en.running {
		e.mu.Unlock()
		return true
	}
	en.running = true
	rule, hasEntry, failures := en.rule, en.hasEntry, en.failures
	ctx := e.ctx
	e.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}

	host := dns.Fqdn(strings.ToLower(rule.Hostname))
	if e.IsManaged != nil && e.IsManaged(host) {
		if hasEntry {
			_ = e.Updater.Remove(host)
		}
		e.mu.Lock()
		en.running, en.hasEntry = false, false
		en.status.State = StateDisabled
		en.status.Error = "hostname is inside a zone managed by this server"
		en.status.NextRefresh = time.Time{}
		e.mu.Unlock()
		return true
	}

	if e.Flusher != nil {
		_ = e.Flusher.FlushName(host, false)
	}
	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	ans, resolveErr := e.Resolver.Resolve(rctx, host)
	cancel()
	serveStale := e.ServeStale != nil && e.ServeStale()
	d := Decide(ans, resolveErr, rule.MinTTL, serveStale, hasEntry, failures)

	var applyErr error
	switch d.Action {
	case ActionWrite:
		applyErr = e.Updater.Replace(host, d.Records)
	case ActionRemove:
		if hasEntry || d.State == StatePassthrough {
			applyErr = e.Updater.Remove(host)
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	en.running = false
	if cur, ok := e.entries[id]; !ok || cur != en {
		if d.Action == ActionWrite && applyErr == nil {
			e.removeAsync(host)
		}
		return true
	}
	st := &en.status
	st.LastResolved = time.Now()
	st.Error = ""
	st.State = d.State
	next := d.Next
	switch {
	case applyErr != nil:
		en.failures++
		st.State, st.Error = StateError, applyErr.Error()
		next = Backoff(en.failures)
	case resolveErr != nil:
		en.failures++
		st.Error = resolveErr.Error()
	default:
		en.failures = 0
		st.UpstreamTTL = ans.MinTTL
		st.Records = describe(ans.Records)
	}
	if applyErr == nil {
		switch d.Action {
		case ActionWrite:
			en.hasEntry = true
			st.EffectiveTTL = d.TTL
		case ActionRemove:
			en.hasEntry = false
			st.EffectiveTTL = ans.MinTTL
		}
	}
	if next <= 0 {
		next = minBackoff
	}
	if en.dirty {
		en.dirty = false
		next = 0
	}
	e.scheduleLocked(id, en, next)
	return true
}

// RefreshAll re-resolves every enabled rule in the background.
func (e *Engine) RefreshAll() {
	e.RefreshMatching("", true)
}

// RefreshMatching re-resolves rules for name, or below it when tree is
// set. An empty name matches everything.
func (e *Engine) RefreshMatching(name string, tree bool) {
	name = strings.ToLower(name)
	e.mu.Lock()
	var ids []string
	for id, en := range e.entries {
		host := dns.Fqdn(strings.ToLower(en.rule.Hostname))
		if name == "" || host == name || tree && strings.HasSuffix(host, "."+name) {
			ids = append(ids, id)
		}
	}
	e.mu.Unlock()
	for _, id := range ids {
		go e.Refresh(id)
	}
}

// Statuses returns the state of every rule, sorted by hostname.
func (e *Engine) Statuses() []Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Status, 0, len(e.entries))
	for _, en := range e.entries {
		s := en.status
		s.Records = append([]string(nil), s.Records...)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hostname < out[j].Hostname })
	return out
}

func describe(rrs []dns.RR) []string {
	out := make([]string, 0, len(rrs))
	for _, rr := range rrs {
		switch v := rr.(type) {
		case *dns.A:
			out = append(out, "A "+v.A.String())
		case *dns.AAAA:
			out = append(out, "AAAA "+v.AAAA.String())
		default:
			out = append(out, rr.String())
		}
	}
	return out
}
