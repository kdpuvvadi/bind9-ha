package publish

import (
	"errors"

	"bind9-manager/internal/monitor"
	"bind9-manager/internal/supervisor"
)

// StateSetter writes entity states into Home Assistant.
type StateSetter interface {
	SetState(entityID string, state any, attrs map[string]any) error
}

// REST sets entity states through the Core API. Entities created this way
// have no unique_id or device and are restored only by the next publish.
type REST struct {
	API StateSetter
}

// Publish writes every sensor's state and attributes.
func (r *REST) Publish(s monitor.Snapshot) error {
	var errs []error
	for _, sensor := range Sensors {
		attrs := map[string]any{"friendly_name": "BIND9 " + sensor.Name}
		if sensor.Icon != "" {
			attrs["icon"] = sensor.Icon
		}
		if sensor.Unit != "" {
			attrs["unit_of_measurement"] = sensor.Unit
		}
		if sensor.DeviceClass != "" {
			attrs["device_class"] = sensor.DeviceClass
		}
		if sensor.StateClass != "" {
			attrs["state_class"] = sensor.StateClass
		}
		if sensor.Attributes != nil {
			for k, v := range sensor.Attributes(s) {
				attrs[k] = v
			}
		}
		state := sensor.State(s)
		if sensor.Component == "binary_sensor" {
			if state == "ON" {
				state = "on"
			} else {
				state = "off"
			}
		}
		if err := r.API.SetState(sensor.EntityID(), state, attrs); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Mode reports the publisher type.
func (r *REST) Mode() string { return "rest" }

// Close is a no-op for REST.
func (r *REST) Close() {}

var _ StateSetter = (*supervisor.Client)(nil)
