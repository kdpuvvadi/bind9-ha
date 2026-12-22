# BIND9 DNS Server

![Supports aarch64 Architecture][aarch64-shield]
![Supports amd64 Architecture][amd64-shield]

A BIND9 DNS server for your home network, managed from Home Assistant.

## Features

- Manage zones and records (A, AAAA, CNAME, MX, TXT, SRV, NS, CAA, PTR) from
  the sidebar panel. Every change is validated before BIND reloads.
- Automatic PTR records and reverse zones for your A and AAAA records.
- Cache tools: flush, search, global TTL limits and serve-stale.
- Per-hostname TTL overrides for names hosted elsewhere.
- A live, searchable query log showing answers, timing, upstream and client
  names, with configurable retention.
- DNS over TLS, HTTPS and QUIC using Home Assistant's certificate.
- Encrypted upstreams over TLS, HTTPS or QUIC, with presets for Cloudflare,
  Quad9, Google, AdGuard DNS and Mullvad.
- Zone file import and export, plus full backup and restore.
- Home Assistant sensors and buttons through MQTT, or the REST API as a
  fallback.
- One Settings page for everything.

See the **Documentation** tab for setup and configuration.

[aarch64-shield]: https://img.shields.io/badge/aarch64-yes-green.svg
[amd64-shield]: https://img.shields.io/badge/amd64-yes-green.svg
