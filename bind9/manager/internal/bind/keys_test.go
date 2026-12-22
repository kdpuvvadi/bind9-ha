package bind

import (
	"path/filepath"
	"testing"
)

func TestEnsureKeyIsStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rndc.key")
	k1, err := EnsureKey(path, "rndc-key")
	if err != nil {
		t.Fatal(err)
	}
	k2, err := EnsureKey(path, "rndc-key")
	if err != nil {
		t.Fatal(err)
	}
	if k1 != k2 || k1.Name != "rndc-key" || k1.Algorithm != "hmac-sha256" || len(k1.Secret) != 44 {
		t.Fatalf("unexpected keys %+v %+v", k1, k2)
	}
}
