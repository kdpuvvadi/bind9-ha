// Package supervisor is a minimal client for the Home Assistant Supervisor
// API available to apps.
package supervisor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// ErrUnavailable means the app is not running under the Supervisor.
var ErrUnavailable = errors.New("supervisor API not available")

// Client calls the Supervisor API with the app's token.
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

// FromEnv returns a client when SUPERVISOR_TOKEN is set, or nil.
func FromEnv() *Client {
	tok := os.Getenv("SUPERVISOR_TOKEN")
	if tok == "" {
		return nil
	}
	return &Client{Base: "http://supervisor", Token: tok, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

func (c *Client) do(method, path string, body, out any) error {
	if c == nil {
		return ErrUnavailable
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.Base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

type envelope[T any] struct {
	Result string `json:"result"`
	Data   T      `json:"data"`
}

// MQTTService holds broker details provided by the Mosquitto app.
type MQTTService struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	SSL      bool   `json:"ssl"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// MQTT returns the broker registered with the Supervisor, if any.
func (c *Client) MQTT() (*MQTTService, error) {
	var resp envelope[MQTTService]
	if err := c.do(http.MethodGet, "/services/mqtt", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Data.Host == "" {
		return nil, errors.New("no MQTT broker registered")
	}
	return &resp.Data, nil
}

// SetState writes an entity state through the Core API proxy.
func (c *Client) SetState(entityID string, state any, attrs map[string]any) error {
	body := map[string]any{"state": state, "attributes": attrs}
	return c.do(http.MethodPost, "/core/api/states/"+entityID, body, nil)
}

// Options returns the app options saved in the Supervisor. They can differ
// from /data/options.json until the app restarts.
func (c *Client) Options() (json.RawMessage, error) {
	var resp envelope[struct {
		Options json.RawMessage `json:"options"`
	}]
	if err := c.do(http.MethodGet, "/addons/self/info", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Data.Options, nil
}

// Ports returns the host port mapped to each container port, such as
// "53/udp": 53. A nil value means the port is disabled on the Network tab.
func (c *Client) Ports() (map[string]*int, error) {
	info, err := c.Self()
	return info.Network, err
}

// SelfInfo is the part of the app's own info the manager uses.
type SelfInfo struct {
	// Hostname is how other apps reach this one, such as b6024829-bind9.
	Hostname string          `json:"hostname"`
	Network  map[string]*int `json:"network"`
}

// Self returns this app's info.
func (c *Client) Self() (SelfInfo, error) {
	var resp envelope[SelfInfo]
	if err := c.do(http.MethodGet, "/addons/self/info", nil, &resp); err != nil {
		return SelfInfo{}, err
	}
	return resp.Data, nil
}

// SetOptions replaces the app options. They apply on the next restart.
func (c *Client) SetOptions(opts any) error {
	return c.do(http.MethodPost, "/addons/self/options", map[string]any{"options": opts}, nil)
}

// Restart asks the Supervisor to restart this app.
func (c *Client) Restart() error {
	return c.do(http.MethodPost, "/addons/self/restart", nil, nil)
}

// PrimaryAddresses returns the host's primary interface addresses without
// prefix lengths, IPv4 first.
func (c *Client) PrimaryAddresses() ([]string, error) {
	var resp envelope[struct {
		Interfaces []struct {
			Primary bool `json:"primary"`
			IPv4    struct {
				Address []string `json:"address"`
			} `json:"ipv4"`
			IPv6 struct {
				Address []string `json:"address"`
			} `json:"ipv6"`
		} `json:"interfaces"`
	}]
	if err := c.do(http.MethodGet, "/network/info", nil, &resp); err != nil {
		return nil, err
	}
	var out []string
	for _, iface := range resp.Data.Interfaces {
		if !iface.Primary {
			continue
		}
		for _, a := range append(iface.IPv4.Address, iface.IPv6.Address...) {
			ip, _, _ := strings.Cut(a, "/")
			if ip != "" && !strings.HasPrefix(strings.ToLower(ip), "fe80") {
				out = append(out, ip)
			}
		}
	}
	return out, nil
}
