package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"bind9-manager/internal/querylog"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

func (s *Server) routeQueryLog() {
	s.mux.HandleFunc("GET /api/querylog", s.searchQueryLog)
	s.mux.HandleFunc("DELETE /api/querylog", s.clearQueryLog)
	s.mux.HandleFunc("GET /api/querylog/settings", s.getQueryLogSettings)
	s.mux.HandleFunc("PUT /api/querylog/settings", s.putQueryLogSettings)
}

var errNoQueryLog = errors.New("query log unavailable")

type queryLogSettings struct {
	store.QueryLogSettings
	Usage querylog.Usage `json:"usage"`
}

func (s *Server) queryLogSettings() queryLogSettings {
	out := queryLogSettings{QueryLogSettings: s.Svc.QueryLogSettings()}
	if s.QueryLog != nil {
		out.Usage = s.QueryLog.Usage()
	}
	return out
}

func (s *Server) getQueryLogSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.queryLogSettings())
}

func (s *Server) putQueryLogSettings(w http.ResponseWriter, r *http.Request) {
	var q store.QueryLogSettings
	if err := decode(r, &q); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Svc.UpdateQueryLogSettings(q); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.queryLogSettings())
}

func (s *Server) searchQueryLog(w http.ResponseWriter, r *http.Request) {
	if s.QueryLog == nil {
		writeErr(w, errNoQueryLog)
		return
	}
	q := r.URL.Query()
	f := querylog.Filter{Search: q.Get("q"), Client: q.Get("client"), Type: q.Get("type"), Rcode: q.Get("rcode")}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if b := q.Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			writeErr(w, &service.ValidationError{Msg: "before must be an RFC 3339 timestamp"})
			return
		}
		f.Before = t
	}
	res, err := s.QueryLog.Search(f)
	if err != nil {
		writeErr(w, err)
		return
	}
	var clients []string
	for _, e := range res.Entries {
		clients = append(clients, e.Client)
	}
	names := s.Svc.ClientNames(clients)
	for i := range res.Entries {
		res.Entries[i].ClientName = names[res.Entries[i].Client]
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) clearQueryLog(w http.ResponseWriter, _ *http.Request) {
	if s.QueryLog == nil {
		writeErr(w, errNoQueryLog)
		return
	}
	if err := s.QueryLog.Clear(); err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}
