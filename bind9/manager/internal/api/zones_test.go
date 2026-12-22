package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"bind9-manager/internal/config"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

type noopValidator struct{}

func (noopValidator) CheckConf(string) error         { return nil }
func (noopValidator) CheckZone(string, string) error { return nil }

func testServer(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("BIND9_DEV", "")
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(st, config.Defaults(), config.NewPaths(dir), noopValidator{}, nil)
	return (&Server{Svc: svc}).Handler()
}

func call(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "172.30.32.2:40000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestZoneAndRecordEndpoints(t *testing.T) {
	h := testServer(t)
	if rec := call(t, h, "POST", "/api/zones", map[string]any{"name": "home.lan", "ns_address": "192.168.1.2"}); rec.Code != http.StatusCreated {
		t.Fatalf("create zone: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "POST", "/api/zones", map[string]any{"name": "bad zone"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad zone: %d %s", rec.Code, rec.Body)
	}
	rec := call(t, h, "POST", "/api/zones/home.lan/records", map[string]any{"name": "nas", "type": "A", "value": "192.168.1.20"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add record: %d %s", rec.Code, rec.Body)
	}
	var zones []zoneSummary
	_ = json.NewDecoder(call(t, h, "GET", "/api/zones", nil).Body).Decode(&zones)
	if len(zones) != 2 || zones[0].Name != "home.lan" || zones[1].RecordCount != 2 {
		t.Fatalf("zones: %+v", zones)
	}
	if rec := call(t, h, "GET", "/api/zones/1.168.192.in-addr.arpa/file", nil); !bytes.Contains(rec.Body.Bytes(), []byte("nas.home.lan.")) {
		t.Fatalf("reverse zone file: %s", rec.Body)
	}
	if rec := call(t, h, "DELETE", "/api/zones/nope.lan", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing: %d", rec.Code)
	}
}

func TestIngressOnly(t *testing.T) {
	h := testServer(t)
	req := httptest.NewRequest("GET", "/api/zones", nil)
	req.RemoteAddr = "192.168.1.50:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
}
