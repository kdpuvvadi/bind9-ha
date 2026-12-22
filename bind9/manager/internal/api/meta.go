package api

import (
	"errors"
	"net/http"

	"bind9-manager/internal/config"
	"bind9-manager/internal/ptr"
	"bind9-manager/internal/service"
	"bind9-manager/internal/tlscert"
)

type meta struct {
	RecordTypes      []string       `json:"record_types"`
	ServerAddresses  []string       `json:"server_addresses"`
	AutoPTR          bool           `json:"auto_ptr"`
	AutoReverseZones bool           `json:"auto_reverse_zones"`
	Forwarders       []string       `json:"forwarders"`
	PTRConflicts     []ptr.Conflict `json:"ptr_conflicts"`
	Publisher        string         `json:"publisher"`
	Encryption       tlscert.Status `json:"encryption"`
	// Ports maps container ports to host ports; empty outside the Supervisor.
	Ports map[string]*int `json:"ports"`
	// Hostname is this app's name on Home Assistant's internal network.
	Hostname string `json:"hostname"`
	// DoHProxyPort is the plain-HTTP DoH port for reverse proxies.
	DoHProxyPort int `json:"doh_proxy_port"`
}

func (s *Server) routeMeta() {
	s.mux.HandleFunc("GET /api/meta", s.getMeta)
	s.mux.HandleFunc("POST /api/actions/regenerate-ptr", s.regeneratePTR)
	s.mux.HandleFunc("POST /api/actions/reload", s.reload)
}

func (s *Server) reload(w http.ResponseWriter, _ *http.Request) {
	if s.RNDC == nil {
		writeErr(w, errors.New("rndc unavailable"))
		return
	}
	if err := s.RNDC.Reload(); err != nil {
		writeErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) getMeta(w http.ResponseWriter, _ *http.Request) {
	addrs, _ := s.Supervisor.PrimaryAddresses()
	self, _ := s.Supervisor.Self()
	if self.Network == nil {
		self.Network = map[string]*int{}
	}
	m := meta{
		Ports:            self.Network,
		Hostname:         self.Hostname,
		DoHProxyPort:     config.DoHProxyPort,
		RecordTypes:      service.RecordTypes,
		ServerAddresses:  addrs,
		AutoPTR:          s.Svc.Opts.AutoPTR,
		AutoReverseZones: s.Svc.Opts.AutoReverseZones,
		Forwarders:       s.Svc.Opts.Forwarders,
		PTRConflicts:     s.Svc.PTRReport().Conflicts,
		Publisher:        s.Publisher,
	}
	if s.Encryption != nil {
		m.Encryption = s.Encryption()
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) regeneratePTR(w http.ResponseWriter, _ *http.Request) {
	if err := s.Svc.Rebuild(); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Svc.PTRReport())
}
