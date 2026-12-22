package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticSPAFallback(t *testing.T) {
	t.Setenv("BIND9_DEV", "")
	static := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html>\n<html>\n<head>\n<title>x</title>\n</head></html>")},
		"app.js":     {Data: []byte("console.log(1)")},
	}
	h := (&Server{Svc: nil, Static: static}).Handler()
	get := func(path, ingress string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "172.30.32.2:40000"
		if ingress != "" {
			req.Header.Set("X-Ingress-Path", ingress)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	for _, p := range []string{"/", "/queries", "/zones/home.lan"} {
		rec := get(p, "/api/hassio_ingress/abc_DEF-123")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<base href="/api/hassio_ingress/abc_DEF-123/">`) {
			t.Fatalf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if body := get("/queries", `/evil"><script>`).Body.String(); !strings.Contains(body, `<base href="/">`) {
		t.Fatalf("untrusted ingress path used: %s", body)
	}
	if body := get("/app.js", "").Body.String(); body != "console.log(1)" {
		t.Fatalf("asset: %q", body)
	}
	if rec := get("/api/nope", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "not found") {
		t.Fatalf("unknown api: %d %s", rec.Code, rec.Body)
	}
}
