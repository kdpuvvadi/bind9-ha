package querylog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	cases := []struct {
		line string
		want Entry
	}{
		{
			"2026-12-22T05:13:34.123Z client @0x7f8a1c0b2d68 192.168.1.10#53211 (google.com): query: google.com IN A +E(0)K (192.168.1.2)",
			Entry{Client: "192.168.1.10", Name: "google.com", Type: "A", Flags: "+E(0)K"},
		},
		{
			"2026-12-22T05:13:35Z client @0x1 fd00::5#4000 (x.home.lan): view _default: query: x.home.lan IN AAAA -E(0)DC (fd00::1)",
			Entry{Client: "fd00::5", Name: "x.home.lan", Type: "AAAA", Flags: "-E(0)DC"},
		},
		{
			"22-Dec-2026 10:43:34.000 client 10.0.0.2#1234: query: example.org IN MX + (10.0.0.1)",
			Entry{Client: "10.0.0.2", Name: "example.org", Type: "MX", Flags: "+"},
		},
	}
	for _, c := range cases {
		got, ok := ParseLine(c.line)
		if !ok {
			t.Fatalf("no match: %s", c.line)
		}
		if got.Client != c.want.Client || got.Name != c.want.Name || got.Type != c.want.Type || got.Flags != c.want.Flags || got.Time.IsZero() {
			t.Errorf("%s:\n got %+v", c.line, got)
		}
	}
	if _, ok := ParseLine("22-Dec-2026 10:43:34.000 general: info: running"); ok {
		t.Fatal("non-query line parsed")
	}
}

func TestSearchNewestFirstAcrossDays(t *testing.T) {
	l := &Log{Dir: t.TempDir()}
	t.Cleanup(l.Close)
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	for i := 0; i < 30; i++ {
		ts := base.Add(time.Duration(i) * 4 * time.Hour) // spans several days
		typ := "A"
		if i%3 == 0 {
			typ = "AAAA"
		}
		l.Append(Entry{Time: ts.UTC(), Client: fmt.Sprintf("10.0.0.%d", i%2+1), Name: fmt.Sprintf("host%d.example.com", i), Type: typ})
	}
	if u := l.Usage(); u.Days < 5 {
		t.Fatalf("expected several day files, got %+v", u)
	}

	res, err := l.Search(Filter{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 5 || !res.More || res.Entries[0].Name != "host29.example.com" || res.Entries[4].Name != "host25.example.com" {
		t.Fatalf("page 1: %+v", res)
	}
	res2, _ := l.Search(Filter{Limit: 5, Before: res.Entries[4].Time})
	if res2.Entries[0].Name != "host24.example.com" {
		t.Fatalf("page 2: %+v", res2.Entries)
	}
	all, _ := l.Search(Filter{Limit: 1000, Type: "aaaa", Client: "10.0.0.1"})
	for _, e := range all.Entries {
		if e.Type != "AAAA" || e.Client != "10.0.0.1" {
			t.Fatalf("filter leak: %+v", e)
		}
	}
	if len(all.Entries) != 5 || all.More {
		t.Fatalf("filtered count: %d", len(all.Entries))
	}
	s, _ := l.Search(Filter{Search: "HOST1"})
	if len(s.Entries) != 11 { // host1, host10..host19
		t.Fatalf("search count: %d", len(s.Entries))
	}
}

func TestRetentionPrunes(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.Local)
	for d := 0; d < 10; d++ {
		day := now.AddDate(0, 0, -d).Format(dayLayout)
		os.WriteFile(filepath.Join(dir, day+".log"), []byte("x\n"), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o644)
	l := &Log{Dir: dir, Now: func() time.Time { return now }}
	l.SetRetention(3)
	days := l.days()
	if len(days) != 3 || days[0] != "2026-12-22" || days[2] != "2026-12-20" {
		t.Fatalf("kept %v", days)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatal("pruned an unrelated file")
	}
	if err := l.Clear(); err != nil || len(l.days()) != 0 {
		t.Fatalf("clear: %v %v", err, l.days())
	}
}

func TestTailFollowsAppendAndRotation(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "queries.log")
	os.WriteFile(src, []byte("2026-12-22T05:00:00Z client 10.0.0.9#1: query: old.example IN A + (x)\n"), 0o644)

	l := &Log{Source: src, Dir: filepath.Join(dir, "out"), Poll: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	time.Sleep(60 * time.Millisecond)

	appendLine := func(name string) {
		f, _ := os.OpenFile(src, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
		fmt.Fprintf(f, "%s client 10.0.0.9#1: query: %s IN A + (x)\n", time.Now().UTC().Format(time.RFC3339Nano), name)
		f.Close()
	}
	appendLine("one.example")
	time.Sleep(60 * time.Millisecond)
	os.Rename(src, src+".0")
	appendLine("two.example") // new file at the original path
	waitFor(t, func() bool {
		r, _ := l.Search(Filter{})
		return len(r.Entries) == 2
	})
	cancel()
	<-done

	r, _ := l.Search(Filter{})
	if r.Entries[0].Name != "two.example" || r.Entries[1].Name != "one.example" {
		t.Fatalf("got %+v (pre-start lines must be skipped)", r.Entries)
	}
}

func TestTailReadsFileCreatedAfterStart(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "queries.log")
	l := &Log{Source: src, Dir: filepath.Join(dir, "out"), Poll: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	time.Sleep(60 * time.Millisecond)

	line := fmt.Sprintf("%s client 10.0.0.9#1: query: first.example IN A + (x)\n", time.Now().UTC().Format(time.RFC3339Nano))
	os.WriteFile(src, []byte(line), 0o644)
	waitFor(t, func() bool {
		r, _ := l.Search(Filter{})
		return len(r.Entries) == 1 && r.Entries[0].Name == "first.example"
	})
	cancel()
	<-done
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out")
}
