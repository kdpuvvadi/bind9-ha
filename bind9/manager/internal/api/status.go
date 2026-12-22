package api

import (
	"net/http"

	"bind9-manager/internal/monitor"
)

func (s *Server) routeStatus() {
	s.mux.HandleFunc("GET /api/status", s.getStatus)
	s.mux.HandleFunc("POST /api/status/refresh", s.refreshStatus)
	s.mux.HandleFunc("POST /api/status/reset", s.resetStatus)
}

func (s *Server) resetStatus(w http.ResponseWriter, r *http.Request) {
	if s.Monitor == nil {
		writeJSON(w, http.StatusOK, monitor.Snapshot{})
		return
	}
	s.Monitor.ResetTotals()
	writeJSON(w, http.StatusOK, s.Monitor.Collect(r.Context()))
}

func (s *Server) getStatus(w http.ResponseWriter, _ *http.Request) {
	if s.Monitor == nil {
		writeJSON(w, http.StatusOK, monitor.Snapshot{})
		return
	}
	snap := s.Monitor.Last()
	if snap.Time.IsZero() {
		snap = s.Monitor.Collect(s.ctx())
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) refreshStatus(w http.ResponseWriter, r *http.Request) {
	if s.Monitor == nil {
		writeJSON(w, http.StatusOK, monitor.Snapshot{})
		return
	}
	writeJSON(w, http.StatusOK, s.Monitor.Collect(r.Context()))
}
