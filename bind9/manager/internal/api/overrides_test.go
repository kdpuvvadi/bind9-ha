package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"bind9-manager/internal/override"
)

func TestOverrideAndCacheEndpoints(t *testing.T) {
	h := testServer(t)
	rec := call(t, h, "POST", "/api/overrides", map[string]any{"hostname": "www.google.com", "min_ttl": 3600})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "POST", "/api/overrides", map[string]any{"hostname": "www.google.com", "min_ttl": 3600}); rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate: %d", rec.Code)
	}
	var list []override.Status
	_ = json.NewDecoder(call(t, h, "GET", "/api/overrides", nil).Body).Decode(&list)
	if len(list) != 1 || list[0].State != override.StatePending || list[0].MinTTL != 3600 {
		t.Fatalf("list: %+v", list)
	}

	if rec := call(t, h, "PUT", "/api/cache/settings", map[string]any{"min_cache_ttl": 300, "max_cache_ttl": 86400, "max_ncache_ttl": 3600, "max_cache_size": "90%"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("min-cache-ttl above 90 must be rejected: %d", rec.Code)
	}
	if rec := call(t, h, "PUT", "/api/cache/settings", map[string]any{"min_cache_ttl": 60, "max_cache_ttl": 86400, "max_ncache_ttl": 3600, "max_cache_size": "90%", "serve_stale": true, "max_stale_ttl": 3600}); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
}
