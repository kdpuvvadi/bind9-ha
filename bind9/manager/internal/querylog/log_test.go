package querylog

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestEncodeDecode(t *testing.T) {
	e := Entry{
		Time: time.Date(2026, 12, 22, 5, 13, 34, 123e6, time.UTC), Client: "10.0.0.5", Name: "amazon.in", Type: "A",
		Flags: "+E", Protocol: "doh", Rcode: "NOERROR", ElapsedUS: 14000, Source: "forwarder", Upstream: "tls://1.1.1.1",
		Answers: []Answer{{Type: "A", Value: "3.253.170.100", TTL: 2400}}, ClientName: "pve.home.lan",
	}
	got, ok := decode(strings.TrimSuffix(encode(e), "\n"))
	e.ClientName = "" // not stored
	if !ok || !reflect.DeepEqual(got, e) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, e)
	}
	old, ok := decode("2026-12-22T05:00:00Z\t10.0.0.9\told.example\tA\t+E(0)K")
	if !ok || old.Name != "old.example" || old.Flags != "+E(0)K" || old.Rcode != "" {
		t.Fatalf("earlier format: %+v %v", old, ok)
	}
	if _, ok := decode("{not json"); ok {
		t.Fatal("bad line decoded")
	}
}

func TestSearchResponseFilters(t *testing.T) {
	l := &Log{Dir: t.TempDir()}
	t.Cleanup(l.Close)
	now := time.Now().UTC()
	l.Append(Entry{Time: now.Add(-3 * time.Second), Client: "10.0.0.1", Name: "a.example", Type: "A", Rcode: "NOERROR", Source: "cache",
		Answers: []Answer{{Type: "A", Value: "192.0.2.7", TTL: 60}}})
	l.Append(Entry{Time: now.Add(-2 * time.Second), Client: "10.0.0.1", Name: "b.example", Type: "A", Rcode: "NXDOMAIN", Source: "forwarder"})
	l.Append(Entry{Time: now.Add(-time.Second), Client: "10.0.0.1", Name: "c.example", Type: "A", Rcode: "NOERROR", Source: "forwarder"})

	names := func(f Filter) []string {
		r, err := l.Search(f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range r.Entries {
			out = append(out, e.Name)
		}
		return out
	}
	if got := names(Filter{Rcode: "nxdomain"}); !reflect.DeepEqual(got, []string{"b.example"}) {
		t.Errorf("rcode filter: %v", got)
	}
	if got := names(Filter{Rcode: "cached"}); !reflect.DeepEqual(got, []string{"a.example"}) {
		t.Errorf("cached filter: %v", got)
	}
	if got := names(Filter{Search: "192.0.2.7"}); !reflect.DeepEqual(got, []string{"a.example"}) {
		t.Errorf("answer search: %v", got)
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
