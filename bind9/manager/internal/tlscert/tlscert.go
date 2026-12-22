// Package tlscert copies Home Assistant's certificate to where named can
// read it and reports what the certificate covers.
package tlscert

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"
)

// Info describes the certificate in use.
type Info struct {
	Names    []string  `json:"names"`
	NotAfter time.Time `json:"not_after"`
}

// Status is what the UI shows about encrypted DNS.
type Status struct {
	DoT bool `json:"dot"`
	DoH bool `json:"doh"`
	DoQ bool `json:"doq"`
	// DoHProxy is the plain-HTTP DoH listener for a reverse proxy.
	DoHProxy bool   `json:"doh_proxy"`
	Cert     *Info  `json:"cert,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Sync copies srcCert and srcKey to dstCert and dstKey when their content
// differs, after checking that they form a valid pair. The key copy is
// readable by the named group only. It reports whether anything changed.
func Sync(srcCert, srcKey, dstCert, dstKey string) (bool, error) {
	cert, err := os.ReadFile(srcCert)
	if err != nil {
		return false, err
	}
	key, err := os.ReadFile(srcKey)
	if err != nil {
		return false, err
	}
	if _, err := tls.X509KeyPair(cert, key); err != nil {
		return false, fmt.Errorf("%s and %s: %w", srcCert, srcKey, err)
	}
	changed := false
	for _, f := range []struct {
		path string
		data []byte
		mode os.FileMode
	}{{dstCert, cert, 0o644}, {dstKey, key, 0o640}} {
		if old, err := os.ReadFile(f.path); err == nil && bytes.Equal(old, f.data) {
			continue
		}
		if err := writeFile(f.path, f.data, f.mode); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

// Load parses a certificate chain file and returns the leaf's details.
func Load(certFile string) (Info, error) {
	b, err := os.ReadFile(certFile)
	if err != nil {
		return Info{}, err
	}
	var der []byte
	for der == nil {
		var block *pem.Block
		block, b = pem.Decode(b)
		if block == nil {
			return Info{}, errors.New("no certificate found")
		}
		if block.Type == "CERTIFICATE" {
			der = block.Bytes
		}
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return Info{}, err
	}
	names := leaf.DNSNames
	if len(names) == 0 && leaf.Subject.CommonName != "" {
		names = []string{leaf.Subject.CommonName}
	}
	return Info{Names: names, NotAfter: leaf.NotAfter}, nil
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if gid, ok := namedGID(); ok {
		_ = os.Chown(tmp, 0, gid)
	}
	return os.Rename(tmp, path)
}

func namedGID() (int, bool) {
	g, err := user.LookupGroup("named")
	if err != nil {
		return 0, false
	}
	gid, err := strconv.Atoi(g.Gid)
	return gid, err == nil
}
