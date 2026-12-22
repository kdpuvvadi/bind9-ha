package publish

import (
	"testing"

	"bind9-manager/internal/monitor"
)

func TestSensorStatesAreSerializable(t *testing.T) {
	seen := map[string]bool{}
	snap := monitor.Snapshot{
		Running: true, Version: "9.18.33", QueriesTotal: 10,
		Zones: []monitor.ZoneInfo{{Name: "home.lan", Kind: "forward", Records: 3}, {Name: "1.168.192.in-addr.arpa", Kind: "reverse"}},
	}
	for _, s := range Sensors {
		if seen[s.Key] {
			t.Fatalf("duplicate sensor key %s", s.Key)
		}
		seen[s.Key] = true
		if s.State(snap) == nil {
			t.Errorf("%s: nil state", s.Key)
		}
		if s.Attributes != nil && s.Attributes(snap) == nil {
			t.Errorf("%s: nil attributes", s.Key)
		}
	}
	if got := Sensors[1].State(snap); got != 2 {
		t.Fatalf("zones sensor: %v", got)
	}
	if configTopic("sensor", "zones") != "homeassistant/sensor/bind9/zones/config" {
		t.Fatal(configTopic("sensor", "zones"))
	}
	if (Sensor{Component: "binary_sensor", Key: "running"}).EntityID() != "binary_sensor.bind9_running" {
		t.Fatal("entity id")
	}
}
