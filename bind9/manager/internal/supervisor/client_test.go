package supervisor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPorts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/addons/self/info" || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"result":"ok","data":{"hostname":"b6024829-bind9","network":{"53/udp":53,"853/tcp":8853,"443/tcp":null}}}`))
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Token: "tok", HTTP: srv.Client()}
	ports, err := c.Ports()
	if err != nil {
		t.Fatal(err)
	}
	if p := ports["853/tcp"]; p == nil || *p != 8853 {
		t.Errorf("853/tcp = %v, want 8853", p)
	}
	if p, ok := ports["443/tcp"]; !ok || p != nil {
		t.Errorf("443/tcp should be present and disabled, got %v", p)
	}

	if info, err := c.Self(); err != nil || info.Hostname != "b6024829-bind9" {
		t.Errorf("Self = %+v, %v", info, err)
	}

	var none *Client
	if _, err := none.Ports(); !errors.Is(err, ErrUnavailable) {
		t.Errorf("nil client: %v", err)
	}
}
