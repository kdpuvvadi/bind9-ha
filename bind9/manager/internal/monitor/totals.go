package monitor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"bind9-manager/internal/bind"
)

// Counters are the cumulative statistics kept across named restarts.
type Counters struct {
	Queries     uint64 `json:"queries"`
	Success     uint64 `json:"success"`
	NXDomain    uint64 `json:"nxdomain"`
	ServFail    uint64 `json:"servfail"`
	CacheHits   uint64 `json:"cache_hits"`
	CacheMisses uint64 `json:"cache_misses"`
}

func countersOf(s bind.Stats) Counters {
	return Counters{s.Queries, s.Success, s.NXDomain, s.ServFail, s.CacheHits, s.CacheMisses}
}

func (c Counters) plus(o Counters) Counters {
	return Counters{c.Queries + o.Queries, c.Success + o.Success, c.NXDomain + o.NXDomain,
		c.ServFail + o.ServFail, c.CacheHits + o.CacheHits, c.CacheMisses + o.CacheMisses}
}

func (c Counters) minus(o Counters) Counters {
	sub := func(a, b uint64) uint64 {
		if b > a {
			return 0
		}
		return a - b
	}
	return Counters{sub(c.Queries, o.Queries), sub(c.Success, o.Success), sub(c.NXDomain, o.NXDomain),
		sub(c.ServFail, o.ServFail), sub(c.CacheHits, o.CacheHits), sub(c.CacheMisses, o.CacheMisses)}
}

// totalsState is persisted. Totals = Base + Last - Skip, where Last is the
// current named run's counters and Skip is what that run had counted when
// the totals were last reset.
type totalsState struct {
	BootTime time.Time `json:"boot_time"`
	Last     Counters  `json:"last"`
	Skip     Counters  `json:"skip"`
	Base     Counters  `json:"base"`
	Since    time.Time `json:"since"`
}

// Totals accumulates named's counters across restarts in a JSON file.
type Totals struct {
	Path string

	mu     sync.Mutex
	loaded bool
	st     totalsState
}

func (t *Totals) loadLocked() {
	if t.loaded {
		return
	}
	t.loaded = true
	if b, err := os.ReadFile(t.Path); err == nil {
		_ = json.Unmarshal(b, &t.st)
	}
}

func (t *Totals) saveLocked() {
	b, err := json.Marshal(t.st)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(t.Path), ".stats-*.json")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return
	}
	tmp.Close()
	_ = os.Rename(tmp.Name(), t.Path)
}

// Observe folds a statistics sample in and returns the cumulative totals and
// when counting started.
func (t *Totals) Observe(s bind.Stats, now time.Time) (Counters, time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	cur := countersOf(s)
	changed := false
	if t.st.Since.IsZero() {
		t.st.Since = now
		if !s.BootTime.IsZero() && s.BootTime.Before(now) {
			t.st.Since = s.BootTime
		}
		changed = true
	}
	if !t.st.BootTime.Equal(s.BootTime) || cur.Queries < t.st.Last.Queries {
		if !t.st.BootTime.IsZero() {
			t.st.Base = t.st.Base.plus(t.st.Last.minus(t.st.Skip))
		}
		t.st.Skip = Counters{}
		t.st.BootTime = s.BootTime
		changed = true
	}
	if cur != t.st.Last {
		t.st.Last = cur
		changed = true
	}
	if changed {
		t.saveLocked()
	}
	return t.st.Base.plus(t.st.Last.minus(t.st.Skip)), t.st.Since
}

// Reset zeroes the totals from now on.
func (t *Totals) Reset(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loadLocked()
	t.st.Base = Counters{}
	t.st.Skip = t.st.Last
	t.st.Since = now
	t.saveLocked()
}
