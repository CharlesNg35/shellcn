#!/usr/bin/env bash
# Warns when a change to the SDK's public Go code adds no changelog fragment.
# Usage: scripts/check-sdk-fragment.sh <base-rev> [head-rev]
set -euo pipefail
base=${1:?base revision}; head=${2:-HEAD}

api=$(git diff --name-only --diff-filter=ACMRD "$base" "$head" -- 'sdk/*.go' 'sdk/**/*.go' 'sdk/proto/**' \
  | grep -vE '_test\.go$|^sdk/gen/' || true)
fragments=$(git diff --name-only --diff-filter=A "$base" "$head" -- '.changes/unreleased/sdk-*.yaml' || true)

if [[ -n $api && -z $fragments ]]; then
  echo "::warning::This change touches the SDK's public code but adds no changelog fragment; run 'make change' and pick the SDK project (.changes/unreleased/sdk-*.yaml). Files:"
  echo "$api" | sed 's/^/  /'
  exit 0
fi
echo "sdk changelog fragments: ok"
