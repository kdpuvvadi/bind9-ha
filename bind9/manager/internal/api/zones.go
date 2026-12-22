package api

import (
	"net/http"
	"sort"

	"bind9-manager/internal/render"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

type zoneSummary struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	CIDR        string `json:"cidr,omitempty"`
	Auto        bool   `json:"auto"`
	TTL         uint32 `json:"ttl"`
	Serial      uint32 `json:"serial"`
	RecordCount int    `json:"record_count"`
}

func (s *Server) routeZones() {
	m := s.mux
	m.HandleFunc("GET /api/zones", s.listZones)
	m.HandleFunc("POST /api/zones", s.createZone)
	m.HandleFunc("GET /api/zones/{zone}", s.getZone)
	m.HandleFunc("PUT /api/zones/{zone}", s.updateZone)
	m.HandleFunc("DELETE /api/zones/{zone}", s.deleteZone)
	m.HandleFunc("GET /api/zones/{zone}/file", s.zoneFile)
	m.HandleFunc("POST /api/zones/{zone}/records", s.addRecord)
	m.HandleFunc("PUT /api/zones/{zone}/records/{id}", s.updateRecord)
	m.HandleFunc("DELETE /api/zones/{zone}/records/{id}", s.deleteRecord)
}

func (s *Server) listZones(w http.ResponseWriter, _ *http.Request) {
	d := s.Svc.Store.Snapshot()
	out := make([]zoneSummary, 0, len(d.Zones))
	for _, z := range d.Zones {
		out = append(out, zoneSummary{z.Name, z.Kind, z.CIDR, z.Auto, z.TTL, z.SOA.Serial, len(z.Records)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == store.KindForward
		}
		return out[i].Name < out[j].Name
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createZone(w http.ResponseWriter, r *http.Request) {
	var req service.ZoneRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	z, err := s.Svc.CreateZone(req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, z)
}

func (s *Server) getZone(w http.ResponseWriter, r *http.Request) {
	z := s.Svc.Store.Snapshot().FindZone(r.PathValue("zone"))
	if z == nil {
		writeErr(w, service.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, z)
}

func (s *Server) updateZone(w http.ResponseWriter, r *http.Request) {
	var req service.ZoneRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Svc.UpdateZone(r.PathValue("zone"), req); err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) deleteZone(w http.ResponseWriter, r *http.Request) {
	if err := s.Svc.DeleteZone(r.PathValue("zone")); err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) zoneFile(w http.ResponseWriter, r *http.Request) {
	z := s.Svc.Store.Snapshot().FindZone(r.PathValue("zone"))
	if z == nil {
		writeErr(w, service.ErrNotFound)
		return
	}
	if r.URL.Query().Get("download") != "" {
		attachment(w, zoneFileName(z))
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(render.ZoneFile(z)))
}

func (s *Server) addRecord(w http.ResponseWriter, r *http.Request) {
	var rec store.Record
	if err := decode(r, &rec); err != nil {
		writeErr(w, err)
		return
	}
	out, err := s.Svc.AddRecord(r.PathValue("zone"), rec)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) updateRecord(w http.ResponseWriter, r *http.Request) {
	var rec store.Record
	if err := decode(r, &rec); err != nil {
		writeErr(w, err)
		return
	}
	out, err := s.Svc.UpdateRecord(r.PathValue("zone"), r.PathValue("id"), rec)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteRecord(w http.ResponseWriter, r *http.Request) {
	if err := s.Svc.DeleteRecord(r.PathValue("zone"), r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}
