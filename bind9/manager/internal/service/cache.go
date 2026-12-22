package service

import (
	"bind9-manager/internal/render"
	"bind9-manager/internal/store"
)

// UpdateCacheSettings validates and applies global cache settings. The
// reload in Mutate makes named pick them up without a restart.
func (s *Service) UpdateCacheSettings(c store.CacheSettings) error {
	if err := render.ValidateCache(c); err != nil {
		return invalid("%s", err.Error())
	}
	return s.Mutate(func(d *store.Data) error {
		d.Cache = c
		return nil
	})
}

// CacheSettings returns the current cache settings.
func (s *Service) CacheSettings() store.CacheSettings {
	c := s.Store.Snapshot().Cache
	if c == (store.CacheSettings{}) {
		return store.DefaultCacheSettings()
	}
	return c
}
