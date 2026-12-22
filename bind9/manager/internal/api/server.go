// Package api serves the JSON API and the embedded web UI over Ingress.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"bind9-manager/internal/bind"
	"bind9-manager/internal/cache"
	"bind9-manager/internal/monitor"
	"bind9-manager/internal/override"
	"bind9-manager/internal/querylog"
	"bind9-manager/internal/service"
	"bind9-manager/internal/supervisor"
)

// ingressGateway is the Supervisor's Ingress proxy address.
const ingressGateway = "172.30.32.2"

// Server holds the API dependencies. Optional components may be nil.
type Server struct {
	Svc        *service.Service
	Supervisor *supervisor.Client
	Static     fs.FS
	Cache      *cache.Controller
	Overrides  *override.Engine
	RNDC       *bind.RNDC
	Monitor    *monitor.Monitor
	Publisher  string
	QueryLog   *querylog.Log
	// Context bounds background work started by handlers.
	Context context.Context

	mux *http.ServeMux
}

func (s *Server) ctx() context.Context {
	if s.Context != nil {
		return s.Context
	}
	return context.Background()
}

// Handler builds the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.mux = http.NewServeMux()
	s.routeZones()
	s.routeMeta()
	s.routeCache()
	s.routeOverrides()
	s.routeStatus()
	s.routeQueryLog()
	if s.Static != nil {
		s.mux.Handle("GET /", http.FileServerFS(s.Static))
	}
	return logRequests(ingressOnly(s.mux))
}

// ingressOnly rejects requests that do not come through the Ingress proxy.
// BIND9_DEV=1 disables the check for local development.
func ingressOnly(next http.Handler) http.Handler {
	dev := os.Getenv("BIND9_DEV") == "1"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if !dev && host != ingressGateway && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if r.Method != http.MethodGet {
			slog.Info("api", "method", r.Method, "path", r.URL.Path, "took", time.Since(start).Round(time.Millisecond))
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	switch {
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": ve.Msg})
	case errors.Is(err, service.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		slog.Error("api", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return &service.ValidationError{Msg: "invalid JSON body: " + err.Error()}
	}
	return nil
}

func ok(w http.ResponseWriter) { writeJSON(w, http.StatusOK, map[string]bool{"ok": true}) }
