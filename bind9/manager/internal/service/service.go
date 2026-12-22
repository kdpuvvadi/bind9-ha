// Package service applies user changes to the store and pushes them to
// named: every mutation runs PTR sync, serial bumps, rendering, validation
// and a reload before it is persisted.
package service

import (
	"errors"
	"log/slog"
	"sync"
	"time"

	"bind9-manager/internal/config"
	"bind9-manager/internal/ptr"
	"bind9-manager/internal/render"
	"bind9-manager/internal/store"
)

// Reloader tells named to pick up rendered changes.
type Reloader interface {
	Reload() error
}

// Service coordinates the store, renderer and named.
type Service struct {
	Store   *store.Store
	Opts    config.Options
	Paths   config.Paths
	Checker render.Validator
	RNDC    Reloader
	Now     func() time.Time

	mu                sync.Mutex
	report            ptr.Report
	listeners         []func()
	overrideListeners []func([]*store.Override)
}

// New builds a Service.
func New(st *store.Store, opts config.Options, paths config.Paths, checker render.Validator, rndc Reloader) *Service {
	return &Service{Store: st, Opts: opts, Paths: paths, Checker: checker, RNDC: rndc, Now: time.Now}
}

// OnChange registers a callback invoked after every successful mutation.
func (s *Service) OnChange(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, fn)
}

// PTRReport returns the conflicts found by the last PTR sync.
func (s *Service) PTRReport() ptr.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.report
}

func (s *Service) ptrOptions() ptr.Options {
	return ptr.Options{
		Enabled:     s.Opts.AutoPTR,
		AutoReverse: s.Opts.AutoReverseZones,
		V4Prefix:    s.Opts.ReverseV4Prefix,
		V6Prefix:    s.Opts.ReverseV6Prefix,
	}
}

// Mutate applies fn and pushes the result to named. Validation failures
// leave both the store and the files on disk unchanged.
func (s *Service) Mutate(fn func(d *store.Data) error) error {
	var rep ptr.Report
	err := s.Store.Update(func(d *store.Data) error {
		if err := fn(d); err != nil {
			return err
		}
		now := s.Now()
		rep = ptr.Sync(d, s.ptrOptions(), now)
		render.BumpChanged(d, now)
		if err := render.Write(s.Opts, d, s.Paths, s.Checker); err != nil {
			var ve *ValidationError
			if errors.As(err, &ve) {
				return err
			}
			return &ValidationError{Msg: err.Error()}
		}
		if s.RNDC != nil {
			if err := s.RNDC.Reload(); err != nil {
				slog.Warn("reload failed; changes are saved and load on next start", "err", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.report = rep
	listeners := append([]func(){}, s.listeners...)
	s.mu.Unlock()
	for _, l := range listeners {
		go l()
	}
	return nil
}

// Rebuild re-runs PTR sync and rendering without other changes.
func (s *Service) Rebuild() error {
	return s.Mutate(func(*store.Data) error { return nil })
}
