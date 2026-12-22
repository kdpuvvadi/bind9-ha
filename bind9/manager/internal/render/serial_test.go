package render

import (
	"testing"
	"time"

	"bind9-manager/internal/store"
)

func TestNextSerial(t *testing.T) {
	day := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	cases := []struct{ cur, want uint32 }{
		{0, 2026122200},
		{2026122105, 2026122200},
		{2026122200, 2026122201},
		{2026122299, 2026122300},
		{2030010100, 2030010101},
	}
	for _, c := range cases {
		if got := NextSerial(c.cur, day); got != c.want {
			t.Errorf("NextSerial(%d) = %d, want %d", c.cur, got, c.want)
		}
	}
}

func TestBumpChangedOnlyTouchesModifiedZones(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	d := &store.Data{Zones: []*store.Zone{{Name: "a.test"}, {Name: "b.test"}}}
	if !BumpChanged(d, now) {
		t.Fatal("new zones must be bumped")
	}
	if BumpChanged(d, now) {
		t.Fatal("unchanged zones must not be bumped")
	}
	d.Zones[1].Records = append(d.Zones[1].Records, &store.Record{Name: "x", Type: "A", Value: "10.0.0.1"})
	BumpChanged(d, now)
	if d.Zones[0].SOA.Serial != 2026122200 || d.Zones[1].SOA.Serial != 2026122201 {
		t.Fatalf("serials: %d %d", d.Zones[0].SOA.Serial, d.Zones[1].SOA.Serial)
	}
}
