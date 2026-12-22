// Package publish exposes server state to Home Assistant, via MQTT
// discovery when a broker is available or the Core REST API otherwise.
package publish

import (
	"bind9-manager/internal/monitor"
)

// Sensor describes one Home Assistant entity derived from a snapshot.
type Sensor struct {
	Key            string
	Name           string
	Component      string
	Icon           string
	Unit           string
	DeviceClass    string
	StateClass     string
	EntityCategory string
	State          func(s monitor.Snapshot) any
	Attributes     func(s monitor.Snapshot) map[string]any
}

// EntityID is the entity id used by both publishers.
func (s Sensor) EntityID() string { return s.Component + ".bind9_" + s.Key }

// Button is an MQTT-only command entity.
type Button struct {
	Key  string
	Name string
	Icon string
}

// Buttons are offered when publishing over MQTT.
var Buttons = []Button{
	{Key: "reload", Name: "Reload", Icon: "mdi:reload"},
	{Key: "flush_cache", Name: "Flush cache", Icon: "mdi:broom"},
}

const maxListAttr = 100

// Sensors lists every published entity.
var Sensors = []Sensor{
	{
		Key: "running", Name: "Running", Component: "binary_sensor", DeviceClass: "running",
		State: func(s monitor.Snapshot) any {
			if s.Running {
				return "ON"
			}
			return "OFF"
		},
	},
	{
		Key: "zones", Name: "Zones", Component: "sensor", Icon: "mdi:dns", StateClass: "measurement",
		State: func(s monitor.Snapshot) any { return len(s.Zones) },
		Attributes: func(s monitor.Snapshot) map[string]any {
			var forward, reverse []string
			records := map[string]int{}
			for i, z := range s.Zones {
				if i < maxListAttr {
					records[z.Name] = z.Records
				}
				if z.Kind == "reverse" {
					reverse = append(reverse, z.Name)
				} else {
					forward = append(forward, z.Name)
				}
			}
			return map[string]any{
				"forward_zones": limit(forward), "reverse_zones": limit(reverse),
				"records": records,
			}
		},
	},
	{
		Key: "upstream_servers", Name: "Upstream servers", Component: "sensor", Icon: "mdi:server-network",
		StateClass: "measurement",
		State:      func(s monitor.Snapshot) any { return s.HealthyUpstreams },
		Attributes: func(s monitor.Snapshot) map[string]any {
			servers := make([]map[string]any, 0, len(s.Upstreams))
			for _, u := range s.Upstreams {
				servers = append(servers, map[string]any{"server": u.Server, "up": u.Up, "latency_ms": u.LatencyMS, "error": u.Error})
			}
			return map[string]any{"configured": len(s.Upstreams), "mode": s.Mode, "servers": servers}
		},
	},
	{
		Key: "queries_total", Name: "Queries", Component: "sensor", Icon: "mdi:counter", Unit: "queries",
		StateClass: "total_increasing",
		State:      func(s monitor.Snapshot) any { return s.QueriesTotal },
	},
	{
		Key: "queries_per_second", Name: "Queries per second", Component: "sensor", Icon: "mdi:speedometer",
		Unit: "q/s", StateClass: "measurement",
		State: func(s monitor.Snapshot) any { return s.QPS },
	},
	{
		Key: "nxdomain_rate", Name: "NXDOMAIN rate", Component: "sensor", Icon: "mdi:help-network",
		Unit: "%", StateClass: "measurement",
		State: func(s monitor.Snapshot) any { return s.NXDomainRate },
	},
	{
		Key: "servfail_rate", Name: "SERVFAIL rate", Component: "sensor", Icon: "mdi:alert-network",
		Unit: "%", StateClass: "measurement",
		State: func(s monitor.Snapshot) any { return s.ServFailRate },
	},
	{
		Key: "cache_hit_ratio", Name: "Cache hit ratio", Component: "sensor", Icon: "mdi:cached",
		Unit: "%", StateClass: "measurement",
		State: func(s monitor.Snapshot) any { return s.CacheHitRatio },
	},
	{
		Key: "cache_size", Name: "Cache size", Component: "sensor", Icon: "mdi:database",
		Unit: "B", DeviceClass: "data_size", StateClass: "measurement",
		State:      func(s monitor.Snapshot) any { return s.CacheBytes },
		Attributes: func(s monitor.Snapshot) map[string]any { return map[string]any{"rrsets": s.CacheRRsets} },
	},
	{
		Key: "recursive_clients", Name: "Recursive clients", Component: "sensor", Icon: "mdi:account-network",
		StateClass: "measurement",
		State:      func(s monitor.Snapshot) any { return s.RecursiveClients },
	},
	{
		Key: "ttl_overrides", Name: "TTL overrides", Component: "sensor", Icon: "mdi:timer-cog",
		StateClass: "measurement",
		State:      func(s monitor.Snapshot) any { return s.ActiveOverrides },
		Attributes: func(s monitor.Snapshot) map[string]any {
			rules := make([]map[string]any, 0, len(s.Overrides))
			for i, o := range s.Overrides {
				if i >= maxListAttr {
					break
				}
				rules = append(rules, map[string]any{
					"hostname": o.Hostname, "state": o.State, "min_ttl": o.MinTTL,
					"effective_ttl": o.EffectiveTTL, "next_refresh": o.NextRefresh,
				})
			}
			return map[string]any{"rules": rules, "configured": len(s.Overrides)}
		},
	},
	{
		Key: "uptime", Name: "Uptime", Component: "sensor", Icon: "mdi:timer-outline",
		Unit: "s", DeviceClass: "duration", StateClass: "measurement", EntityCategory: "diagnostic",
		State: func(s monitor.Snapshot) any { return s.UptimeSeconds },
	},
	{
		Key: "version", Name: "Version", Component: "sensor", Icon: "mdi:information-outline",
		EntityCategory: "diagnostic",
		State: func(s monitor.Snapshot) any {
			if s.Version == "" {
				return "unknown"
			}
			return s.Version
		},
	},
}

func limit(list []string) []string {
	if list == nil {
		return []string{}
	}
	if len(list) > maxListAttr {
		return list[:maxListAttr]
	}
	return list
}
