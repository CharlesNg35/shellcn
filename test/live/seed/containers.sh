#!/bin/sh
# Starts a container engine daemon, then seeds it once with containers,
# networks and volumes. Usage: containers.sh docker|podman
set -eu
engine=$1
marker=/var/lib/live-seed-done
image=docker.io/library/alpine:3.20

# LIVE_REGISTRY_MIRROR (CI) sends Docker Hub pulls through a pull-through
# mirror; both engines fall back to Docker Hub for anything it lacks.
mirror=${LIVE_REGISTRY_MIRROR:-}

# The compose "registry" service refuses anonymous pulls; the seed pushes one
# image there and signs out again, so only a registry login can pull it.
private_registry=registry:5000
private_image=$private_registry/private/alpine:3.20

case $engine in
  docker)
    dockerd-entrypoint.sh dockerd --host=unix:///var/run/docker.sock \
      --insecure-registry="$private_registry" \
      ${mirror:+--registry-mirror="$mirror"} >/var/log/dockerd.log 2>&1 &
    ;;
  podman)
    if [ -n "$mirror" ]; then
      mkdir -p /etc/containers/registries.conf.d
      printf '[[registry]]\nlocation = "docker.io"\n[[registry.mirror]]\nlocation = "%s"\n' \
        "${mirror#https://}" >/etc/containers/registries.conf.d/50-live-mirror.conf
    fi
    mkdir -p /run/podman
    podman system service --time=0 unix:///run/podman/podman.sock >/var/log/podman.log 2>&1 &
    ;;
esac
daemon=$!

until $engine info >/dev/null 2>&1; do sleep 0.5; done
[ "$engine" = podman ] && until [ -S /run/podman/podman.sock ]; do sleep 0.2; done
chmod 666 /var/run/docker.sock /run/podman/podman.sock 2>/dev/null || true

# Nested-namespace hosts can block podman's own DNS sockets; importing the
# Alpine minirootfs over plain HTTPS yields the same base image.
import_alpine() {
  arch=$(uname -m)
  case $arch in
    x86_64) sum=d4e6fd67dcf75e40c451560ac7265166c2b72a0f38ddc9aae756a7de3d1efa0c ;;
    aarch64) sum=041fa34a81788242df9e78fa69b97ab45b8ec47ddbf88864755610414a7bf3de ;;
    *) return 1 ;;
  esac
  rootfs=/tmp/alpine-minirootfs.tar.gz
  curl -sfL -o "$rootfs" "https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/$arch/alpine-minirootfs-3.20.3-$arch.tar.gz" &&
    echo "$sum  $rootfs" | sha256sum -c >/dev/null &&
    $engine import -q "$rootfs" "$image" >/dev/null
}

pull_base() {
  for attempt in 1 2 3 4 5; do
    $engine pull -q "$image" >/dev/null 2>&1 && return 0
    [ "$engine" = podman ] && import_alpine && return 0
    sleep $((attempt * 2))
  done
  return 1
}

seed_private_image() {
  for attempt in $(seq 1 60); do
    echo live-registry-pass | docker login -u live --password-stdin "$private_registry" >/dev/null 2>&1 && break
    [ "$attempt" = 60 ] && return 1
    sleep 1
  done
  docker tag "$image" "$private_image" &&
    docker push -q "$private_image" >/dev/null &&
    docker rmi "$private_image" >/dev/null
  status=$?
  docker logout "$private_registry" >/dev/null
  return $status
}

seed() {
  pull_base
  if [ "$engine" = podman ]; then
    podman network create --disable-dns live-net >/dev/null
  else
    docker network create live-net >/dev/null
  fi
  $engine volume create live-vol >/dev/null
  $engine run -d --name live-logger --network live-net -l live.seed=logger "$image" \
    sh -c 'i=0; while true; do i=$((i+1)); echo "live log line $i $(date +%s)"; usleep 1000; done' >/dev/null
  $engine run -d --name live-idle -v live-vol:/data -l live.seed=idle "$image" sleep 2147483647 >/dev/null
  $engine run --name live-stopped -l live.seed=stopped "$image" sh -c 'echo stopped container output' >/dev/null

  if [ "$engine" = docker ]; then
    docker swarm init --advertise-addr 127.0.0.1 >/dev/null
    docker service create -d --name live-svc --replicas 2 "$image" sleep 2147483647 >/dev/null
    docker network create -d overlay --attachable live-overlay >/dev/null
    seed_private_image || echo "live seed: private registry image not pushed" >&2
  else
    podman pod create --name live-pod >/dev/null
    podman run -d --pod live-pod --name live-pod-member "$image" sleep 2147483647 >/dev/null
  fi
}

[ -f "$marker" ] || { seed && touch "$marker"; }
wait "$daemon"
