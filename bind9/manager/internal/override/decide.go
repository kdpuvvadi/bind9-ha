// Package override maintains per-hostname minimum TTL overrides in the
// response policy zone.
package override

import (
	"time"

	"github.com/miekg/dns"
)

// States reported for each rule.
const (
	StatePending     = "pending"
	StateOverride    = "override"
	StatePassthrough = "passthrough"
	StateStale       = "stale"
	StateError       = "error"
	StateDisabled    = "disabled"
)

// Answer is the upstream result for a hostname's A and AAAA records,
// flattened through any CNAME chain and owned by the hostname itself.
type Answer struct {
	Records  []dns.RR
	MinTTL   uint32
	NXDomain bool
}

// Action is what to do with the hostname's policy zone entry.
type Action int

const (
	ActionKeep Action = iota
	ActionWrite
	ActionRemove
)

// Decision is the outcome of evaluating one refresh.
type Decision struct {
	Action  Action
	Records []dns.RR
	TTL     uint32
	Next    time.Duration
	State   string
}

const (
	minBackoff = 30 * time.Second
	maxBackoff = 5 * time.Minute
)

// Backoff returns the retry delay after the given number of consecutive
// failures.
func Backoff(failures int) time.Duration {
	d := minBackoff
	for i := 1; i < failures && d < maxBackoff; i++ {
		d *= 2
	}
	if d > maxBackoff {
		d = maxBackoff
	}
	return d
}

// Decide applies minimum-TTL semantics: answers whose TTL is already at
// least minTTL pass through untouched; shorter ones are written to the
// policy zone with their TTL raised to minTTL. When the upstream fails, an
// existing entry is kept only if serve-stale is enabled.
func Decide(ans Answer, resolveErr error, minTTL uint32, serveStale, hasEntry bool, failures int) Decision {
	if resolveErr != nil {
		next := Backoff(failures + 1)
		if serveStale && hasEntry {
			return Decision{Action: ActionKeep, Next: next, State: StateStale}
		}
		return Decision{Action: ActionRemove, Next: next, State: StateError}
	}
	if ans.NXDomain || len(ans.Records) == 0 {
		next := time.Duration(minTTL) * time.Second
		if next > maxBackoff {
			next = maxBackoff
		}
		return Decision{Action: ActionRemove, Next: next, State: StatePassthrough}
	}
	if ans.MinTTL >= minTTL {
		return Decision{Action: ActionRemove, Next: time.Duration(ans.MinTTL) * time.Second, State: StatePassthrough}
	}
	out := make([]dns.RR, 0, len(ans.Records))
	for _, rr := range ans.Records {
		c := dns.Copy(rr)
		if c.Header().Ttl < minTTL {
			c.Header().Ttl = minTTL
		}
		out = append(out, c)
	}
	return Decision{Action: ActionWrite, Records: out, TTL: minTTL, Next: time.Duration(minTTL) * time.Second, State: StateOverride}
}
