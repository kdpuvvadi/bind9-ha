package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store guards Data and persists it atomically.
type Store struct {
	mu   sync.Mutex
	path string
	data *Data
}

// Open loads the store from path, starting empty if it does not exist.
func Open(path string) (*Store, error) {
	s := &Store{path: path, data: &Data{Cache: DefaultCacheSettings()}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s.data); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return s, nil
}

// Snapshot returns a deep copy of the current data.
func (s *Store) Snapshot() *Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Clone()
}

// Update applies fn to a copy of the data. If fn returns nil the copy is
// persisted and becomes current; otherwise nothing changes. Updates are
// serialized so fn may perform side effects (rendering, reloading).
func (s *Store) Update(fn func(d *Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data.Clone()
	if err := fn(next); err != nil {
		return err
	}
	if err := writeAtomic(s.path, next); err != nil {
		return err
	}
	s.data = next
	return nil
}

// Clone deep-copies d.
func (d *Data) Clone() *Data {
	b, err := json.Marshal(d)
	if err != nil {
		panic(err)
	}
	var c Data
	if err := json.Unmarshal(b, &c); err != nil {
		panic(err)
	}
	return &c
}

func writeAtomic(path string, d *Data) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".store-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
