package api

import (
	"net/http"

	"bind9-manager/internal/override"
	"bind9-manager/internal/service"
)

func (s *Server) routeOverrides() {
	s.mux.HandleFunc("GET /api/overrides", s.listOverrides)
	s.mux.HandleFunc("POST /api/overrides", s.createOverride)
	s.mux.HandleFunc("PUT /api/overrides/{id}", s.updateOverride)
	s.mux.HandleFunc("DELETE /api/overrides/{id}", s.deleteOverride)
	s.mux.HandleFunc("POST /api/overrides/{id}/refresh", s.refreshOverride)
}

// overrideStatuses merges stored rules with the engine's live state.
func (s *Server) overrideStatuses() []override.Status {
	live := map[string]override.Status{}
	if s.Overrides != nil {
		for _, st := range s.Overrides.Statuses() {
			live[st.ID] = st
		}
	}
	rules := s.Svc.Overrides()
	out := make([]override.Status, 0, len(rules))
	for _, r := range rules {
		st, ok := live[r.ID]
		if !ok {
			st = override.Status{ID: r.ID, State: override.StatePending}
			if !r.Enabled {
				st.State = override.StateDisabled
			}
		}
		st.Hostname, st.MinTTL, st.Enabled = r.Hostname, r.MinTTL, r.Enabled
		if st.Records == nil {
			st.Records = []string{}
		}
		out = append(out, st)
	}
	return out
}

func (s *Server) listOverrides(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.overrideStatuses())
}

func (s *Server) createOverride(w http.ResponseWriter, r *http.Request) {
	var req service.OverrideRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	o, err := s.Svc.CreateOverride(req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) updateOverride(w http.ResponseWriter, r *http.Request) {
	var req service.OverrideRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	o, err := s.Svc.UpdateOverride(r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) deleteOverride(w http.ResponseWriter, r *http.Request) {
	if err := s.Svc.DeleteOverride(r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) refreshOverride(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.Overrides == nil || !s.Overrides.Refresh(id) {
		writeErr(w, service.ErrNotFound)
		return
	}
	for _, st := range s.overrideStatuses() {
		if st.ID == id {
			writeJSON(w, http.StatusOK, st)
			return
		}
	}
	writeErr(w, service.ErrNotFound)
}
