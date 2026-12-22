# BIND9 DNS Server

This app runs ISC BIND9 as an authoritative and recursive DNS server for your
network. You manage it from the **BIND9 DNS** panel in the Home Assistant
sidebar.

## Features

- Create forward zones and manage A, AAAA, CNAME, MX, TXT, SRV, NS, CAA and PTR
  records from the web UI.
- PTR records are created automatically for every A and AAAA record, in
  reverse zones that are created for you.
- Every change is validated with `named-checkconf` and `named-checkzone`
  before BIND reloads. If validation fails, the previous configuration is
  restored.
- Cache tools: flush the whole cache, flush a single name or a whole tree,
  search cache contents, and tune cache limits and serve-stale behaviour.
- Per-hostname TTL overrides for names this server doesn't manage, such as
  `google.com`.
- A searchable query log with response codes, answers, timing, the upstream
  that answered and client names, with configurable retention.
- DNS over TLS, HTTPS and QUIC using Home Assistant's existing certificate.
- Import and export zone files one at a time, and back up or restore
  everything as a single file.
- Home Assistant entities for server status, zones, upstream servers and query
  statistics, plus buttons to reload BIND and flush the cache.

## Installation

1. Go to **Settings → Apps → App store**, open the menu (top right) and choose
   **Repositories**.
2. Add `https://github.com/kdpuvvadi/bind9-ha`.
3. Install **BIND9 DNS Server**, start it, and turn on **Show in sidebar**.
4. Point your router's DHCP DNS setting, or individual clients, at your Home
   Assistant host's IP address.

The **Guide** page in the app walks through these steps with your server's
address filled in. When DNS over TLS, HTTPS or QUIC is enabled, it also shows
the hostname, port and client setup for each one, and warns if a port is not
mapped on the **Network** tab.

Port 53 must be free on the host. If another DNS app (for example AdGuard Home
or Pi-hole) is already using it, change one of the port mappings on the
**Network** tab.

## Configuration

Everything can be configured on the app's **Settings** page:

- **App options** (the table below) are saved to the app's configuration, so
  the **Configuration** tab stays in sync. They apply after a restart:
  **Save and restart** does both, and DNS is unavailable for a few seconds.
- **Cache & TTL** and **Query log** settings apply immediately, without a
  restart.

You can still edit the app options on the **Configuration** tab.

