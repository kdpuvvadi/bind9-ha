package override

import (
	"fmt"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Updater edits the policy zone.
type Updater interface {
	Replace(host string, rrs []dns.RR) error
	Remove(host string) error
	List() ([]string, error)
}

// RPZUpdater sends TSIG-signed dynamic updates and transfers to named.
type RPZUpdater struct {
	Server    string
	Zone      string
	KeyName   string
	KeySecret string
	Timeout   time.Duration
}

func (u *RPZUpdater) zone() string { return dns.Fqdn(u.Zone) }

// owner maps a hostname to its name inside the policy zone.
func (u *RPZUpdater) owner(host string) string {
	return dns.Fqdn(strings.ToLower(host)) + u.zone()
}

func (u *RPZUpdater) client(net string) *dns.Client {
	timeout := u.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	return &dns.Client{Net: net, Timeout: timeout, TsigSecret: map[string]string{dns.Fqdn(u.KeyName): u.KeySecret}}
}

func (u *RPZUpdater) send(m *dns.Msg) error {
	m.SetTsig(dns.Fqdn(u.KeyName), dns.HmacSHA256, 300, time.Now().Unix())
	resp, _, err := u.client("tcp").Exchange(m, u.Server)
	if err != nil {
		return err
	}
	if resp.Rcode != dns.RcodeSuccess {
		return fmt.Errorf("policy zone update refused: %s", dns.RcodeToString[resp.Rcode])
	}
	return nil
}

func (u *RPZUpdater) deleteName(m *dns.Msg, owner string) {
	m.RemoveName([]dns.RR{&dns.ANY{Hdr: dns.RR_Header{Name: owner, Rrtype: dns.TypeANY, Class: dns.ClassANY}}})
}

// Replace atomically swaps the hostname's entry for rrs.
func (u *RPZUpdater) Replace(host string, rrs []dns.RR) error {
	owner := u.owner(host)
	m := new(dns.Msg)
	m.SetUpdate(u.zone())
	u.deleteName(m, owner)
	ins := make([]dns.RR, 0, len(rrs))
	for _, rr := range rrs {
		c := dns.Copy(rr)
		c.Header().Name = owner
		ins = append(ins, c)
	}
	m.Insert(ins)
	return u.send(m)
}

// Remove deletes the hostname's entry so queries resolve normally.
func (u *RPZUpdater) Remove(host string) error {
	m := new(dns.Msg)
	m.SetUpdate(u.zone())
	u.deleteName(m, u.owner(host))
	return u.send(m)
}

// List returns the hostnames that currently have entries, excluding the
// zone apex and rpz-client-ip rules.
func (u *RPZUpdater) List() ([]string, error) {
	m := new(dns.Msg)
	m.SetAxfr(u.zone())
	m.SetTsig(dns.Fqdn(u.KeyName), dns.HmacSHA256, 300, time.Now().Unix())
	t := &dns.Transfer{TsigSecret: map[string]string{dns.Fqdn(u.KeyName): u.KeySecret}}
	env, err := t.In(m, u.Server)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var hosts []string
	for e := range env {
		if e.Error != nil {
			return nil, e.Error
		}
		for _, rr := range e.RR {
			name := strings.ToLower(rr.Header().Name)
			if name == u.zone() || strings.Contains(name, ".rpz-") || !strings.HasSuffix(name, "."+u.zone()) {
				continue
			}
			host := strings.TrimSuffix(name, u.zone())
			if !seen[host] {
				seen[host] = true
				hosts = append(hosts, host)
			}
		}
	}
	return hosts, nil
}
