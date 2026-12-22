package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"bind9-manager/internal/config"
	"bind9-manager/internal/render"
	"bind9-manager/internal/service"
	"bind9-manager/internal/store"
	"bind9-manager/internal/supervisor"
)

// optionsView is the app options as saved, and whether they differ from
// the options the running app started with.
type optionsView struct {
	Options         config.Options `json:"options"`
	RestartRequired bool           `json:"restart_required"`
	Supervised      bool           `json:"supervised"`
}

func (s *Server) routeSettings() {
	s.mux.HandleFunc("GET /api/settings/options", s.getOptions)
	s.mux.HandleFunc("PUT /api/settings/options", s.putOptions)
	s.mux.HandleFunc("POST /api/settings/restart", s.restart)
}

// savedOptions reads the Supervisor's copy of the options, or options.json
// when running outside the Supervisor.
func (s *Server) savedOptions() (config.Options, error) {
	raw, err := s.Supervisor.Options()
	if errors.Is(err, supervisor.ErrUnavailable) {
		return config.Load(s.Svc.Paths.Options)
	}
	if err != nil {
		return config.Options{}, err
	}
	o := config.Defaults()
	if err := json.Unmarshal(raw, &o); err != nil {
		return config.Options{}, err
	}
	return o, nil
}

func (s *Server) view(saved config.Options) optionsView {
	return optionsView{
		Options:         normalize(saved),
		RestartRequired: !sameOptions(saved, s.Svc.Opts),
		Supervised:      s.Supervisor != nil,
	}
}

func (s *Server) getOptions(w http.ResponseWriter, _ *http.Request) {
	o, err := s.savedOptions()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.view(o))
}

func (s *Server) putOptions(w http.ResponseWriter, r *http.Request) {
	o := config.Defaults()
	if err := decode(r, &o); err != nil {
		writeErr(w, err)
		return
	}
	o, err := s.saveOptions(o)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.view(o))
}

// saveOptions validates and stores app options for the next restart.
func (s *Server) saveOptions(o config.Options) (config.Options, error) {
	o = normalize(o)
	if err := o.Validate(); err != nil {
		return o, &service.ValidationError{Msg: err.Error()}
	}
	if _, err := render.NamedConf(o, &store.Data{}, s.Svc.Paths); err != nil {
		return o, &service.ValidationError{Msg: err.Error()}
	}
	err := s.Supervisor.SetOptions(o)
	if errors.Is(err, supervisor.ErrUnavailable) {
		err = writeOptionsFile(s.Svc.Paths.Options, o)
	}
	return o, err
}

func (s *Server) restart(w http.ResponseWriter, _ *http.Request) {
	if s.Supervisor == nil {
		writeErr(w, &service.ValidationError{Msg: "not running under the Supervisor; restart the manager yourself"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	// Respond before the Supervisor stops this process.
	go func() {
		time.Sleep(500 * time.Millisecond)
		if err := s.Supervisor.Restart(); err != nil {
			slog.Error("restart app", "err", err)
		}
	}()
}

// normalize turns nil lists into empty ones so saved and running options
// compare equal and the UI always gets arrays.
func normalize(o config.Options) config.Options {
	for _, l := range []*[]string{&o.Forwarders, &o.BootstrapDNS, &o.AllowQuery, &o.AllowRecursion, &o.TrustedProxies} {
		var clean []string
		for _, v := range *l {
			if v != "" {
				clean = append(clean, v)
			}
		}
		if clean == nil {
			clean = []string{}
		}
		*l = clean
	}
	return o
}

func sameOptions(a, b config.Options) bool {
	ja, _ := json.Marshal(normalize(a))
	jb, _ := json.Marshal(normalize(b))
	return string(ja) == string(jb)
}

func writeOptionsFile(path string, o config.Options) error {
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
