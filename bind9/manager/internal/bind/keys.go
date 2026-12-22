package bind

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
)

// TSIGKey is a named key statement.
type TSIGKey struct {
	Name      string
	Algorithm string
	Secret    string
}

var (
	keyNameRe   = regexp.MustCompile(`key\s+"([^"]+)"`)
	keyAlgRe    = regexp.MustCompile(`algorithm\s+([\w-]+)\s*;`)
	keySecretRe = regexp.MustCompile(`secret\s+"([^"]+)"`)
)

// EnsureKey creates an hmac-sha256 key file at path if it does not exist,
// then returns the key it contains.
func EnsureKey(path, name string) (TSIGKey, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return TSIGKey{}, err
		}
		k := TSIGKey{Name: name, Algorithm: "hmac-sha256", Secret: base64.StdEncoding.EncodeToString(secret)}
		body := fmt.Sprintf("key \"%s\" {\n\talgorithm %s;\n\tsecret \"%s\";\n};\n", k.Name, k.Algorithm, k.Secret)
		if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
			return TSIGKey{}, err
		}
	}
	return ReadKey(path)
}

// ReadKey parses a key file written by EnsureKey or tsig-keygen.
func ReadKey(path string) (TSIGKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return TSIGKey{}, err
	}
	n, a, s := keyNameRe.FindSubmatch(b), keyAlgRe.FindSubmatch(b), keySecretRe.FindSubmatch(b)
	if n == nil || a == nil || s == nil {
		return TSIGKey{}, fmt.Errorf("%s: not a valid key file", path)
	}
	return TSIGKey{Name: string(n[1]), Algorithm: string(a[1]), Secret: string(s[1])}, nil
}
