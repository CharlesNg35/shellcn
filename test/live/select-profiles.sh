#!/usr/bin/env bash
# Maps changed paths (one per line on stdin) to the live e2e profiles they can
# affect, and prints the CI shard matrix for them as JSON.
# Usage: git diff --name-only A B | test/live/select-profiles.sh [--profiles]
#        test/live/select-profiles.sh --all </dev/null   (every profile)
#        test/live/select-profiles.sh --list               (profile names)
# A path that can reach the core, the frontend, the harness or several plugins
# selects every profile; so does any path this map does not know.
set -euo pipefail

all="shell sql nosql files containers desktop k8s directory proxmox"
declare -A shards=([shell]=1 [sql]=3 [nosql]=1 [files]=2 [containers]=4 [desktop]=1 [k8s]=2 [directory]=1 [proxmox]=1)

profile_of() {
  case $1 in
    # Unit tests and the mocked e2e suite are never part of the binary or a live run.
    *_test.go | *.test.ts | web/e2e/*) ;;
    plugins/ssh/* | plugins/servermonitor/*) echo shell ;;
    plugins/postgresql/* | plugins/mysql/*) echo sql ;;
    plugins/mongodb/* | plugins/redis/*) echo nosql ;;
    plugins/sftp/* | plugins/ftp/* | plugins/ftps/* | plugins/webdav/* | plugins/s3/* | plugins/smb/*) echo files ;;
    plugins/docker/* | plugins/podman/* | plugins/swarm/* | plugins/shared/dockerengine/*) echo containers ;;
    plugins/rdp/* | plugins/vnc/* | test/live/desktop/*) echo desktop ;;
    plugins/kubernetes/*) echo k8s ;;
    plugins/ldap/*) echo directory ;;
    plugins/proxmox/* | test/live/pvefake/*) echo proxmox ;;
    web/e2e-live/*/*)
      local dir=${1#web/e2e-live/}
      dir=${dir%%/*}
      if [[ " $all " == *" $dir "* ]]; then echo "$dir"; else echo all; fi
      ;;
    .github/workflows/live-e2e.yml) echo all ;;
    # Never built into the binary, the targets or the live suite.
    docs/* | site/* | examples/* | *.md | LICENSE | config.example.yaml | .github/workflows/*) ;;
    *) echo all ;;
  esac
}

if [[ ${1:-} == --list ]]; then
  echo "$all"
  exit 0
fi

declare -A picked=()
if [[ ${1:-} == --all ]]; then
  for q in $all; do picked[$q]=1; done
  shift
fi
while IFS= read -r path; do
  [[ -n $path ]] || continue
  p=$(profile_of "$path")
  [[ -n $p ]] || continue
  if [[ $p == all ]]; then
    for q in $all; do picked[$q]=1; done
  else
    picked[$p]=1
  fi
done

selected=()
for p in $all; do [[ -n ${picked[$p]:-} ]] && selected+=("$p"); done

if [[ ${1:-} == --profiles ]]; then
  echo "${selected[*]}"
  exit 0
fi

rows=()
for p in "${selected[@]}"; do
  for ((s = 1; s <= shards[$p]; s++)); do
    rows+=("{\"profile\":\"$p\",\"shard\":$s,\"shards\":${shards[$p]}}")
  done
done
(
  IFS=,
  echo "[${rows[*]}]"
)
