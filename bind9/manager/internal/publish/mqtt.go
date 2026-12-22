package publish

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"bind9-manager/internal/monitor"
	"bind9-manager/internal/supervisor"
)

const (
	discoveryPrefix   = "homeassistant"
	baseTopic         = "bind9"
	availabilityTopic = baseTopic + "/availability"
	stateTopic        = baseTopic + "/state"
	nodeID            = "bind9"
)

// Commands are invoked by MQTT buttons.
type Commands struct {
	Reload     func() error
	FlushCache func() error
}

// MQTT publishes discovery configs and states to a broker.
type MQTT struct {
	client   mqtt.Client
	cmds     Commands
	mu       sync.Mutex
	version  string
	lastSnap *monitor.Snapshot
}

func brokerOptions(svc *supervisor.MQTTService, clientID string) *mqtt.ClientOptions {
	scheme := "tcp"
	if svc.SSL {
		scheme = "ssl"
	}
	opts := mqtt.NewClientOptions().
		AddBroker(fmt.Sprintf("%s://%s:%d", scheme, svc.Host, svc.Port)).
		SetClientID(clientID).
		SetUsername(svc.Username).
		SetPassword(svc.Password).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(10 * time.Second).
		SetKeepAlive(30 * time.Second)
	if svc.SSL {
		opts.SetTLSConfig(&tls.Config{InsecureSkipVerify: true}) //nolint:gosec // internal Supervisor network, self-signed broker certs
	}
	return opts
}

// NewMQTT connects to the broker and announces availability.
func NewMQTT(svc *supervisor.MQTTService, cmds Commands) (*MQTT, error) {
	m := &MQTT{cmds: cmds}
	opts := brokerOptions(svc, "bind9-manager").
		SetWill(availabilityTopic, "offline", 1, true).
		SetOnConnectHandler(m.onConnect)
	m.client = mqtt.NewClient(opts)
	tok := m.client.Connect()
	if tok.WaitTimeout(15 * time.Second) {
		if err := tok.Error(); err != nil {
			m.client.Disconnect(0)
			return nil, fmt.Errorf("connect to MQTT broker %s:%d: %w", svc.Host, svc.Port, err)
		}
	} else {
		slog.Warn("MQTT broker not reachable yet, retrying in the background", "host", svc.Host, "port", svc.Port)
	}
	return m, nil
}

// onConnect runs on every (re)connect: announce entities, subscribe to
// commands and Home Assistant restarts, then republish the last state.
func (m *MQTT) onConnect(c mqtt.Client) {
	m.publishDiscovery()
	c.Publish(availabilityTopic, 1, true, "online")
	for _, b := range Buttons {
		key := b.Key
		c.Subscribe(commandTopic(key), 1, func(mqtt.Client, mqtt.Message) { m.runCommand(key) })
	}
	c.Subscribe(discoveryPrefix+"/status", 1, func(_ mqtt.Client, msg mqtt.Message) {
		if string(msg.Payload()) == "online" {
			m.publishDiscovery()
			m.republish()
		}
	})
	m.republish()
}

func commandTopic(key string) string { return baseTopic + "/command/" + key }
func attrTopic(key string) string    { return baseTopic + "/attributes/" + key }
func configTopic(component, key string) string {
	return fmt.Sprintf("%s/%s/%s/%s/config", discoveryPrefix, component, nodeID, key)
}

func (m *MQTT) device() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := map[string]any{
		"identifiers":  []string{"bind9_dns_server"},
		"name":         "BIND9 DNS Server",
		"manufacturer": "ISC",
		"model":        "BIND9",
	}
	if m.version != "" {
		d["sw_version"] = m.version
	}
	return d
}

