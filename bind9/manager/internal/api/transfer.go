package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"bind9-manager/internal/config"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

const backupFormat = "bind9-ha-backup"

// backup is the full export file. Query logs, statistics and TSIG keys are
// not included.
type backup struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	ExportedAt time.Time       `json:"exported_at"`
	Options    *config.Options `json:"options,omitempty"`
	Data       *store.Data     `json:"data"`
}

func (s *Server) routeTransfer() {
	s.mux.HandleFunc("POST /api/zones/import", s.importZone)
	s.mux.HandleFunc("GET /api/backup", s.exportBackup)
	s.mux.HandleFunc("POST /api/backup/restore", s.restoreBackup)
}

func attachment(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
}

func (s *Server) importZone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Text string `json:"text"`
		Mode string `json:"mode"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	res, err := s.Svc.ImportZone(req.Name, req.Text, req.Mode)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) exportBackup(w http.ResponseWriter, _ *http.Request) {
	b := backup{Format: backupFormat, Version: 1, ExportedAt: time.Now().UTC(), Data: s.Svc.Store.Snapshot()}
	if o, err := s.savedOptions(); err == nil {
		o = normalize(o)
		b.Options = &o
	}
	attachment(w, "bind9-backup-"+time.Now().Format("2006-01-02")+".json")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(b)
}

type restoreResult struct {
	Zones           int  `json:"zones"`
	Overrides       int  `json:"overrides"`
	OptionsRestored bool `json:"options_restored"`
	RestartRequired bool `json:"restart_required"`
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Backup         backup `json:"backup"`
		RestoreOptions bool   `json:"restore_options"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20))
	if err := dec.Decode(&req); err != nil {
		writeErr(w, &service.ValidationError{Msg: "not a valid backup file: " + err.Error()})
		return
	}
	b := req.Backup
	if b.Format != backupFormat || b.Data == nil {
		writeErr(w, &service.ValidationError{Msg: "not a BIND9 app backup file"})
		return
	}
	if b.Version > 1 {
		writeErr(w, &service.ValidationError{Msg: "this backup was made by a newer version of the app; update the app first"})
		return
	}
	if req.RestoreOptions && b.Options != nil {
		// Validate options before touching the zones, so a bad file changes nothing.
		o := normalize(*b.Options)
		if err := o.Validate(); err != nil {
			writeErr(w, &service.ValidationError{Msg: "backup options: " + err.Error()})
			return
		}
	}
	if err := s.Svc.Restore(b.Data); err != nil {
		writeErr(w, err)
		return
	}
	d := s.Svc.Store.Snapshot()
	res := restoreResult{Zones: len(d.Zones), Overrides: len(d.Overrides)}
	if req.RestoreOptions && b.Options != nil {
		saved, err := s.saveOptions(*b.Options)
		if err != nil {
			writeErr(w, fmt.Errorf("zones restored, but saving app options failed: %w", err))
			return
		}
		res.OptionsRestored = true
		res.RestartRequired = !sameOptions(saved, s.Svc.Opts)
	}
	writeJSON(w, http.StatusOK, res)
}

// zoneFileName is the download name for a zone, e.g. home.lan.zone.
func zoneFileName(z *store.Zone) string { return z.Name + ".zone" }
