package service

import (
	"strings"

	"bind9-manager/internal/store"
)

const (
	MinOverrideTTL = 60
	MaxOverrideTTL = 86400
)

// OverrideRequest is the input for creating or updating a TTL override.
type OverrideRequest struct {
	Hostname string `json:"hostname"`
	MinTTL   uint32 `json:"min_ttl"`
	Enabled  *bool  `json:"enabled"`
}

// OnOverridesChange registers a callback receiving the full rule list after
// every override change.
func (s *Service) OnOverridesChange(fn func([]*store.Override)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.overrideListeners = append(s.overrideListeners, fn)
}

// Overrides returns the stored rules.
func (s *Service) Overrides() []*store.Override {
	return s.Store.Snapshot().Overrides
}

func (s *Service) updateOverrides(fn func(d *store.Data) error) error {
	var rules []*store.Override
	err := s.Store.Update(func(d *store.Data) error {
		if err := fn(d); err != nil {
			return err
		}
		rules = d.Clone().Overrides
		return nil
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	listeners := append([]func([]*store.Override){}, s.overrideListeners...)
	s.mu.Unlock()
	for _, l := range listeners {
		l(rules)
	}
	return nil
}

func validateOverride(d *store.Data, id string, host string, ttl uint32) (string, error) {
	host = store.Canonical(host)
	if !store.ValidHostname(host) || strings.Contains(host, "*") || !strings.Contains(host, ".") {
		return "", invalid("%q is not a valid hostname; overrides need an exact name such as www.example.com", host)
	}
	if ttl < MinOverrideTTL || ttl > MaxOverrideTTL {
		return "", invalid("minimum TTL must be between %d and %d seconds", MinOverrideTTL, MaxOverrideTTL)
	}
	if z := d.ZoneFor(host); z != nil {
		return "", invalid("%s is inside zone %s, which this server manages; set the record TTL there instead", host, z.Name)
	}
	for _, o := range d.Overrides {
		if o.ID != id && o.Hostname == host {
			return "", invalid("an override for %s already exists", host)
		}
	}
	return host, nil
}

// CreateOverride adds a rule. New rules are enabled unless stated otherwise.
func (s *Service) CreateOverride(req OverrideRequest) (*store.Override, error) {
	var out *store.Override
	err := s.updateOverrides(func(d *store.Data) error {
		host, err := validateOverride(d, "", req.Hostname, req.MinTTL)
		if err != nil {
			return err
		}
		o := &store.Override{ID: store.NewID(), Hostname: host, MinTTL: req.MinTTL, Enabled: req.Enabled == nil || *req.Enabled}
		d.Overrides = append(d.Overrides, o)
		c := *o
		out = &c
		return nil
	})
	return out, err
}

// UpdateOverride changes a rule's hostname, TTL or enabled flag.
func (s *Service) UpdateOverride(id string, req OverrideRequest) (*store.Override, error) {
	var out *store.Override
	err := s.updateOverrides(func(d *store.Data) error {
		o := d.FindOverride(id)
		if o == nil {
			return ErrNotFound
		}
		hostname, ttl := o.Hostname, o.MinTTL
		if req.Hostname != "" {
			hostname = req.Hostname
		}
		if req.MinTTL != 0 {
			ttl = req.MinTTL
		}
		host, err := validateOverride(d, id, hostname, ttl)
		if err != nil {
			return err
		}
		o.Hostname, o.MinTTL = host, ttl
		if req.Enabled != nil {
			o.Enabled = *req.Enabled
		}
		c := *o
		out = &c
		return nil
	})
	return out, err
}

// DeleteOverride removes a rule.
func (s *Service) DeleteOverride(id string) error {
	return s.updateOverrides(func(d *store.Data) error {
		for i, o := range d.Overrides {
			if o.ID == id {
				d.Overrides = append(d.Overrides[:i], d.Overrides[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
}
