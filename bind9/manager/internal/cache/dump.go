// Package cache wraps named's resolver cache: flushing and searching a
// cache dump.
package cache

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// Entry is one cached record from a cache dump.
type Entry struct {
	Name     string `json:"name"`
	TTL      uint32 `json:"ttl"`
	Type     string `json:"type"`
	Data     string `json:"data"`
	Negative bool   `json:"negative"`
	Stale    bool   `json:"stale"`
}

// ParseDump reads a `rndc dumpdb -cache` file and returns entries whose
// owner name contains query (case-insensitive), up to limit. It also
// reports whether more matches were available.
func ParseDump(r io.Reader, query string, limit int) ([]Entry, bool) {
	query = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(query), "."))
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)

	var out []Entry
	owner := ""
	stale := false
	inCache := true
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			continue
		case strings.HasPrefix(trimmed, ";"):
			lower := strings.ToLower(trimmed)
			if strings.Contains(lower, "address database dump") || strings.Contains(lower, "bad cache") || strings.Contains(lower, "servfail cache") {
				inCache = false
			} else if strings.Contains(lower, "cache dump of view") {
				inCache = true
			}
			stale = strings.Contains(lower, "stale")
			continue
		case strings.HasPrefix(trimmed, "$"):
			continue
		}
		if !inCache {
			continue
		}
		fields := strings.Fields(line)
		if line[0] != ' ' && line[0] != '\t' {
			owner, fields = fields[0], fields[1:]
		}
		e, ok := parseFields(owner, fields)
		if !ok {
			continue
		}
		e.Stale = stale
		stale = false
		if query != "" && !strings.Contains(strings.ToLower(e.Name), query) {
			continue
		}
		if len(out) >= limit {
			return out, true
		}
		out = append(out, e)
	}
	return out, false
}

func parseFields(owner string, f []string) (Entry, bool) {
	if owner == "" || len(f) < 2 {
		return Entry{}, false
	}
	ttl, err := strconv.ParseUint(f[0], 10, 32)
	if err != nil {
		return Entry{}, false
	}
	f = f[1:]
	if len(f) > 1 && (f[0] == "IN" || f[0] == "CH") {
		f = f[1:]
	}
	e := Entry{Name: owner, TTL: uint32(ttl), Type: f[0]}
	if strings.HasPrefix(e.Type, `\-`) {
		e.Negative = true
		e.Type = strings.TrimPrefix(e.Type, `\-`)
	}
	data := strings.Join(f[1:], " ")
	if i := strings.Index(data, ";-$"); i >= 0 {
		data = strings.TrimSpace(data[i+2:])
	}
	e.Data = data
	return e, true
}
