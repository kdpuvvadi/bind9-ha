package render

import (
	"fmt"
	"strings"

	"bind9-manager/internal/store"
)

// ZoneFile renders a zone in master file format.
func ZoneFile(z *store.Zone) string {
	var b strings.Builder
	fmt.Fprintf(&b, "; Managed by bind9-manager. Manual edits are overwritten.\n")
	fmt.Fprintf(&b, "$ORIGIN %s.\n", z.Name)
	fmt.Fprintf(&b, "$TTL %d\n", z.TTL)
	fmt.Fprintf(&b, "@\tIN\tSOA\t%s %s (\n\t\t%d ; serial\n\t\t%d ; refresh\n\t\t%d ; retry\n\t\t%d ; expire\n\t\t%d ; minimum\n\t)\n",
		store.Fqdn(z.SOA.PrimaryNS), MailboxName(z.SOA.AdminEmail),
		z.SOA.Serial, z.SOA.Refresh, z.SOA.Retry, z.SOA.Expire, z.SOA.Minimum)

	hasApexNS := false
	for _, r := range z.Records {
		if r.Type == "NS" && (r.Name == "@" || r.Name == "") {
			hasApexNS = true
		}
	}
	if !hasApexNS {
		fmt.Fprintf(&b, "@\tIN\tNS\t%s\n", store.Fqdn(z.SOA.PrimaryNS))
	}
	for _, r := range orderRecords(z.Records) {
		b.WriteString(RecordLine(r))
		b.WriteByte('\n')
	}
	return b.String()
}

// orderRecords puts NS records first so the file reads naturally, keeping
// the remaining records in insertion order.
func orderRecords(rs []*store.Record) []*store.Record {
	out := make([]*store.Record, 0, len(rs))
	for _, r := range rs {
		if r.Type == "NS" {
			out = append(out, r)
		}
	}
	for _, r := range rs {
		if r.Type != "NS" {
			out = append(out, r)
		}
	}
	return out
}

// RecordLine renders one record as "name [ttl] IN type rdata".
func RecordLine(r *store.Record) string {
	name := r.Name
	if name == "" {
		name = "@"
	}
	ttl := ""
	if r.TTL > 0 {
		ttl = fmt.Sprintf("%d", r.TTL)
	}
	return fmt.Sprintf("%s\t%s\tIN\t%s\t%s", name, ttl, r.Type, RData(r))
}

// RData renders the type-specific data of a record.
func RData(r *store.Record) string {
	switch r.Type {
	case "MX":
		return fmt.Sprintf("%d %s", r.Priority, r.Value)
	case "SRV":
		return fmt.Sprintf("%d %d %d %s", r.Priority, r.Weight, r.Port, r.Value)
	case "TXT":
		return QuoteTXT(r.Value)
	default:
		return r.Value
	}
}

// QuoteTXT escapes a TXT value and splits it into 255-byte strings. Values
// that are already quoted are passed through unchanged.
func QuoteTXT(v string) string {
	if strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) && len(v) > 1 {
		return v
	}
	var parts []string
	for len(v) > 255 {
		parts = append(parts, v[:255])
		v = v[255:]
	}
	parts = append(parts, v)
	for i, p := range parts {
		p = strings.ReplaceAll(p, `\`, `\\`)
		p = strings.ReplaceAll(p, `"`, `\"`)
		parts[i] = `"` + p + `"`
	}
	return strings.Join(parts, " ")
}

// MailboxName converts "hostmaster@example.com" to "hostmaster.example.com.",
// escaping dots in the local part.
func MailboxName(email string) string {
	email = strings.TrimSpace(email)
	local, domain, ok := strings.Cut(email, "@")
	if !ok {
		return store.Fqdn(email)
	}
	return strings.ReplaceAll(local, ".", `\.`) + "." + store.Fqdn(domain)
}
