// Package acl matches client addresses against allow_query and
// allow_recursion entries for listeners that named does not handle itself.
package acl

import (
	"net/netip"
	"strings"
)

// List is a parsed address match list.
type List struct {
	any      bool
	local    bool
	localnet bool
	prefixes []netip.Prefix
}

var private = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// Parse builds a List from option entries. Invalid entries are skipped;
// render.NamedConf rejects them before this runs. localnets is approximated
// as loopback plus private ranges.
func Parse(entries []string) List {
	var l List
	for _, e := range entries {
		e = strings.TrimSpace(e)
		switch e {
		case "any":
			l.any = true
		case "localhost":
			l.local = true
		case "localnets":
			l.local, l.localnet = true, true
		case "", "none":
		default:
			if p, err := netip.ParsePrefix(e); err == nil {
				l.prefixes = append(l.prefixes, p.Masked())
			} else if a, err := netip.ParseAddr(e); err == nil {
				l.prefixes = append(l.prefixes, netip.PrefixFrom(a, a.BitLen()))
			}
		}
	}
	return l
}

// Allows reports whether addr matches the list.
func (l List) Allows(addr netip.Addr) bool {
	addr = addr.Unmap()
	if l.any || l.local && addr.IsLoopback() {
		return true
	}
	if l.localnet {
		for _, p := range private {
			if p.Contains(addr) {
				return true
			}
		}
	}
	for _, p := range l.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
