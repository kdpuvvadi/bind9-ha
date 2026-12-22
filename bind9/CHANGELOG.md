# Changelog

## 0.9.0

- Query log details: each entry now records the response code, answer records
  with TTLs, protocol (UDP, TCP, DoT, DoH, DoQ or DoH via reverse proxy), the
  time taken, and whether the answer came from cache, a local zone, a forwarder
  or recursion, including which upstream answered. Click a row to see it all.
- Client names in the query log come from PTR records in your reverse zones.
- New response filter (NOERROR, NXDOMAIN, SERVFAIL, REFUSED or served from
  cache), and text search also matches answers.
- BIND now sends query data over dnstap instead of the query log file. Older
  entries still show, with only the query details.

## 0.8.1

- Guide page: a Windows, macOS and Linux selector (set from your device and
  remembered) so each step shows commands for one platform, including how to
  set the DNS server by hand and how to test.
- DNS over HTTPS when port 443 is taken by Home Assistant: map 443/tcp to
  another host port such as 8443, or turn on the new `doh_proxy` option so a
  reverse proxy that owns 443 forwards `/dns-query` to the app over plain
  HTTP on port 8080. `trusted_proxies` limits which proxies may connect and
  pass the real client address. The Guide has NGINX and Nginx Proxy Manager steps.

## 0.8.0

- Encrypted forwarders: use DNS over TLS (`tls://`), HTTPS (`https://`) and
  QUIC (`quic://`) upstreams, with certificate checks. The Settings page has
  presets for Cloudflare, Quad9, Google, AdGuard DNS and Mullvad, and warns
  when some queries could still go unencrypted.
- New `bootstrap_dns` option: plain servers used only to look up encrypted
  upstreams' hostnames.
- Plain forwarders can include a port, such as `192.168.1.1:5353`.
- The Status page checks each upstream over its own protocol and shows it.

## 0.7.0

- New Guide page with basic setup steps using this server's address. When
  DNS over TLS, HTTPS or QUIC is enabled, it adds the hostname, port, client
  setup and a test command for each, and warns about unmapped ports.
- Status page: Reset counters moved to the header next to the other actions,
  and the header has more space below it.

## 0.6.0

- Export any zone as a BIND zone file, and import zone files from this app or
  another DNS server, either as a new zone or merged into or replacing an
  existing one. Unsupported records are skipped and listed.
- Settings > Backup & restore: download one JSON backup of all zones, records
  and settings, and restore it, optionally including the app settings.

## 0.5.0

- Base image moved to Alpine 3.24, which upgrades BIND from 9.18 to 9.20.30.

## 0.4.2

- The app's Info tab now shows a description and feature list.
- `dnssec_validation: yes` now renders as `auto`, which validates the same
  way with the built-in root key. BIND 9.20 rejects `yes` without a
  `trust-anchors` block, so this is needed before moving to 9.20.

## 0.4.1

- Settings page uses one consistent layout: every setting is a row with its
  label and help text on the left and the control on the right, with switches
  for on/off options.

## 0.4.0

- New **Settings** page that brings everything together: upstream DNS, access
  control, cache and TTL, query log, reverse DNS, sensors, encrypted DNS and
  logging. App options are saved to the app's configuration, and **Save and
  restart** applies them. Cache and query log settings still apply immediately.
- The cache and query log settings have moved from their pages to the
  Settings page.
- If this BIND build can't serve DNS over HTTPS, the Status page now says so.

## 0.3.0

- DNS over TLS (853/tcp), DNS over HTTPS (`/dns-query`, container port 443)
  and DNS over QUIC (853/udp), using Home Assistant's certificate from `/ssl`.
  All three are off by default; turn them on with `dot`, `doh` and `doq`.
- Certificate renewals are picked up automatically.
- The Status page shows the encrypted endpoints and the certificate's expiry.

## 0.2.4

- Query log live view polls every 3 seconds, refreshes as soon as the page
  becomes visible again, and shows when it last updated.
- API responses are never cached by the browser or proxies.

## 0.2.3

- Total queries and the NXDOMAIN, SERVFAIL and cache hit rates now survive
  app and BIND restarts. The status page shows when counting started and has
  a button to reset the counters.
- Fix the query log skipping the first queries after BIND starts when its log
  file did not exist yet.

## 0.2.2

- Each page has its own URL in Home Assistant (`/<panel>/queries`,
  `/<panel>/cache`, `/<panel>/status`, `/<panel>/zones/<zone>`), so
  refreshing the browser stays on the current page.

## 0.2.1

- Total queries (and the NXDOMAIN and SERVFAIL rates) now count only DNS
  queries, not dynamic updates or zone transfers.
- The status page labels the total as counted since BIND started.

## 0.2.0

- Query log page with live updates, filters and paging.
- Query log settings: turn logging on or off and keep logs for 1–365 days
  (default 7).

## 0.1.2

- Names sharing an IP no longer show a PTR warning. The zone apex now gets
  the automatic PTR; add a manual PTR to choose another name.
- Manual PTRs no longer show as conflicts.

## 0.1.1

- Fix startup failure when `reverse_v4_prefix` is stored as a string by the
  Supervisor.

## 0.1.0

- Initial release.
- BIND9 authoritative and recursive DNS server managed from an Ingress web UI.
- Zone and record management with validation and rollback.
- Automatic PTR records and reverse zones.
- Cache flush and search, global cache settings, and per-hostname minimum TTL
  overrides through a response policy zone.
- Home Assistant entities via MQTT discovery, with a REST API fallback.
