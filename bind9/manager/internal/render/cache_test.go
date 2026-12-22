package render

import (
	"strings"
	"testing"

	"bind9-manager/internal/config"
	"bind9-manager/internal/store"
)

func TestNamedConfCacheOptions(t *testing.T) {
	d := &store.Data{Cache: store.DefaultCacheSettings()}
	d.Cache.MinCacheTTL = 60
	out, err := NamedConf(config.Defaults(), d, config.NewPaths("/data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"min-cache-ttl 60;", "stale-answer-enable yes;", "max-stale-ttl 86400;", "max-cache-size 90%;"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	d.Cache.ServeStale = false
	out, _ = NamedConf(config.Defaults(), d, config.NewPaths("/data"))
	if !strings.Contains(out, "stale-answer-enable no;") || strings.Contains(out, "max-stale-ttl") {
		t.Error("serve-stale disabled not rendered")
	}
}

func TestValidateCache(t *testing.T) {
	base := store.DefaultCacheSettings()
	bad := []func(c *store.CacheSettings){
		func(c *store.CacheSettings) { c.MinCacheTTL = 300 },
		func(c *store.CacheSettings) { c.MinNCacheTTL = 91 },
		func(c *store.CacheSettings) { c.MinCacheTTL = 60; c.MaxCacheTTL = 30 },
		func(c *store.CacheSettings) { c.MaxCacheSize = "lots" },
	}
	for i, mod := range bad {
		c := base
		mod(&c)
		if ValidateCache(c) == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
	for _, size := range []string{"512m", "2G", "50%", "unlimited"} {
		c := base
		c.MaxCacheSize = size
		if err := ValidateCache(c); err != nil {
			t.Errorf("%s: %v", size, err)
		}
	}
}
