package publish

import (
	"testing"

	"bind9-manager/internal/monitor"
)

type recorder struct {
	states map[string]any
	attrs  map[string]map[string]any
}

func (r *recorder) SetState(id string, state any, attrs map[string]any) error {
	r.states[id] = state
	r.attrs[id] = attrs
	return nil
}

func TestRESTPublish(t *testing.T) {
	rec := &recorder{states: map[string]any{}, attrs: map[string]map[string]any{}}
	p := &REST{API: rec}
	snap := monitor.Snapshot{Running: true, CacheHitRatio: 75, Zones: []monitor.ZoneInfo{{Name: "home.lan", Kind: "forward"}}}
	if err := p.Publish(snap); err != nil {
		t.Fatal(err)
	}
	if rec.states["binary_sensor.bind9_running"] != "on" {
		t.Fatalf("running: %v", rec.states["binary_sensor.bind9_running"])
	}
	if rec.states["sensor.bind9_cache_hit_ratio"] != 75.0 || rec.attrs["sensor.bind9_cache_hit_ratio"]["unit_of_measurement"] != "%" {
		t.Fatalf("cache hit ratio: %v %v", rec.states["sensor.bind9_cache_hit_ratio"], rec.attrs["sensor.bind9_cache_hit_ratio"])
	}
	if zones := rec.attrs["sensor.bind9_zones"]["forward_zones"].([]string); len(zones) != 1 {
		t.Fatalf("zones attrs: %v", rec.attrs["sensor.bind9_zones"])
	}
	if len(rec.states) != len(Sensors) {
		t.Fatalf("published %d of %d sensors", len(rec.states), len(Sensors))
	}
}