func (m *MQTT) publishDiscovery() {
	dev := m.device()
	origin := map[string]any{"name": "bind9-manager"}
	for _, s := range Sensors {
		cfg := map[string]any{
			"name":               s.Name,
			"unique_id":          "bind9_" + s.Key,
			"default_entity_id":  s.EntityID(),
			"has_entity_name":    true,
			"state_topic":        stateTopic,
			"value_template":     fmt.Sprintf("{{ value_json.%s }}", s.Key),
			"availability_topic": availabilityTopic,
			"device":             dev,
			"origin":             origin,
		}
		if s.Attributes != nil {
			cfg["json_attributes_topic"] = attrTopic(s.Key)
		}
		setIf(cfg, "icon", s.Icon)
		setIf(cfg, "unit_of_measurement", s.Unit)
		setIf(cfg, "device_class", s.DeviceClass)
		setIf(cfg, "state_class", s.StateClass)
		setIf(cfg, "entity_category", s.EntityCategory)
		m.publishJSON(configTopic(s.Component, s.Key), cfg)
	}
	for _, b := range Buttons {
		m.publishJSON(configTopic("button", b.Key), map[string]any{
			"name":               b.Name,
			"unique_id":          "bind9_" + b.Key,
			"default_entity_id":  "button.bind9_" + b.Key,
			"has_entity_name":    true,
			"command_topic":      commandTopic(b.Key),
			"payload_press":      "PRESS",
			"icon":               b.Icon,
			"availability_topic": availabilityTopic,
			"device":             dev,
			"origin":             origin,
		})
	}
}

func setIf(m map[string]any, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func (m *MQTT) publishJSON(topic string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		slog.Error("mqtt marshal", "topic", topic, "err", err)
		return
	}
	m.client.Publish(topic, 1, true, b)
}

func (m *MQTT) runCommand(key string) {
	var fn func() error
	switch key {
	case "reload":
		fn = m.cmds.Reload
	case "flush_cache":
		fn = m.cmds.FlushCache
	}
	if fn == nil {
		return
	}
	if err := fn(); err != nil {
		slog.Error("mqtt command failed", "command", key, "err", err)
		return
	}
	slog.Info("mqtt command", "command", key)
}

// Publish sends the snapshot's states and attributes.
func (m *MQTT) Publish(s monitor.Snapshot) error {
	m.mu.Lock()
	versionChanged := s.Version != "" && s.Version != m.version
	if s.Version != "" {
		m.version = s.Version
	}
	m.lastSnap = &s
	m.mu.Unlock()
	if versionChanged {
		m.publishDiscovery()
	}
	m.send(s)
	return nil
}

func (m *MQTT) republish() {
	m.mu.Lock()
	s := m.lastSnap
	m.mu.Unlock()
	if s != nil {
		m.send(*s)
	}
}

func (m *MQTT) send(s monitor.Snapshot) {
	state := map[string]any{}
	for _, sensor := range Sensors {
		state[sensor.Key] = sensor.State(s)
		if sensor.Attributes != nil {
			m.publishJSON(attrTopic(sensor.Key), sensor.Attributes(s))
		}
	}
	m.publishJSON(stateTopic, state)
}

// Mode reports the publisher type.
func (m *MQTT) Mode() string { return "mqtt" }

// Close marks entities unavailable and disconnects.
func (m *MQTT) Close() {
	m.client.Publish(availabilityTopic, 1, true, "offline").WaitTimeout(2 * time.Second)
	m.client.Disconnect(500)
}

// ClearDiscovery removes retained discovery configs so switching away from
// MQTT does not leave orphaned entities behind.
func ClearDiscovery(svc *supervisor.MQTTService) error {
	c := mqtt.NewClient(brokerOptions(svc, "bind9-manager-cleanup").SetConnectRetry(false))
	tok := c.Connect()
	if !tok.WaitTimeout(10*time.Second) || tok.Error() != nil {
		return fmt.Errorf("connect to MQTT broker: %v", tok.Error())
	}
	defer c.Disconnect(500)
	topics := []string{availabilityTopic, stateTopic}
	for _, s := range Sensors {
		topics = append(topics, configTopic(s.Component, s.Key))
		if s.Attributes != nil {
			topics = append(topics, attrTopic(s.Key))
		}
	}
	for _, b := range Buttons {
		topics = append(topics, configTopic("button", b.Key))
	}
	for _, t := range topics {
		c.Publish(t, 1, true, []byte{}).WaitTimeout(5 * time.Second)
	}
	return nil
}
