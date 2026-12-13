#!/usr/bin/env bash
# Fails when CI would silently skip live specs: a *.live.ts outside a profile
# folder (run.sh only runs web/e2e-live/<profile>/), or a profile with no specs.
# LIVE_SPEC_GUARD=warn reports the same findings without failing.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
profiles=$("$root/test/live/select-profiles.sh" --list)
problems=0

report() {
  if [[ ${LIVE_SPEC_GUARD:-fail} == warn ]]; then echo "::warning::$1"; else echo "::error::$1"; fi
  problems=$((problems + 1))
}

for p in $profiles; do
  compgen -G "$root/web/e2e-live/$p/*.live.ts" >/dev/null || report "profile $p has no specs in web/e2e-live/$p/"
done

pattern=$(tr ' ' '|' <<<"$profiles")
while IFS= read -r spec; do
  rel=${spec#"$root"/}
  [[ $rel =~ ^web/e2e-live/($pattern)/ ]] || report "$rel is outside a profile folder, so CI never runs it; move it under web/e2e-live/<profile>/"
done < <(find "$root/web/e2e-live" -name '*.live.ts' | sort)

if ((problems > 0)) && [[ ${LIVE_SPEC_GUARD:-fail} != warn ]]; then
  exit 1
fi
echo "live spec layout: $problems finding(s)"
