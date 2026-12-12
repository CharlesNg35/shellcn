#!/bin/sh
set -eu
[ -f /etc/xrdp/rsakeys.ini ] || xrdp-keygen xrdp auto
if [ ! -f /etc/xrdp/cert.pem ]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj /CN=live-rdp \
    -keyout /etc/xrdp/key.pem -out /etc/xrdp/cert.pem 2>/dev/null
fi
rm -f /var/run/xrdp*.pid /run/xrdp/*.pid
xrdp-sesman
exec xrdp --nodaemon
