package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"bind9-manager/internal/config"
	"bind9-manager/internal/querylog"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

func TestQueryLogEndpoints(t *testing.T) {
	t.Setenv("BIND9_DEV", "")
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(st, config.Defaults(), config.NewPaths(dir), noopValidator{}, nil)
	ql := &querylog.Log{Dir: filepath.Join(dir, "querylog")}
	t.Cleanup(ql.Close)
	h := (&Server{Svc: svc, QueryLog: ql}).Handler()

	now := time.Now().UTC()
	ql.Append(querylog.Entry{Time: now.Add(-time.Minute), Client: "10.0.0.5", Name: "google.com", Type: "A"})
	ql.Append(querylog.Entry{Time: now, Client: "10.0.0.6", Name: "github.com", Type: "AAAA"})

	_ = st.Update(func(d *store.Data) error {
		d.Zones = append(d.Zones, &store.Zone{Name: "0.0.10.in-addr.arpa", Kind: store.KindReverse,
			Records: []*store.Record{{ID: "p", Name: "6", Type: "PTR", Value: "laptop.home.lan."}}})
		return nil
	})

	var res querylog.Result
	_ = json.NewDecoder(call(t, h, "GET", "/api/querylog?q=git", nil).Body).Decode(&res)
	if len(res.Entries) != 1 || res.Entries[0].Name != "github.com" || res.Entries[0].ClientName != "laptop.home.lan" {
		t.Fatalf("search: %+v", res)
	}
	_ = json.NewDecoder(call(t, h, "GET", "/api/querylog", nil).Body).Decode(&res)
	if len(res.Entries) != 2 || res.Entries[1].ClientName != "" {
		t.Fatalf("client without a PTR got a name: %+v", res)
	}
	if rec := call(t, h, "GET", "/api/querylog?before=yesterday", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad cursor: %d", rec.Code)
	}

	var s struct {
		Enabled       bool           `json:"enabled"`
		RetentionDays int            `json:"retention_days"`
		Usage         querylog.Usage `json:"usage"`
	}
	_ = json.NewDecoder(call(t, h, "GET", "/api/querylog/settings", nil).Body).Decode(&s)
	if !s.Enabled || s.RetentionDays != 7 || s.Usage.Days != 1 {
		t.Fatalf("defaults: %+v", s)
	}
	if rec := call(t, h, "PUT", "/api/querylog/settings", map[string]any{"enabled": false, "retention_days": 0}); rec.Code != http.StatusBadRequest {
		t.Fatalf("zero retention: %d", rec.Code)
	}
	rec := call(t, h, "PUT", "/api/querylog/settings", map[string]any{"enabled": false, "retention_days": 30})
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if got := svc.QueryLogSettings(); got.Enabled || got.RetentionDays != 30 {
		t.Fatalf("stored: %+v", got)
	}

	if rec := call(t, h, "DELETE", "/api/querylog", nil); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d", rec.Code)
	}
	_ = json.NewDecoder(call(t, h, "GET", "/api/querylog", nil).Body).Decode(&res)
	if len(res.Entries) != 0 {
		t.Fatalf("not cleared: %+v", res)
	}
}
