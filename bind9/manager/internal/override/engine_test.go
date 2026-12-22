package override

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"bind9-manager/internal/store"
)

type fakeResolver struct {
	mu  sync.Mutex
	ans map[string]Answer
	err error
}

func (f *fakeResolver) Resolve(_ context.Context, host string) (Answer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return Answer{}, f.err
	}
	return f.ans[host], nil
}

type fakeUpdater struct {
	mu      sync.Mutex
	entries map[string][]dns.RR
	listed  []string
}

func (f *fakeUpdater) Replace(host string, rrs []dns.RR) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries[host] = rrs
	return nil
}
func (f *fakeUpdater) Remove(host string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.entries, host)
	return nil
}
func (f *fakeUpdater) List() ([]string, error) { return f.listed, nil }
func (f *fakeUpdater) get(host string) []dns.RR {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.entries[host]
}

func newEngine() (*Engine, *fakeResolver, *fakeUpdater) {
	res := &fakeResolver{ans: map[string]Answer{
		"short.test.": {Records: []dns.RR{rr("short.test. 300 IN A 192.0.2.1")}, MinTTL: 300},
		"long.test.":  {Records: []dns.RR{rr("long.test. 86400 IN A 192.0.2.2")}, MinTTL: 86400},
	}}
	up := &fakeUpdater{entries: map[string][]dns.RR{"orphan.test.": nil}, listed: []string{"orphan.test."}}
	e := &Engine{
		Resolver:   res,
		Updater:    up,
		ServeStale: func() bool { return true },
		IsManaged:  func(h string) bool { return h == "nas.home.lan." },
		StartDelay: func(int) time.Duration { return time.Hour },
	}
	return e, res, up
}

func TestEngineLifecycle(t *testing.T) {
	e, res, up := newEngine()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rules := []*store.Override{
		{ID: "s", Hostname: "short.test", MinTTL: 3600, Enabled: true},
		{ID: "l", Hostname: "long.test", MinTTL: 3600, Enabled: true},
		{ID: "m", Hostname: "nas.home.lan", MinTTL: 3600, Enabled: true},
	}
	e.Start(ctx, rules)
	if _, ok := up.entries["orphan.test."]; ok {
		t.Fatal("orphaned entry must be removed on start")
	}

	for _, id := range []string{"s", "l", "m"} {
		e.Refresh(id)
	}
	if got := up.get("short.test."); len(got) != 1 || got[0].Header().Ttl != 3600 {
		t.Fatalf("short TTL not overridden: %v", got)
	}
	if up.get("long.test.") != nil {
		t.Fatal("long TTL must pass through")
	}
	st := map[string]Status{}
	for _, s := range e.Statuses() {
		st[s.ID] = s
	}
	if st["s"].State != StateOverride || st["s"].EffectiveTTL != 3600 || st["s"].UpstreamTTL != 300 {
		t.Fatalf("short status: %+v", st["s"])
	}
	if st["l"].State != StatePassthrough || st["m"].State != StateDisabled {
		t.Fatalf("statuses: %+v %+v", st["l"], st["m"])
	}
	if next := time.Until(st["s"].NextRefresh); next < 59*time.Minute || next > time.Hour {
		t.Fatalf("next refresh should be at override expiry, got %v", next)
	}

	res.err = errors.New("upstream down")
	e.Refresh("s")
	if up.get("short.test.") == nil {
		t.Fatal("serve-stale must keep the entry when upstream fails")
	}
	for _, s := range e.Statuses() {
		if s.ID == "s" && (s.State != StateStale || s.Error == "") {
			t.Fatalf("expected stale state with error: %+v", s)
		}
	}
	res.err = nil

	e.SetRules(rules[1:])
	deadline := time.Now().Add(2 * time.Second)
	for up.get("short.test.") != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if up.get("short.test.") != nil {
		t.Fatal("deleted rule must remove its entry")
	}
	if len(e.Statuses()) != 2 {
		t.Fatal("deleted rule must disappear from statuses")
	}
}

func TestEngineDisableRemovesEntry(t *testing.T) {
	e, _, up := newEngine()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rule := &store.Override{ID: "s", Hostname: "short.test", MinTTL: 3600, Enabled: true}
	e.Start(ctx, []*store.Override{rule})
	e.Refresh("s")
	disabled := *rule
	disabled.Enabled = false
	e.SetRules([]*store.Override{&disabled})
	deadline := time.Now().Add(2 * time.Second)
	for up.get("short.test.") != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if up.get("short.test.") != nil {
		t.Fatal("disabled rule must remove its entry")
	}
	if e.Statuses()[0].State != StateDisabled {
		t.Fatal("expected disabled state")
	}
}
