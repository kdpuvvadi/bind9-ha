package render

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"bind9-manager/internal/config"
	"bind9-manager/internal/store"
)

// Validator checks rendered files before named loads them.
type Validator interface {
	CheckConf(path string) error
	CheckZone(zone, file string) error
}

type backup struct {
	content []byte
	existed bool
}

// Write renders named.conf and every zone file, validates the result and
// restores the previous files if validation fails. Zone files for zones
// that no longer exist are removed only after validation succeeds.
func Write(o config.Options, d *store.Data, p config.Paths, v Validator) error {
	conf, err := NamedConf(o, d, p)
	if err != nil {
		return err
	}
	if err := EnsureRPZFile(p.RPZFile()); err != nil {
		return err
	}
	files := map[string]string{p.Conf: conf}
	for _, z := range d.Zones {
		files[p.ZoneFile(z.Name)] = ZoneFile(z)
	}

	backups := map[string]backup{}
	for path := range files {
		b, err := os.ReadFile(path)
		backups[path] = backup{content: b, existed: err == nil}
	}
	restore := func() {
		for path, b := range backups {
			if b.existed {
				_ = writeFile(path, b.content)
			} else {
				_ = os.Remove(path)
			}
		}
	}

	for path, content := range files {
		if err := writeFile(path, []byte(content)); err != nil {
			restore()
			return err
		}
	}
	if err := validate(d, p, v); err != nil {
		restore()
		return err
	}
	removeStaleZoneFiles(p, files)
	return nil
}

func validate(d *store.Data, p config.Paths, v Validator) error {
	for _, z := range d.Zones {
		if err := v.CheckZone(z.Name, p.ZoneFile(z.Name)); err != nil {
			return fmt.Errorf("zone %s: %w", z.Name, err)
		}
	}
	if err := v.CheckConf(p.Conf); err != nil {
		return fmt.Errorf("named.conf: %w", err)
	}
	return nil
}

func removeStaleZoneFiles(p config.Paths, keep map[string]string) {
	matches, _ := filepath.Glob(filepath.Join(p.Zones, "*.zone"))
	for _, m := range matches {
		if _, ok := keep[m]; !ok && strings.HasSuffix(m, ".zone") {
			_ = os.Remove(m)
		}
	}
}

func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
