# Changelog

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
