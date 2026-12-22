package render

import (
	"errors"
	"os"
	"testing"

	"bind9-manager/internal/config"
	"bind9-manager/internal/store"
)

type fakeValidator struct{ failZone string }

func (f fakeValidator) CheckConf(string) error { return nil }
func (f fakeValidator) CheckZone(zone, _ string) error {
	if zone == f.failZone {
		return errors.New("bad zone")
	}
	return nil
}

func TestWriteRollsBackOnValidationFailure(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	o := config.Defaults()
	good := &store.Data{Zones: []*store.Zone{testZone()}}
	if err := Write(o, good, p, fakeValidator{}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p.ZoneFile("example.com"))

	bad := good.Clone()
	bad.Zones[0].Records = nil
	bad.Zones = append(bad.Zones, &store.Zone{Name: "broken.test"})
	if err := Write(o, bad, p, fakeValidator{failZone: "broken.test"}); err == nil {
		t.Fatal("expected validation error")
	}
	after, _ := os.ReadFile(p.ZoneFile("example.com"))
	if string(before) != string(after) {
		t.Fatal("existing zone file was not restored")
	}
	if _, err := os.Stat(p.ZoneFile("broken.test")); !os.IsNotExist(err) {
		t.Fatal("new zone file must be removed on rollback")
	}
}

func TestWriteRemovesDeletedZones(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	o := config.Defaults()
	d := &store.Data{Zones: []*store.Zone{testZone()}}
	if err := Write(o, d, p, fakeValidator{}); err != nil {
		t.Fatal(err)
	}
	if err := Write(o, &store.Data{}, p, fakeValidator{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.ZoneFile("example.com")); !os.IsNotExist(err) {
		t.Fatal("deleted zone file still present")
	}
}
