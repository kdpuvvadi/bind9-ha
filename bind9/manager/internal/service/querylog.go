package service

import "bind9-manager/internal/store"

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
