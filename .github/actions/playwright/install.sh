#!/usr/bin/env bash
# Installs Playwright's Chromium and the system packages it needs.
#
# The packages all come from the Ubuntu archive, so every other apt source on
# the runner (packages.microsoft.com and the like) is set aside for the
# install and put back afterwards: an outage or a re-signed key there cannot
# fail the job. The install retries with backoff for flaky mirrors and CDNs.
#
# Usage: install.sh <web dir> <browser>...
set -euo pipefail

web=${1:?web dir}
shift
sources=/etc/apt/sources.list.d
parked=()

restore() {
  local f
  for f in "${parked[@]}"; do
    sudo mv "$f.parked" "$f"
    echo "apt: restored $f"
  done
}
trap restore EXIT

# ubuntu_only succeeds when every URI in an apt source file is the Ubuntu
# archive: an *.ubuntu.com host or the runner's mirror list (mirror+file:).
ubuntu_only() {
  ! grep -Ev '^[[:space:]]*#' "$1" |
    grep -Eo '(mirror\+file|https?)://?[^[:space:]]+' |
    grep -Ev '^(mirror\+file:|https?://([a-z0-9-]+\.)*ubuntu\.com(/|$))' >/dev/null
}

for f in "$sources"/*.list "$sources"/*.sources; do
  [ -e "$f" ] || continue
  ubuntu_only "$f" && continue
  sudo mv "$f" "$f.parked"
  parked+=("$f")
  echo "apt: set aside $f"
done

for attempt in 1 2 3 4; do
  pnpm -C "$web" exec playwright install --with-deps "$@" && exit 0
  [ "$attempt" = 4 ] && break
  delay=$((10 * attempt * attempt))
  echo "playwright install failed (attempt $attempt/4); retrying in ${delay}s" >&2
  sleep "$delay"
done
exit 1
