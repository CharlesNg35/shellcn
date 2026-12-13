#!/usr/bin/env bash
# Pulls the live targets' Docker Hub images through a pull-through mirror
# (LIVE_REGISTRY_MIRROR, e.g. https://mirror.gcr.io), falling back to Docker Hub.
#
#   sudo registry-mirror.sh enable   add the mirror to the host dockerd
#   registry-mirror.sh pull <profile> pull the profile's images
#   sudo registry-mirror.sh report   endpoints dockerd pulled from
#
# dockerd sends the client's Docker Hub credentials to its mirrors as well, and
# mirror.gcr.io rejects any request that carries credentials. So a tagged image
# is pulled by its mirror name and retagged; a digest-pinned one (a retag
# cannot recreate its digest reference) goes through the daemon mirror with an
# anonymous client config. Either falls back to a plain pull, which keeps the
# runner's Docker Hub credentials. Each pull logs where it came from:
# "mirror hit", "mirror (daemon)", "hub (fallback)" or "registry" (not Hub).
set -euo pipefail

conf=/etc/docker/daemon.json
here=$(cd "$(dirname "$0")" && pwd)
mirror=${LIVE_REGISTRY_MIRROR:-https://mirror.gcr.io}
mirror_host=${mirror#https://}

# images lists the profile's pulled images plus the bases its builds start from.
images() {
  local compose=(docker compose -f "$here/compose.yml" --profile "$1")
  {
    "${compose[@]}" config --format json | jq -r '.services[] | select(.build | not) | .image'
    "${compose[@]}" config --format json |
      jq -r '.services[] | select(.build) | "\(.build.context)/\(.build.dockerfile // "Dockerfile")"' |
      xargs -r "$0" bases
    # Seeds and agent targets run it.
    echo alpine:3.20
  } | sort -u
}

# base_images prints the images Dockerfiles start from. It skips flags such as
# --platform=, earlier stages of the same file, scratch, and names built from
# an ARG (only the build can resolve those).
base_images() {
  awk '
    FNR == 1 { split("", stages) }
    toupper($1) == "FROM" {
      image = ""
      for (i = 2; i <= NF; i++) if ($i !~ /^--/) { image = $i; break }
      if (image != "" && !(tolower(image) in stages) && tolower(image) != "scratch" && image !~ /\$/)
        print image
      for (j = i + 1; j < NF; j++) if (toupper($j) == "AS") stages[tolower($(j + 1))] = 1
    }' "$@" | sort -u
}

# mirror_has reports whether the mirror holds a manifest, asked anonymously
# the way dockerd asks before it falls back to Docker Hub.
mirror_has() {
  curl -fsSI -o /dev/null --max-time 20 \
    -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' \
    "$mirror/v2/$1/manifests/$2"
}

# hub_path prints library/name or org/name for a Docker Hub reference and
# fails for any other registry.
hub_path() {
  local name=${1%%@*} first
  name=${name%:*}
  name=${name#docker.io/}
  first=${name%%/*}
  if [[ $name == */* ]]; then
    [[ $first == *.* || $first == *:* || $first == localhost ]] && return 1
    echo "$name"
  else
    echo "library/$name"
  fi
}

pull_one() {
  local ref=$1 path anon
  if ! path=$(hub_path "$ref"); then
    docker pull --quiet "$ref" >/dev/null && echo "registry: $ref"
    return
  fi
  if [[ $ref == *@* ]]; then
    # dockerd falls back to Docker Hub by itself, so only a digest the mirror
    # holds counts as served by it.
    if mirror_has "$path" "${ref#*@}"; then
      anon=$(mktemp -d)
      if DOCKER_CONFIG=$anon docker pull --quiet "$ref" >/dev/null; then
        rm -rf "$anon"
        echo "mirror (daemon): $ref"
        return
      fi
      rm -rf "$anon"
    fi
  else
    local tag=latest
    [[ ${ref##*/} == *:* ]] && tag=${ref##*:}
    if docker pull --quiet "$mirror_host/$path:$tag" >/dev/null &&
      docker tag "$mirror_host/$path:$tag" "$ref" &&
      docker image rm "$mirror_host/$path:$tag" >/dev/null; then
      echo "mirror hit: $ref <- $mirror_host/$path:$tag"
      return
    fi
  fi
  docker pull --quiet "$ref" >/dev/null
  echo "hub (fallback): $ref"
}

case ${1:-} in
  enable)
    [ -s "$conf" ] || echo '{}' >"$conf"
    jq --arg m "$mirror" '(."registry-mirrors" // []) as $e
      | ."registry-mirrors" = (if ($e | index($m)) then $e else $e + [$m] end)
      | .debug = true' "$conf" >"$conf.new"
    mv "$conf.new" "$conf"
    systemctl restart docker
    until docker info >/dev/null 2>&1; do sleep 0.5; done
    docker info --format 'registry mirrors: {{.RegistryConfig.Mirrors}}'
    ;;
  pull)
    images "${2:?profile}" | xargs -r -P4 -n1 "$0" pull-one
    ;;
  pull-one)
    pull_one "${2:?image}"
    ;;
  bases)
    shift
    base_images "$@"
    ;;
  report)
    journalctl -u docker --no-pager -o cat |
      grep -oE 'Trying to pull [^ ]+ from [^ "]+|Attempting next endpoint for pull after error: .{0,140}' |
      sort | uniq -c | sort -rn
    ;;
  *)
    echo "usage: $0 enable | pull <profile> | report" >&2
    exit 2
    ;;
esac
