package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"bind9-manager/internal/config"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
	"bind9-manager/internal/supervisor"
)

type fakeSupervisor struct {
	mu        sync.Mutex
	options   json.RawMessage
	restarted bool
}

func (f *fakeSupervisor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method + " " + r.URL.Path {
	case "GET /addons/self/info":
		_ = json.NewEncoder(w).Encode(map[string]any{"result": "ok", "data": map[string]any{"options": f.options}})
	case "POST /addons/self/options":
		var body struct {
			Options json.RawMessage `json:"options"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.options = body.Options
		_, _ = w.Write([]byte(`{"result":"ok","data":{}}`))
	case "POST /addons/self/restart":
		f.restarted = true
		_, _ = w.Write([]byte(`{"result":"ok","data":{}}`))
	default:
		http.NotFound(w, r)
	}
}

func TestSettingsOptions(t *testing.T) {
	t.Setenv("BIND9_DEV", "")
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	running := config.Defaults()
	fake := &fakeSupervisor{}
	fake.options, _ = json.Marshal(running)
	ts := httptest.NewServer(fake)
	defer ts.Close()
	sup := &supervisor.Client{Base: ts.URL, HTTP: ts.Client()}
	svc := service.New(st, running, config.NewPaths(dir), noopValidator{}, nil)
	h := (&Server{Svc: svc, Supervisor: sup}).Handler()

	var v optionsView
	_ = json.NewDecoder(call(t, h, "GET", "/api/settings/options", nil).Body).Decode(&v)
	if v.RestartRequired || !v.Supervised || len(v.Options.Forwarders) != 2 {
		t.Fatalf("initial: %+v", v)
	}

	bad := running
	bad.Forwarders = []string{"dns.google"}
	if rec := call(t, h, "PUT", "/api/settings/options", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("hostname forwarder: %d", rec.Code)
	}
	bad = running
	bad.PublishInterval = 1
	if rec := call(t, h, "PUT", "/api/settings/options", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("publish interval: %d", rec.Code)
	}

	next := running
	next.Forwarders = []string{"192.168.250.2", ""}
	next.DoT = true
	rec := call(t, h, "PUT", "/api/settings/options", next)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	_ = json.NewDecoder(call(t, h, "GET", "/api/settings/options", nil).Body).Decode(&v)
	if !v.RestartRequired || !v.Options.DoT || len(v.Options.Forwarders) != 1 {
		t.Fatalf("after save: %+v", v)
	}
	var stored map[string]any
	_ = json.Unmarshal(fake.options, &stored)
	if stored["dot"] != true || stored["reverse_v4_prefix"] == nil {
		t.Fatalf("supervisor got %s", fake.options)
	}

	if rec := call(t, h, "POST", "/api/settings/restart", nil); rec.Code != http.StatusAccepted {
		t.Fatalf("restart: %d", rec.Code)
	}
}

func TestSettingsWithoutSupervisor(t *testing.T) {
	t.Setenv("BIND9_DEV", "")
	dir := t.TempDir()
	st, _ := store.Open(filepath.Join(dir, "store.json"))
	paths := config.NewPaths(dir)
	svc := service.New(st, config.Defaults(), paths, noopValidator{}, nil)
	h := (&Server{Svc: svc}).Handler()

	next := config.Defaults()
	next.LogLevel = "debug"
	if rec := call(t, h, "PUT", "/api/settings/options", next); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	got, err := config.Load(paths.Options)
	if err != nil || got.LogLevel != "debug" {
		t.Fatalf("options.json: %+v %v", got, err)
	}
	if rec := call(t, h, "POST", "/api/settings/restart", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("restart without supervisor: %d", rec.Code)
	}
}
