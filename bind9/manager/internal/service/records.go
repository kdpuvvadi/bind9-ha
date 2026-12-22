package service

import (
	"errors"

	"bind9-manager/internal/store"
)

// ErrNotFound is returned when a zone, record or rule does not exist.
var ErrNotFound = errors.New("not found")

// AddRecord validates and adds a record to a zone.
func (s *Service) AddRecord(zone string, r store.Record) (*store.Record, error) {
	var out *store.Record
	err := s.Mutate(func(d *store.Data) error {
		z := d.FindZone(zone)
		if z == nil {
			return ErrNotFound
		}
		rec := r
		rec.ID = store.NewID()
		rec.Auto, rec.Source = false, ""
		if err := normalizeRecord(z, &rec); err != nil {
			return err
		}
		if err := checkCNAMEConflicts(z, &rec); err != nil {
			return err
		}
		z.Records = append(z.Records, &rec)
		z.Auto = false
		out = &rec
		return nil
	})
	return out, err
}

// UpdateRecord replaces a manual record's contents.
func (s *Service) UpdateRecord(zone, id string, r store.Record) (*store.Record, error) {
	var out *store.Record
	err := s.Mutate(func(d *store.Data) error {
		z := d.FindZone(zone)
		if z == nil {
			return ErrNotFound
		}
		existing := z.FindRecord(id)
		if existing == nil {
			return ErrNotFound
		}
		if existing.Auto {
			return invalid("automatic PTR records are managed from their A/AAAA record")
		}
		rec := r
		rec.ID = id
		rec.Auto, rec.Source = false, ""
		if err := normalizeRecord(z, &rec); err != nil {
			return err
		}
		if err := checkCNAMEConflicts(z, &rec); err != nil {
			return err
		}
		*existing = rec
		out = existing
		return nil
	})
	return out, err
}

// DeleteRecord removes a manual record.
func (s *Service) DeleteRecord(zone, id string) error {
	return s.Mutate(func(d *store.Data) error {
		z := d.FindZone(zone)
		if z == nil {
			return ErrNotFound
		}
		rec := z.FindRecord(id)
		if rec == nil {
			return ErrNotFound
		}
		if rec.Auto {
			return invalid("automatic PTR records are removed with their A/AAAA record")
		}
		z.RemoveRecord(id)
		return nil
	})
}
