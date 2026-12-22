package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// WriteTestPair writes a self-signed certificate for names into dir and
// returns the cert and key paths.
func WriteTestPair(t *testing.T, dir string, names ...string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: names[0]},
		DNSNames:     names,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(90 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestSyncAndLoad(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	cert, key := WriteTestPair(t, src, "ha.example.net", "dns.example.net")
	dstCert, dstKey := filepath.Join(dst, "cert.pem"), filepath.Join(dst, "key.pem")

	changed, err := Sync(cert, key, dstCert, dstKey)
	if err != nil || !changed {
		t.Fatalf("first sync: changed=%v err=%v", changed, err)
	}
	if changed, err = Sync(cert, key, dstCert, dstKey); err != nil || changed {
		t.Fatalf("second sync: changed=%v err=%v", changed, err)
	}

	info, err := Load(dstCert)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Names) != 2 || info.Names[0] != "ha.example.net" {
		t.Fatalf("names = %v", info.Names)
	}
	if time.Until(info.NotAfter) < 80*24*time.Hour {
		t.Fatalf("not after = %v", info.NotAfter)
	}

	cert2, _ := WriteTestPair(t, t.TempDir(), "other.example.net")
	if _, err := Sync(cert2, key, dstCert, dstKey); err == nil {
		t.Fatal("expected error for mismatched key")
	}
}
