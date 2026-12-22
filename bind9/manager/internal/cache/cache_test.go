package cache

import (
	"os"
	"path/filepath"
	"testing"
)

type fakeRNDC struct {
	path    string
	flushed []string
}

func (f *fakeRNDC) Flush() error { f.flushed = append(f.flushed, "*"); return nil }
func (f *fakeRNDC) FlushName(name string, tree bool) error {
	if tree {
		name = "tree:" + name
	}
	f.flushed = append(f.flushed, name)
	return nil
}
func (f *fakeRNDC) DumpCache() error { return os.WriteFile(f.path, []byte(sampleDump), 0o644) }

func TestControllerFlushAndSearch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache_dump.db")
	r := &fakeRNDC{path: path}
	var after []string
	c := &Controller{RNDC: r, DumpPath: path, AfterFlush: func(n string, tree bool) { after = append(after, n) }}

	if err := c.FlushAll(); err != nil {
		t.Fatal(err)
	}
	if err := c.Flush("Google.com", true); err != nil {
		t.Fatal(err)
	}
	if err := c.Flush("bad name!", false); err == nil {
		t.Fatal("expected invalid name error")
	}
	if len(r.flushed) != 2 || r.flushed[1] != "tree:google.com." || len(after) != 2 || after[1] != "google.com." {
		t.Fatalf("flushed %v after %v", r.flushed, after)
	}

	res, err := c.Search("example", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 3 {
		t.Fatalf("search: %+v", res.Entries)
	}
}
