package service

import (
	"net/netip"
	"strings"

	"bind9-manager/internal/ptr"
	"bind9-manager/internal/render"
	"bind9-manager/internal/store"
)

// ZoneRequest is the input for creating or updating a zone.
type ZoneRequest struct {
	Name       string `json:"name"`
	CIDR       string `json:"cidr"`
	TTL        uint32 `json:"ttl"`
	PrimaryNS  string `json:"primary_ns"`
	NSAddress  string `json:"ns_address"`
	AdminEmail string `json:"admin_email"`
	Refresh    uint32 `json:"refresh"`
	Retry      uint32 `json:"retry"`
	Expire     uint32 `json:"expire"`
	Minimum    uint32 `json:"minimum"`
}

func orDefault(v, def uint32) uint32 {
	if v == 0 {
		return def
	}
	return v
}

// CreateZone adds a forward zone, or a reverse zone when a CIDR or reverse
// name is given. Creating a zone that was auto-generated adopts it.
func (s *Service) CreateZone(req ZoneRequest) (*store.Zone, error) {
	var created *store.Zone
	err := s.Mutate(func(d *store.Data) error {
		z, err := buildZone(d, req)
		if err != nil {
			return err
		}
		if existing := d.FindZone(z.Name); existing != nil {
			if !existing.Auto {
				return invalid("zone %s already exists", z.Name)
			}
			existing.Auto = false
			created = existing
			return nil
		}
		z.CreatedAt = s.Now()
		d.Zones = append(d.Zones, z)
		if req.NSAddress != "" {
			if err := addNSGlue(z, req.NSAddress); err != nil {
				return err
			}
		}
		created = z
		return nil
	})
	return created, err
}

func buildZone(d *store.Data, req ZoneRequest) (*store.Zone, error) {
	z := &store.Zone{Kind: store.KindForward}
	name := store.Canonical(req.Name)
	if cidr := strings.TrimSpace(req.CIDR); cidr != "" {
		pfx, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, invalid("%q is not a valid CIDR", cidr)
		}
		name, err = ptr.ZoneForPrefix(pfx)
		if err != nil {
			return nil, invalid("%s", err.Error())
		}
		z.CIDR = pfx.Masked().String()
	}
	if name == "" {
		return nil, invalid("zone name is required")
	}
	if !store.ValidHostname(name) || strings.Contains(name, "*") {
		return nil, invalid("%q is not a valid zone name", name)
	}
	if name == render.RPZZone || strings.HasSuffix(name, ".rpz") {
		return nil, invalid("%s is reserved", name)
	}
	if existing := d.FindZone(name); existing != nil && !existing.Auto {
		return nil, invalid("zone %s already exists", name)
	}
	if ptr.IsReverseZone(name) {
		z.Kind = store.KindReverse
		if z.CIDR == "" {
			pfx, err := ptr.PrefixForZone(name)
			if err != nil {
				return nil, invalid("%s", err.Error())
			}
			z.CIDR = pfx.String()
		}
	}
	z.Name = name
	z.TTL = orDefault(req.TTL, 3600)

	primary := store.Canonical(req.PrimaryNS)
	email := strings.TrimSpace(req.AdminEmail)
	if z.Kind == store.KindReverse {
		if fwd := firstForward(d); fwd != nil {
			if primary == "" {
				primary = fwd.SOA.PrimaryNS
			}
			if email == "" {
				email = fwd.SOA.AdminEmail
			}
		}
		if primary == "" {
			return nil, invalid("set a primary name server for the reverse zone")
		}
		if req.NSAddress != "" {
			return nil, invalid("name server addresses can only be set on forward zones")
		}
	} else if primary == "" {
		primary = "ns1." + name
	}
	if email == "" {
		email = "hostmaster@" + name
	}
	if !strings.Contains(email, "@") {
		return nil, invalid("admin email must look like user@example.com")
	}
	if !store.ValidHostname(primary) || strings.Contains(primary, "*") {
		return nil, invalid("%q is not a valid name server", primary)
	}
	inZone := primary == name || strings.HasSuffix(primary, "."+name)
	if z.Kind == store.KindForward && inZone && req.NSAddress == "" {
		return nil, invalid("%s is inside the zone, so it needs an address; set the name server IP or use an external name server", primary)
	}
	z.SOA = store.SOA{
		PrimaryNS:  primary,
		AdminEmail: email,
		Refresh:    orDefault(req.Refresh, 3600),
		Retry:      orDefault(req.Retry, 600),
		Expire:     orDefault(req.Expire, 1209600),
		Minimum:    orDefault(req.Minimum, 300),
	}
	return z, nil
}

func addNSGlue(z *store.Zone, address string) error {
	ip, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil {
		return invalid("%q is not a valid name server IP", address)
	}
	primary := z.SOA.PrimaryNS
	if primary != z.Name && !strings.HasSuffix(primary, "."+z.Name) {
		return nil
	}
	name := strings.TrimSuffix(strings.TrimSuffix(primary, z.Name), ".")
	if name == "" {
		name = "@"
	}
	typ := "A"
	if ip.Unmap().Is6() {
		typ = "AAAA"
	}
	z.Records = append(z.Records, &store.Record{ID: store.NewID(), Name: name, Type: typ, Value: ip.Unmap().String()})
	return nil
}

func firstForward(d *store.Data) *store.Zone {
	for _, z := range d.Zones {
		if z.Kind == store.KindForward {
			return z
		}
	}
	return nil
}

// UpdateZone changes a zone's TTL and SOA settings.
func (s *Service) UpdateZone(name string, req ZoneRequest) error {
	return s.Mutate(func(d *store.Data) error {
		z := d.FindZone(name)
		if z == nil {
			return ErrNotFound
		}
		if req.TTL > 0 {
			z.TTL = req.TTL
		}
		if p := store.Canonical(req.PrimaryNS); p != "" {
			if !store.ValidHostname(p) || strings.Contains(p, "*") {
				return invalid("%q is not a valid name server", p)
			}
			z.SOA.PrimaryNS = p
		}
		if e := strings.TrimSpace(req.AdminEmail); e != "" {
			if !strings.Contains(e, "@") {
				return invalid("admin email must look like user@example.com")
			}
			z.SOA.AdminEmail = e
		}
		z.SOA.Refresh = orDefault(req.Refresh, z.SOA.Refresh)
		z.SOA.Retry = orDefault(req.Retry, z.SOA.Retry)
		z.SOA.Expire = orDefault(req.Expire, z.SOA.Expire)
		z.SOA.Minimum = orDefault(req.Minimum, z.SOA.Minimum)
		z.Auto = false
		return nil
	})
}

// DeleteZone removes a zone. PTRs generated from its records are removed by
// the next sync.
func (s *Service) DeleteZone(name string) error {
	return s.Mutate(func(d *store.Data) error {
		if !d.RemoveZone(name) {
			return ErrNotFound
		}
		return nil
	})
}
