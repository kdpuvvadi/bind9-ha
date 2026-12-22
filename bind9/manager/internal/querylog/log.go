package querylog

import (
	"bufio"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const dayLayout = "2006-01-02"

// Log writes entries into one file per day and keeps the last
// RetentionDays of them.
type Log struct {
	Dir string // daily files, named YYYY-MM-DD.log
	Now func() time.Time

	mu        sync.Mutex
	retention int
	out       *os.File
	outW      *bufio.Writer
	outDay    string
	lastPrune time.Time
}

func (l *Log) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// SetRetention changes how many days are kept and prunes immediately.
func (l *Log) SetRetention(days int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.retention = days
	l.pruneLocked()
}

// Run flushes buffered entries every second and prunes old days hourly
// until ctx ends.
func (l *Log) Run(ctx context.Context) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		slog.Error("query log dir", "err", err)
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			l.Close()
			return
		case <-tick.C:
		}
		l.mu.Lock()
		l.flushLocked()
		if l.now().Sub(l.lastPrune) > time.Hour {
			l.pruneLocked()
		}
		l.mu.Unlock()
	}
}

// Append records an entry. It is buffered until the next flush; Search
// and Usage flush first.
func (l *Log) Append(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.appendLocked(e)
}

func (l *Log) appendLocked(e Entry) {
	day := e.Time.In(time.Local).Format(dayLayout)
	if day != l.outDay {
		l.closeLocked()
		if err := os.MkdirAll(l.Dir, 0o755); err != nil {
			slog.Error("query log dir", "err", err)
			return
		}
		f, err := os.OpenFile(filepath.Join(l.Dir, day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			slog.Error("open query log", "err", err)
			return
		}
		l.out, l.outW, l.outDay = f, bufio.NewWriter(f), day
		l.pruneLocked()
	}
	_, _ = l.outW.WriteString(encode(e))
}

// Close flushes and closes the current day file.
func (l *Log) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked()
}

func (l *Log) flushLocked() {
	if l.outW != nil {
		_ = l.outW.Flush()
	}
}

func (l *Log) closeLocked() {
	l.flushLocked()
	if l.out != nil {
		l.out.Close()
	}
	l.out, l.outW, l.outDay = nil, nil, ""
}

// days lists stored day files, newest first.
func (l *Log) days() []string {
	ents, err := os.ReadDir(l.Dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		name := e.Name()
		if day, ok := strings.CutSuffix(name, ".log"); ok && !e.IsDir() {
			if _, err := time.Parse(dayLayout, day); err == nil {
				out = append(out, day)
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func (l *Log) pruneLocked() {
	l.lastPrune = l.now()
	if l.retention <= 0 {
		return
	}
	cutoff := l.now().In(time.Local).AddDate(0, 0, -(l.retention - 1)).Format(dayLayout)
	for _, day := range l.days() {
		if day < cutoff {
			if day == l.outDay {
				l.closeLocked()
			}
			if err := os.Remove(filepath.Join(l.Dir, day+".log")); err == nil {
				slog.Info("pruned query log", "day", day)
			}
		}
	}
}

// Clear deletes every stored day.
func (l *Log) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked()
	for _, day := range l.days() {
		if err := os.Remove(filepath.Join(l.Dir, day+".log")); err != nil {
			return err
		}
	}
	return nil
}

// Usage describes stored query logs.
type Usage struct {
	Days   int    `json:"days"`
	Bytes  int64  `json:"bytes"`
	Oldest string `json:"oldest,omitempty"`
}

// Usage reports how much is stored.
func (l *Log) Usage() Usage {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
	days := l.days()
	u := Usage{Days: len(days)}
	for _, d := range days {
		if st, err := os.Stat(filepath.Join(l.Dir, d+".log")); err == nil {
			u.Bytes += st.Size()
		}
	}
	if len(days) > 0 {
		u.Oldest = days[len(days)-1]
	}
	return u
}

// Filter selects entries for Search. Empty fields match everything.
type Filter struct {
	Search string    // substring of name, client or an answer
	Client string    // exact client address
	Type   string    // exact query type
	Rcode  string    // response code, or "cached" for answers from cache
	Before time.Time // only entries strictly older (pagination cursor)
	Limit  int
}

// Result is a page of entries, newest first.
type Result struct {
	Entries []Entry `json:"entries"`
	More    bool    `json:"more"`
}

func (f Filter) match(e Entry) bool {
	if !f.Before.IsZero() && !e.Time.Before(f.Before) {
		return false
	}
	if f.Client != "" && e.Client != f.Client {
		return false
	}
	if f.Type != "" && !strings.EqualFold(e.Type, f.Type) {
		return false
	}
	switch {
	case f.Rcode == "":
	case strings.EqualFold(f.Rcode, "cached"):
		if e.Source != "cache" {
			return false
		}
	case !strings.EqualFold(e.Rcode, f.Rcode):
		return false
	}
	if f.Search != "" {
		q := strings.ToLower(f.Search)
		if !strings.Contains(strings.ToLower(e.Name), q) && !strings.Contains(e.Client, q) && !answersContain(e.Answers, q) {
			return false
		}
	}
	return true
}

func answersContain(answers []Answer, q string) bool {
	for _, a := range answers {
		if strings.Contains(strings.ToLower(a.Value), q) {
			return true
		}
	}
	return false
}

// Search returns the newest entries matching f.
func (l *Log) Search(f Filter) (Result, error) {
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	l.mu.Lock()
	l.flushLocked()
	days := l.days()
	l.mu.Unlock()

	want := f.Limit + 1
	var newest []Entry // chronological, newest at the end
	for _, day := range days {
		if !f.Before.IsZero() && day > f.Before.In(time.Local).Format(dayLayout) {
			continue
		}
		matches, err := scanDay(filepath.Join(l.Dir, day+".log"), f, want-len(newest))
		if err != nil {
			return Result{}, err
		}
		newest = append(matches, newest...)
		if len(newest) >= want {
			break
		}
	}
	// Entries are written when named answers, so queries that took longer
	// can land after newer ones.
	sort.SliceStable(newest, func(i, j int) bool { return newest[i].Time.Before(newest[j].Time) })
	res := Result{Entries: make([]Entry, 0, f.Limit)}
	for i := len(newest) - 1; i >= 0 && len(res.Entries) < f.Limit; i-- {
		res.Entries = append(res.Entries, newest[i])
	}
	res.More = len(newest) > f.Limit
	return res, nil
}

// scanDay returns the last n matching entries of one day file, in order.
func scanDay(path string, f Filter, n int) ([]Entry, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	ring := make([]Entry, 0, n)
	start := 0
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		e, ok := decode(sc.Text())
		if !ok || !f.match(e) {
			continue
		}
		if len(ring) < n {
			ring = append(ring, e)
		} else {
			ring[start] = e
			start = (start + 1) % n
		}
	}
	return append(ring[start:], ring[:start]...), sc.Err()
}
