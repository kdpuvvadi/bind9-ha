package api

import (
	"errors"
	"net/http"
	"strconv"

	"bind9-manager/internal/cache"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
)

func (s *Server) routeCache() {
	s.mux.HandleFunc("GET /api/cache/settings", s.getCacheSettings)
	s.mux.HandleFunc("PUT /api/cache/settings", s.putCacheSettings)
	s.mux.HandleFunc("POST /api/cache/flush", s.flushCache)
	s.mux.HandleFunc("GET /api/cache/search", s.searchCache)
}

func (s *Server) getCacheSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Svc.CacheSettings())
}

func (s *Server) putCacheSettings(w http.ResponseWriter, r *http.Request) {
	var c store.CacheSettings
	if err := decode(r, &c); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Svc.UpdateCacheSettings(c); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Svc.CacheSettings())
}

type flushRequest struct {
	Name string `json:"name"`
	Tree bool   `json:"tree"`
}

func (s *Server) flushCache(w http.ResponseWriter, r *http.Request) {
	if s.Cache == nil {
		writeErr(w, errors.New("cache control unavailable"))
		return
	}
	var req flushRequest
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			writeErr(w, err)
			return
		}
	}
	var err error
	if req.Name == "" {
		err = s.Cache.FlushAll()
	} else {
		err = s.Cache.Flush(req.Name, req.Tree)
	}
	if errors.Is(err, cache.ErrInvalidName) {
		err = &service.ValidationError{Msg: req.Name + " is not a valid domain name"}
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) searchCache(w http.ResponseWriter, r *http.Request) {
	if s.Cache == nil {
		writeErr(w, errors.New("cache control unavailable"))
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	res, err := s.Cache.Search(r.URL.Query().Get("q"), limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
