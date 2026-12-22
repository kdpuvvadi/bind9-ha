package render

import (
	"os"
	"path/filepath"
)

// RPZZone is the response policy zone holding TTL overrides.
const RPZZone = "ttl-override.rpz"

// rpzSeed is written once; afterwards named owns the zone through dynamic
// updates and its journal. The client-ip rules let the manager's own
// lookups from localhost see real upstream answers.
const rpzSeed = `$TTL 60
@	IN	SOA	localhost. hostmaster.localhost. ( 1 3600 600 86400 60 )
@	IN	NS	localhost.
32.1.0.0.127.rpz-client-ip	IN	CNAME	rpz-passthru.
128.1.zz.rpz-client-ip	IN	CNAME	rpz-passthru.
`

// EnsureRPZFile creates the policy zone file if it does not exist.
func EnsureRPZFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(rpzSeed), 0o644)
}
