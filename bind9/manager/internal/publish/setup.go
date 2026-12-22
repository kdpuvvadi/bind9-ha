package publish

import (
	"log/slog"

	"bind9-manager/internal/monitor"
	"bind9-manager/internal/supervisor"
)

// Publisher sends snapshots to Home Assistant.
type Publisher interface {
	Publish(s monitor.Snapshot) error
	Mode() string
	Close()
}

// Setup picks a publisher for the configured sensor_mode:
//   - auto: MQTT when the Supervisor reports a broker, otherwise REST
//   - mqtt: MQTT only
//   - rest: REST only, clearing any retained MQTT discovery configs
//   - off:  nothing, also clearing MQTT discovery configs
func Setup(mode string, sup *supervisor.Client, cmds Commands) Publisher {
	if sup == nil {
		slog.Info("not running under the Supervisor, sensors disabled")
		return nil
	}
	switch mode {
	case "off":
		clearDiscovery(sup)
		return nil
	case "rest":
		clearDiscovery(sup)
		return &REST{API: sup}
	}

	svc, err := sup.MQTT()
	if err == nil {
		p, err := NewMQTT(svc, cmds)
		if err == nil {
			slog.Info("publishing sensors via MQTT discovery", "broker", svc.Host)
			return p
		}
		slog.Error("MQTT unavailable", "err", err)
	} else {
		slog.Info("no MQTT broker found", "err", err)
	}
	if mode == "mqtt" {
		slog.Error("sensor_mode is mqtt but no broker is usable; sensors disabled")
		return nil
	}
	slog.Info("publishing sensors via the Home Assistant REST API")
	return &REST{API: sup}
}

func clearDiscovery(sup *supervisor.Client) {
	svc, err := sup.MQTT()
	if err != nil {
		return
	}
	if err := ClearDiscovery(svc); err != nil {
		slog.Warn("could not clear MQTT discovery configs", "err", err)
		return
	}
	slog.Info("cleared MQTT discovery configs")
}
