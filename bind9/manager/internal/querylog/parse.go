// Package querylog stores query log entries in daily files under /data,
// prunes them by age and serves searches for the UI.
package querylog

import (
	"encoding/json"
	"strings"
	"time"
)

// Entry is one logged query and, when known, how it was answered.
type Entry struct {
	Time   time.Time `json:"time"`
	Client string    `json:"client"`
	Name   string    `json:"name"`
	Type   string    `json:"type"`
	Flags  string    `json:"flags"`
	// Protocol is udp, tcp, dot, doh, doq or doh-proxy.
	Protocol string   `json:"protocol,omitempty"`
	Rcode    string   `json:"rcode,omitempty"`
	Answers  []Answer `json:"answers,omitempty"`
	// ElapsedUS is the time named took to answer, in microseconds.
	ElapsedUS int64 `json:"elapsed_us,omitempty"`
	// Source is cache, local (a zone served here), forwarder or recursion.
	Source string `json:"source,omitempty"`
	// Upstream is the server named asked, when it had to ask one.
	Upstream string `json:"upstream,omitempty"`
	// ClientName is filled in from the zones when searching, not stored.
	ClientName string `json:"client_name,omitempty"`
}

// Answer is one record from the answer section.
type Answer struct {
	Type  string `json:"type"`
	Value string `json:"value"`
	TTL   uint32 `json:"ttl"`
}

// MaxAnswers caps how many answer records are kept per entry.
const MaxAnswers = 20

// encode writes one JSON object per line in the daily files.
func encode(e Entry) string {
	e.ClientName = ""
	b, err := json.Marshal(e)
	if err != nil {
		return ""
	}
	return string(b) + "\n"
}

// decode reads a JSON line, or the tab-separated format of earlier versions.
func decode(line string) (Entry, bool) {
	if strings.HasPrefix(line, "{") {
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil || e.Time.IsZero() {
			return Entry{}, false
		}
		return e, true
	}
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
