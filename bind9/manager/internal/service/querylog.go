package service

import (
	"net/netip"
	"strings"

	"bind9-manager/internal/ptr"
	"bind9-manager/internal/store"
)

// ClientNames maps each address to the name in its PTR record in a zone
// served here. Addresses without one are left out.
func (s *Service) ClientNames(addrs []string) map[string]string {
	d := s.Store.Snapshot()
	out := map[string]string{}
	for _, a := range addrs {
		ip, err := netip.ParseAddr(a)
		if err != nil {
			continue
		}
		rev := ptr.ReverseName(ip)
		z := ptr.MostSpecificReverseZone(d, rev)
		if z == nil {
			continue
		}
		for _, r := range z.Records {
			if r.Type == "PTR" && store.Canonical(z.FQDN(r)) == rev {
				out[a] = strings.TrimSuffix(r.Value, ".")
				break
			}
		}
	}
	return out
}

// QueryLogSettings returns the current query log settings.
func (s *Service) QueryLogSettings() store.QueryLogSettings {
	q := s.Store.Snapshot().QueryLog
	if q == (store.QueryLogSettings{}) {
		return store.DefaultQueryLogSettings()
	}
	return q
}

// UpdateQueryLogSettings toggles BIND query logging and sets retention.
func (s *Service) UpdateQueryLogSettings(q store.QueryLogSettings) error {
	if q.RetentionDays < 1 || q.RetentionDays > 365 {
		return invalid("retention must be between 1 and 365 days")
	}
	return s.Mutate(func(d *store.Data) error {
		d.QueryLog = q
		return nil
	})
}
