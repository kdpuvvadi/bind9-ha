# BIND9 DNS server for Home Assistant

Use your Home Assistant install as a DNS server for your home network.

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fkdpuvvadi%2Fbind9-ha)

## Apps

### [BIND9 DNS Server](./bind9)

- Manage zones and records from a web UI in the Home Assistant sidebar.
- Automatic PTR records and reverse zones.
- Cache flush and search, cache tuning, and per-hostname TTL overrides.
- Home Assistant entities for zones, upstream servers and query statistics,
  published via MQTT discovery or the REST API.

See [the documentation](./bind9/DOCS.md) for setup and configuration.

## Installation

In Home Assistant, go to **Settings → Apps → App store → ⋮ → Repositories**
and add `https://github.com/kdpuvvadi/bind9-ha`. Then install
**BIND9 DNS Server**.

## Development

The manager is a Go service in [`bind9/manager`](./bind9/manager).

```sh
cd bind9/manager
go test ./...
BIND9_DEV=1 BIND9_DATA=/tmp/b9 BIND9_LISTEN=127.0.0.1:8099 go run ./cmd/bind9-manager serve
```

`BIND9_DEV=1` turns off the Ingress-only access check so the UI can be opened
directly in a browser. Without a local BIND install, validation is skipped
and reloads fail with a logged error.

## Releasing

Work happens on a branch and lands through a pull request. The
[Test workflow](./.github/workflows/test.yaml) runs on every pull request
(gofmt, `go vet`, `go test -race`, and a check that the version in
`config.yaml` has a changelog entry). Make it a required check in the branch
protection rules.

1. Add a `## X.Y.Z` section at the top of
   [`bind9/CHANGELOG.md`](./bind9/CHANGELOG.md).
2. Set `version: "X.Y.Z"` in [`bind9/config.yaml`](./bind9/config.yaml). Home
   Assistant reads the version from this file.
3. Open a pull request. Once the checks pass, merge it. The
   [Release workflow](./.github/workflows/release.yaml) runs on `main`, tags
   the commit `vX.Y.Z`, and publishes a GitHub release with that changelog
   section as its notes.

To publish a release for a tag that already exists, run the workflow manually
and enter the version.
