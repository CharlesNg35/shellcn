#!/usr/bin/env bash
# Points the host dockerd at a Docker Hub pull-through mirror, keeping the rest
# of /etc/docker/daemon.json. dockerd tries the mirror first and falls back to
# Docker Hub for anything the mirror does not hold. Debug logging records which
# endpoint served each pull (see the "pulls" subcommand).
#
# Usage: sudo registry-mirror.sh enable https://mirror.gcr.io
#        sudo registry-mirror.sh pulls   # pull endpoints from the dockerd log
set -euo pipefail

conf=/etc/docker/daemon.json

case ${1:-} in
  enable)
    mirror=${2:?mirror URL}
    [ -s "$conf" ] || echo '{}' >"$conf"
    jq --arg m "$mirror" '."registry-mirrors" = [$m] | .debug = true' "$conf" >"$conf.new"
    mv "$conf.new" "$conf"
    systemctl restart docker
    until docker info >/dev/null 2>&1; do sleep 0.5; done
    docker info --format 'registry mirrors: {{.RegistryConfig.Mirrors}}'
    ;;
  pulls)
    journalctl -u docker --no-pager -o cat |
      grep -oE 'Trying to pull [^ ]+ from [^ ]+|Attempting next endpoint for pull after error: .{0,120}' |
      sort | uniq -c | sort -rn
    ;;
  *)
    echo "usage: $0 enable <mirror-url> | pulls" >&2
    exit 2
    ;;
esac
