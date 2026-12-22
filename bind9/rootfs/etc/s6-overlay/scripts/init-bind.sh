#!/command/with-contenv bashio
# shellcheck shell=bash
set -e

bashio::log.info "Rendering BIND configuration..."
mkdir -p /data/bind/zones /data/bind/keys /data/bind/dynamic /data/bind/cache /data/bind/log /data/bind/tls /data/querylog
bind9-manager init

chown -R root:named /data/bind/zones /data/bind/keys /data/bind/tls
chmod -R g+rX,o-rwx /data/bind/zones /data/bind/keys /data/bind/tls
chown -R named:named /data/bind/dynamic /data/bind/cache /data/bind/log
