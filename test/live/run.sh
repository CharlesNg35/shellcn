#!/usr/bin/env bash
# Runs the live e2e suite on an isolated slot: up -> playwright -> down.
# Usage: test/live/run.sh <slot> "<profiles>|all" [playwright args...]
# Set LIVE_KEEP=1 to leave the slot running afterwards.
set -euo pipefail
slot=${1:?slot number}; profiles=${2:-shell sql}; shift $(( $# > 1 ? 2 : 1 ))
root=$(cd "$(dirname "$0")/../.." && pwd)
slotctl="$root/test/live/slot.sh"
[[ $profiles == all ]] && profiles="shell sql nosql files containers desktop k8s directory proxmox"

bins=(shellcn shellcn-agent)
[[ " $profiles " == *" proxmox "* ]] && bins+=(pvefake)
for bin in "${bins[@]}"; do
  [[ -x $root/bin/$bin ]] || { echo "missing bin/$bin; run make build build-agent build-live-fakes" >&2; exit 1; }
done

specs=()
for p in $profiles; do
  compgen -G "$root/web/e2e-live/$p/*.live.ts" >/dev/null || { echo "no specs for profile $p" >&2; exit 1; }
  specs+=("e2e-live/$p/")
done

cleanup() { [[ ${LIVE_KEEP:-0} == 1 ]] || "$slotctl" "$slot" down >/dev/null 2>&1 || true; }
trap cleanup EXIT

"$slotctl" "$slot" up "$profiles"
while IFS='=' read -r key value; do export "$key=$value"; done < <("$slotctl" "$slot" env)

cd "$root/web"
pnpm exec playwright test -c playwright.live.config.ts "${specs[@]}" "$@"