| Option | Default | Description |
| --- | --- | --- |
| `forwarders` | `1.1.1.1`, `9.9.9.9` | Upstream resolvers: plain IPs or `tls://`, `https://` and `quic://` addresses (see [Encrypted upstreams](#encrypted-upstreams)). If empty, the server resolves from the root servers. |
| `forward_only` | `false` | Only use the forwarders and never fall back to full recursion. |
| `bootstrap_dns` | `1.1.1.1`, `9.9.9.9` | Plain DNS servers (IPs) used only to look up encrypted upstreams' hostnames. |
| `allow_recursion` | private ranges | Clients allowed to make recursive lookups. |
| `allow_query` | `any` | Clients allowed to query the server at all. |
| `dnssec_validation` | `auto` | BIND `dnssec-validation` setting. `yes` behaves like `auto` (validation with the built-in root key). |
| `auto_ptr` | `true` | Create PTR records for A and AAAA records. |
| `auto_reverse_zones` | `true` | Create reverse zones as needed for auto PTRs. |
| `reverse_v4_prefix` | `24` | Size of auto-created IPv4 reverse zones (8, 16 or 24). |
| `reverse_v6_prefix` | `64` | Size of auto-created IPv6 reverse zones (a multiple of 4). |
| `sensor_mode` | `auto` | How entities are published: `auto`, `mqtt`, `rest` or `off`. |
| `publish_interval` | `30` | Seconds between statistics updates. |
| `log_level` | `info` | Manager log level. |
| `dot` | `false` | Serve DNS over TLS on port 853/tcp. |
| `doh` | `false` | Serve DNS over HTTPS at `/dns-query` (container port 443/tcp). |
| `doq` | `false` | Serve DNS over QUIC on port 853/udp. |
| `doh_proxy` | `false` | Serve DNS over plain HTTP at `/dns-query` on port 8080/tcp, for a reverse proxy that handles HTTPS. |
| `trusted_proxies` | `172.30.32.0/23` | Addresses or CIDRs allowed to use `doh_proxy` and to pass the client address in `X-Real-IP` or `X-Forwarded-For`. |
| `certfile` | `fullchain.pem` | Certificate in Home Assistant's `/ssl` folder. |
| `keyfile` | `privkey.pem` | Private key in Home Assistant's `/ssl` folder. |

### Encrypted upstreams

Forwarders can be encrypted so your ISP can't see or change your lookups.
Pick a provider from **Add a provider** on the Settings page (Cloudflare,
Quad9, Google, AdGuard DNS, Mullvad), or enter an address:

| Protocol | Example |
| --- | --- |
| Plain DNS | `1.1.1.1`, `192.168.1.1:5353` |
| DNS over TLS | `tls://dns.quad9.net`, `tls://9.9.9.9#dns.quad9.net` |
| DNS over HTTPS | `https://cloudflare-dns.com/dns-query` |
| DNS over QUIC | `quic://dns.adguard-dns.com` |

`#name` is the name on the server's certificate, for connecting by IP. This
works for any server, including your own BIND, Unbound or AdGuard Home with
encryption turned on. Certificates are always verified.

How it works: BIND forwards to a relay inside the app on `127.0.0.1:5300`,
which sends queries to the encrypted upstreams, starting with the last one
that answered and falling back to the others. Hostnames such as
`dns.quad9.net` are looked up through `bootstrap_dns`, never through this
server itself. The **Status** page checks each upstream over its own
protocol.

Two things to keep in mind:

- If plain and encrypted forwarders are mixed, BIND uses whichever answers
  fastest, so some queries go unencrypted. Use only encrypted ones to
  encrypt everything.
- With `forward_only` off, BIND resolves from the root servers, unencrypted,
  when every upstream fails. Turn it on to keep everything encrypted;
  lookups then fail while the upstreams are unreachable.

Zones, records, cache and query log settings, and TTL overrides are not app
options. They live in the web UI and are stored in `/data/store.json`, which is included in Home
Assistant backups.

## Automatic PTR records

When you add an A or AAAA record, the app derives its reverse name (for
example `192.168.1.10` becomes `10.1.168.192.in-addr.arpa`) and adds a PTR
record:

- If you already manage a matching reverse zone, the PTR goes there.
- Otherwise, if `auto_reverse_zones` is on, a reverse zone of the configured
  prefix size is created, such as `1.168.192.in-addr.arpa` for a /24.

Auto PTRs are removed when their source record or zone is deleted, and empty
auto reverse zones are removed too. When several names share an IP (for
example a zone apex and its `ns1`), the apex gets the PTR, otherwise the
oldest record does. To pick a different name, add a PTR by hand in the reverse
zone. Manual PTRs always take precedence. **Regenerate PTRs** rebuilds every
auto PTR from scratch.

## Cache and TTL overrides

The **Cache** page can flush the whole cache, flush a single name (optionally
including everything below it), and search the cache.

The global cache settings, under **Settings → Cache & TTL**, map directly to BIND options: maximum TTL, maximum
negative TTL, minimum TTL, minimum negative TTL, maximum cache size and
serve-stale. BIND caps the global minimum TTL at 90 seconds.

**TTL overrides** set a minimum TTL for a specific hostname that this server
doesn't host. For example, if `api.example.org` is served upstream with a
60-second TTL and you set a 3600-second override, clients get a 3600-second
TTL for that name.

- The app resolves the name upstream itself and writes the answer into a
  response policy zone (`ttl-override.rpz`) with the raised TTL. When that TTL
  runs out, it resolves the name again and refreshes the entry.
- If the upstream TTL is already at or above the minimum, the override does
  nothing and the normal answer is returned.
- If the upstream lookup fails and serve-stale is on, the last known answer
  keeps being served while the app retries with backoff.
- Overrides cover A and AAAA records only. Answers rewritten by an override are
  not DNSSEC validated for clients.
- Flushing a name from the cache also refreshes any override that matches it.

## Query log

The **Query log** page lists each query BIND answers: time, client, name,
type, the response code with the first answer, where the answer came from, and
how long it took. It updates live every 3 seconds. You can filter by text
(which also matches answers, so searching for an IP finds the names that
resolved to it), client IP, record type or response, including **Served from
cache**. Click a client or name to filter on it, and **Load older** to page back
through history.

Click a row for the details:

- **Query:** time, domain, type, protocol (plain DNS over UDP or TCP, DNS over
  TLS, HTTPS or QUIC, or HTTPS through a reverse proxy) and flags.
- **Response:** response code, every answer record with its TTL, whether it was
  served from cache, a zone on this server, a forwarder or full recursion, the
  DNS server that was asked, and the time taken. For encrypted forwarders this
  is the upstream that answered, such as `tls://1.1.1.1#cloudflare-dns.com`.
- **Client:** address, and its name when one of your zones has a PTR record for
  it (automatic PTRs count).

BIND sends this to the app through dnstap. The source is worked out by matching
the upstream queries BIND makes for the same question, so a cache refresh
(prefetch) can occasionally show a cached answer as forwarded. BIND's timestamps
are in milliseconds, so cached answers show as `<1 ms`. Entries logged by
versions before 0.9.0 show only the query.

Under **Settings → Query log** you can turn logging off and choose how many days
to keep (1–365, default 7). Logs are stored in `/data/querylog` as one file per
day, and days older than the retention period are deleted automatically.
**Delete all logs** removes them immediately. Query logs are included in Home
Assistant backups.

## Encrypted DNS

If Home Assistant already has a certificate (for example from the Let's
Encrypt or DuckDNS app), the server can reuse it for encrypted DNS:

| Protocol | Option | Port | Client address |
| --- | --- | --- | --- |
| DNS over TLS | `dot` | 853/tcp | `ha.example.com` |
| DNS over HTTPS | `doh` | 443/tcp | `https://ha.example.com/dns-query` |
| DNS over QUIC | `doq` | 853/udp | `quic://ha.example.com` |

1. Make sure the certificate and key are in `/ssl` (`fullchain.pem` and
   `privkey.pem` by default), or set `certfile` and `keyfile`.
2. Turn on the protocols you want under **Settings → Encrypted DNS** and
   choose **Save and restart**.
3. For DNS over HTTPS, set a free host port for `443/tcp` on the **Network**
   tab. It is off by default because the host's port 443 is often used by
   another app, such as a reverse proxy. If 443 is taken, see
   [DNS over HTTPS when port 443 is taken](#dns-over-https-when-port-443-is-taken).
4. Clients must connect using a name on the certificate, and that name must
   resolve to this server on your network. You can add an A record for it in
   a zone here.

The **Status** page lists the active endpoints and the certificate's names and
expiry date. The certificate is checked every 15 minutes, and renewals are
picked up without a restart.

BIND serves DoT and DoH itself. BIND doesn't support DNS over QUIC, so the app
handles QUIC and passes each query on to BIND. `allow_query` and
`allow_recursion` still apply (`localnets` is treated as loopback plus private
ranges), TTL overrides still apply, and the query log shows the real client
with the protocol DNS-over-QUIC.

### DNS over HTTPS when port 443 is taken

Only one app can own the host's port 443, and on many installs that is
Home Assistant's own reverse proxy. There are two ways around it, the same
ones AdGuard Home and Technitium DNS offer:

**Use another port.** Map `443/tcp` to a free host port such as `8443` on the
**Network** tab. Clients then use `https://ha.example.com:8443/dns-query`.
This is the simplest option, but a few DoH clients don't accept a custom port.

**Put it behind your reverse proxy.** Turn on `doh_proxy` (**DNS over HTTP for
a reverse proxy** under **Settings → Encrypted DNS**). The app then serves
DoH over plain HTTP on port 8080, and the proxy that already holds 443 and the
certificate forwards `/dns-query` to it. Clients use
`https://your-domain/dns-query` on the standard port, and `doh` can stay off.

- Only addresses in `trusted_proxies` can connect; others get HTTP 403. The
  default, `172.30.32.0/23`, is Home Assistant's internal app network, which
  covers the NGINX and Nginx Proxy Manager apps.
- The proxy must pass the client address in `X-Real-IP` or `X-Forwarded-For`.
  `allow_query` and `allow_recursion` are checked against it, and the query log
  shows it with the protocol DNS-over-HTTPS via reverse proxy.
- Port 8080 doesn't need a host port when the proxy is another app. For a
  proxy elsewhere on your network, map `8080/tcp` on the **Network** tab and
  add the proxy's address to `trusted_proxies`.

For the **NGINX Home Assistant SSL proxy** app, set `customize` to
`active: true` with `default: nginx_proxy_default*.conf`, then create
`/share/nginx_proxy_default_doh.conf`:

```nginx
location /dns-query {
    proxy_pass http://APP-HOSTNAME:8080/dns-query;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

For **Nginx Proxy Manager**, add a custom location `/dns-query` to your proxy
host, with scheme `http`, host `APP-HOSTNAME` and port `8080`.

`APP-HOSTNAME` is this app's hostname on the internal network, such as
`xxxxxxxx-bind9`. The **Guide** page shows the exact snippet with the hostname
filled in.

## Import, export and backup

**Single zones.** Each zone has an **Export** link on the Zones page and a
**Download** button on its page, which save the zone as a standard BIND zone
file. **Import zone file** on the Zones page accepts a zone file from this app
or from any other server that exports standard zone files, such as another
BIND install:

- The zone name comes from the form, then `$ORIGIN`, then the SOA record.
- A new zone takes its name server, admin email and timers from the SOA.
- If the zone already exists, choose **Add missing records** (merge) or
  **Replace all records**. Automatic PTR records are never touched.
- Supported record types are imported; anything else (DNSSEC records, `$INCLUDE`,
  names outside the zone) is skipped and listed after the import.
- PTR records are created for imported A and AAAA records as usual.

A zone page also has **Import into this zone** for the same thing on one zone.

**Full backup.** Settings > **Backup & restore** downloads one JSON file with
every zone and record, the cache, query log and TTL override settings, and the
app settings. Query logs and statistics are not included. **Restore**
replaces all zones and those settings with the file's contents; the whole
restore is validated first and nothing changes if any part fails. Turn on
**Also restore app settings** to bring back the app settings too; they apply
after a restart.

## Home Assistant entities

With `sensor_mode: auto` the app uses MQTT discovery when an MQTT broker (the
Mosquitto app) is installed, and the Home Assistant REST API otherwise.

| Entity | Description |
| --- | --- |
| `binary_sensor.bind9_running` | BIND is answering. |
| `sensor.bind9_zones` | Number of zones. The attributes list forward and reverse zones. |
| `sensor.bind9_upstream_servers` | Reachable forwarders. The attributes include per-server latency. |
| `sensor.bind9_queries_total`, `sensor.bind9_queries_per_second` | Query counters. |
| `sensor.bind9_nxdomain_rate`, `sensor.bind9_servfail_rate` | Error rates (%). |
| `sensor.bind9_cache_hit_ratio`, `sensor.bind9_cache_size` | Cache statistics. |
| `sensor.bind9_recursive_clients` | Recursive clients currently being served. |
| `sensor.bind9_ttl_overrides` | Active overrides. |
| `sensor.bind9_uptime`, `sensor.bind9_version` | Diagnostics. |
| `button.bind9_reload`, `button.bind9_flush_cache` | Actions (MQTT only). |

MQTT entities are grouped under a **BIND9 DNS Server** device and show as
unavailable when the app stops. REST entities have no device or unique ID, so
they can't be renamed or edited in the UI, and they disappear after a Home
Assistant restart until the next update arrives.

## Troubleshooting

- **Port 53 already in use:** another service on the host is bound to port 53.
  Stop it or remap the port on the **Network** tab.
- **Changes rejected:** the error shown in the UI comes from
  `named-checkzone`. The previous configuration stays active.
- **No entities:** check the app log for the publisher mode that was chosen.
  `sensor_mode: mqtt` without a reachable broker disables entities.
