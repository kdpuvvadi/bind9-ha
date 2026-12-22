package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"bind9-manager/internal/config"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

func TestBackupRoundTripAndZoneTransfer(t *testing.T) {
	t.Setenv("BIND9_DEV", "")
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(st, config.Defaults(), config.NewPaths(dir), noopValidator{}, nil)
	h := (&Server{Svc: svc}).Handler()

	rec := call(t, h, "POST", "/api/zones/import", map[string]string{
		"name": "home.lan",
		"text": "$TTL 3600\n@ IN SOA ns1.home.lan. hostmaster.home.lan. 1 3600 600 1209600 300\n@ IN NS ns1\nns1 IN A 192.168.1.2\nnas IN A 192.168.1.10\n",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	var res service.ImportResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Created || res.Added != 3 {
		t.Fatalf("import result: %+v", res)
	}

	rec = call(t, h, "GET", "/api/zones/home.lan/file?download=1", nil)
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="home.lan.zone"`) {
		t.Fatalf("content disposition: %q", cd)
	}
	if !strings.Contains(rec.Body.String(), "nas\t\tIN\tA\t192.168.1.10") {
		t.Fatalf("zone file:\n%s", rec.Body)
	}

	rec = call(t, h, "GET", "/api/backup", nil)
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "bind9-backup-") {
		t.Fatalf("backup headers: %v", rec.Header())
	}
	var b backup
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Format != backupFormat || b.Options == nil {
		t.Fatalf("backup: %v %+v", err, b)
	}

	if _, err := svc.CreateZone(service.ZoneRequest{Name: "extra.lan", PrimaryNS: "ns.example.com"}); err != nil {
		t.Fatal(err)
	}
	rec = call(t, h, "POST", "/api/backup/restore", map[string]any{"backup": b, "restore_options": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if svc.Store.Snapshot().FindZone("extra.lan") != nil || svc.Store.Snapshot().FindZone("home.lan") == nil {
		t.Fatal("restore should bring back the backed-up zones only")
	}

	if rec := call(t, h, "POST", "/api/backup/restore", map[string]any{"backup": map[string]any{"format": "other"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("foreign file: %d", rec.Code)
	}
}
