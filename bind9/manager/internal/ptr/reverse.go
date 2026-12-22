// Package ptr derives reverse DNS names and keeps automatically generated
// PTR records in sync with forward A and AAAA records.
package ptr

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

const hexDigits = "0123456789abcdef"

// ReverseName returns the reverse lookup name for ip without a trailing dot,
// e.g. 4.3.2.1.in-addr.arpa or the 32-nibble ip6.arpa form.
func ReverseName(ip netip.Addr) string {
	ip = ip.Unmap()
	if ip.Is4() {
		b := ip.As4()
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa", b[3], b[2], b[1], b[0])
	}
	b := ip.As16()
	labels := make([]string, 0, 33)
	for i := len(b) - 1; i >= 0; i-- {
		labels = append(labels, string(hexDigits[b[i]&0x0f]), string(hexDigits[b[i]>>4]))
	}
	return strings.Join(append(labels, "ip6.arpa"), ".")
}

// ZoneForPrefix returns the reverse zone name for a prefix. IPv4 prefixes
// must fall on an octet boundary and IPv6 prefixes on a nibble boundary.
func ZoneForPrefix(p netip.Prefix) (string, error) {
	p = p.Masked()
	bits := p.Bits()
	full := strings.Split(ReverseName(p.Addr()), ".")
	if p.Addr().Is4() {
		if bits%8 != 0 || bits < 8 || bits > 24 {
			return "", fmt.Errorf("IPv4 reverse zones need a /8, /16 or /24 prefix, got /%d", bits)
		}
		keep := bits / 8
		return strings.Join(full[4-keep:], "."), nil
	}
	if bits%4 != 0 || bits < 4 || bits > 124 {
		return "", fmt.Errorf("IPv6 reverse zones need a prefix that is a multiple of 4, got /%d", bits)
	}
	keep := bits / 4
	return strings.Join(full[32-keep:], "."), nil
}

// PrefixFor returns the prefix of the given length containing ip.
func PrefixFor(ip netip.Addr, v4Bits, v6Bits int) netip.Prefix {
	ip = ip.Unmap()
	bits := v6Bits
	if ip.Is4() {
		bits = v4Bits
	}
	p, _ := ip.Prefix(bits)
	return p
}

// PrefixForZone converts a reverse zone name back to its CIDR.
func PrefixForZone(zone string) (netip.Prefix, error) {
	zone = strings.TrimSuffix(strings.ToLower(zone), ".")
	switch {
	case strings.HasSuffix(zone, ".in-addr.arpa"):
		labels := strings.Split(strings.TrimSuffix(zone, ".in-addr.arpa"), ".")
		if len(labels) > 3 {
			return netip.Prefix{}, fmt.Errorf("%s is not a /8, /16 or /24 reverse zone", zone)
		}
		var b [4]byte
		for i, l := range labels {
			n, err := strconv.Atoi(l)
			if err != nil || n < 0 || n > 255 {
				return netip.Prefix{}, fmt.Errorf("invalid label %q in %s", l, zone)
			}
			b[len(labels)-1-i] = byte(n)
		}
		return netip.AddrFrom4(b).Prefix(len(labels) * 8)
	case strings.HasSuffix(zone, ".ip6.arpa"):
		labels := strings.Split(strings.TrimSuffix(zone, ".ip6.arpa"), ".")
		if len(labels) > 31 {
			return netip.Prefix{}, fmt.Errorf("%s is too specific", zone)
		}
		var b [16]byte
		for i, l := range labels {
			pos := len(labels) - 1 - i
			n := strings.Index(hexDigits, l)
			if len(l) != 1 || n < 0 {
				return netip.Prefix{}, fmt.Errorf("invalid nibble %q in %s", l, zone)
			}
			if pos%2 == 0 {
				b[pos/2] |= byte(n) << 4
			} else {
				b[pos/2] |= byte(n)
			}
		}
		return netip.AddrFrom16(b).Prefix(len(labels) * 4)
	}
	return netip.Prefix{}, fmt.Errorf("%s is not a reverse zone", zone)
}

// IsReverseZone reports whether name is under in-addr.arpa or ip6.arpa.
func IsReverseZone(name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	return strings.HasSuffix(name, ".in-addr.arpa") || strings.HasSuffix(name, ".ip6.arpa")
}
