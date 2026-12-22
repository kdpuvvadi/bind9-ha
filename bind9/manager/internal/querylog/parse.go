// Package querylog tails named's query log into daily files under /data,
// prunes them by age and serves searches for the UI.
package querylog

import (
	"regexp"
	"strings"
	"time"
)

// Entry is one logged query.
type Entry struct {
	Time   time.Time `json:"time"`
	Client string    `json:"client"`
	Name   string    `json:"name"`
	Type   string    `json:"type"`
	Flags  string    `json:"flags"`
}

// Matches named's queries category, e.g.
//
//	2026-12-22T05:13:34.123Z client @0x7f... 192.168.1.10#53211 (google.com): query: google.com IN A +E(0)K (192.168.1.2)
var lineRE = regexp.MustCompile(`^(.+?) client (?:@\S+ )?(\S+)#\d+(?: \([^)]*\))?: (?:view \S+: )?query: (\S+) \S+ (\S+) (\S*)`)

// ParseLine parses one named query log line.
func ParseLine(line string) (Entry, bool) {
	m := lineRE.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return Entry{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, m[1])
	if err != nil {
		t, err = time.ParseInLocation("02-Jan-2006 15:04:05.000", m[1], time.Local)
		if err != nil {
			return Entry{}, false
		}
	}
	return Entry{Time: t.UTC(), Client: m[2], Name: m[3], Type: m[4], Flags: m[5]}, true
}

// encode and decode use one tab-separated line per entry in the daily files.
func encode(e Entry) string {
	return strings.Join([]string{e.Time.Format(time.RFC3339Nano), e.Client, e.Name, e.Type, e.Flags}, "\t") + "\n"
}

func decode(line string) (Entry, bool) {
	f := strings.Split(line, "\t")
	if len(f) != 5 {
		return Entry{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, f[0])
	if err != nil {
		return Entry{}, false
	}
	return Entry{Time: t, Client: f[1], Name: f[2], Type: f[3], Flags: f[4]}, true
}
