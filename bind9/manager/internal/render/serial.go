// Package render turns the store into named.conf and zone files.
package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"bind9-manager/internal/store"
)

// NextSerial returns the next YYYYMMDDnn serial after cur.
func NextSerial(cur uint32, now time.Time) uint32 {
	base := uint32(now.Year())*1000000 + uint32(now.Month())*10000 + uint32(now.Day())*100
	if cur < base {
		return base
	}
	return cur + 1
}

// contentHash fingerprints everything in a zone except the serial.
func contentHash(z *store.Zone) string {
	c := *z
	c.SOA.Serial = 0
	c.Hash = ""
	c.CreatedAt = time.Time{}
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// BumpChanged advances the serial of every zone whose content changed since
// it was last rendered and reports whether any zone changed.
func BumpChanged(d *store.Data, now time.Time) bool {
	changed := false
	for _, z := range d.Zones {
		h := contentHash(z)
		if h != z.Hash || z.SOA.Serial == 0 {
			z.SOA.Serial = NextSerial(z.SOA.Serial, now)
			z.Hash = h
			changed = true
		}
	}
	return changed
}
