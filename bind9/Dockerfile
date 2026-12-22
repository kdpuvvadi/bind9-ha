ARG BUILD_FROM=ghcr.io/home-assistant/amd64-base:3.21

FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY manager/go.mod manager/go.sum* ./
RUN go mod download
COPY manager/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bind9-manager ./cmd/bind9-manager

# hadolint ignore=DL3006
FROM ${BUILD_FROM}

# hadolint ignore=DL3018
RUN apk add --no-cache bind bind-tools bind-dnssec-tools

COPY --from=builder /out/bind9-manager /usr/bin/bind9-manager
COPY rootfs /

LABEL \
    io.hass.name="BIND9 DNS Server" \
    io.hass.description="BIND9 DNS server with zone management" \
    io.hass.type="addon"
