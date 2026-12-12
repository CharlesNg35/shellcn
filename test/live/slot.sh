#!/usr/bin/env bash
# Isolated live-test instance per slot: own targets, ports, data dir and server.
# Usage: test/live/slot.sh <slot> up|down|restart-server|stop-server|env [profiles...]
# Profiles: shell sql nosql files containers desktop k8s directory (or "all").
set -euo pipefail
slot=${1:?slot number}; cmd=${2:?command}; shift 2
root=$(cd "$(dirname "$0")/../.." && pwd)
base=$((20000 + slot * 100))

export LIVE_SLOT=$slot
export LIVE_SERVER_PORT=$((base + 81))
export LIVE_SSH_PORT=$((base + 22))
export LIVE_PG_PORT=$((base + 32))
export LIVE_MYSQL_PORT=$((base + 33))
export LIVE_MONGO_PORT=$((base + 17))
export LIVE_REDIS_PORT=$((base + 79))
export LIVE_SFTP_PORT=$((base + 23))
export LIVE_FTP_PORT=$((base + 21))
export LIVE_FTP_PASV_MIN=$((base + 50)) LIVE_FTP_PASV_MAX=$((base + 54))
export LIVE_FTPS_PORT=$((base + 24))
export LIVE_FTPS_PASV_MIN=$((base + 60)) LIVE_FTPS_PASV_MAX=$((base + 64))
export LIVE_SMB_PORT=$((base + 45))
export LIVE_S3_PORT=$((base + 90))
export LIVE_WEBDAV_PORT=$((base + 91))
export LIVE_VNC_PORT=$((base + 59))
export LIVE_RDP_PORT=$((base + 89))
export LIVE_K8S_PORT=$((base + 43))
export LIVE_LDAP_PORT=$((base + 38))

dir=${LIVE_DIR:-$root/tmp/live/slot-$slot}
export LIVE_STATE_DIR=$dir
mkdir -p "$dir/data" "$dir/tls" "$dir/k3s"
envfile=$dir/.env
if [[ ! -f $envfile ]]; then
  (
    umask 077
    {
      echo "SHELLCN_MASTER_KEY=$(openssl rand -base64 32)"
      echo "SHELLCN_BOOTSTRAP_ADMIN_USERNAME=admin"
      echo "SHELLCN_BOOTSTRAP_ADMIN_PASSWORD=Live-$(openssl rand -hex 8)"
    } > "$envfile"
  )
fi
if [[ ! -f $dir/tls/server.crt ]]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=127.0.0.1" \
    -addext "subjectAltName=IP:127.0.0.1,DNS:localhost" \
    -keyout "$dir/tls/server.key" -out "$dir/tls/server.crt" 2>/dev/null
  chmod 644 "$dir/tls/server.key" "$dir/tls/server.crt"
fi

compose=(docker compose -f "$root/test/live/compose.yml")
all_profiles="shell sql nosql files containers desktop k8s directory"
requested=${*:-shell sql}
[[ $requested == all ]] && requested=$all_profiles
profiles=()
for p in $requested; do profiles+=(--profile "$p"); done

stop_server() {
  if [[ -f $dir/server.pid ]]; then
    local pid
    pid=$(cat "$dir/server.pid")
    kill "$pid" 2>/dev/null || true
    for _ in $(seq 1 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
    rm -f "$dir/server.pid"
  fi
}

start_server() {
  stop_server
  (
    set -a; . "$envfile"; set +a
    cd "$dir"
    exec setsid "$root/bin/shellcn" --addr "127.0.0.1:$LIVE_SERVER_PORT" --db "$dir/data/shellcn.db"
  ) </dev/null >"$dir/server.log" 2>&1 &
  echo $! > "$dir/server.pid"
  for _ in $(seq 1 100); do
    curl -sf "http://127.0.0.1:$LIVE_SERVER_PORT/healthz" >/dev/null && return 0
    sleep 0.2
  done
  echo "server did not become healthy; see $dir/server.log" >&2
  return 1
}

remove_agents() {
  local ids
  ids=$(docker ps -aq --filter "label=shellcn.live.slot=$slot")
  [[ -z $ids ]] || docker rm -f $ids >/dev/null
}

print_env() {
  echo "LIVE_SLOT=$LIVE_SLOT"
  echo "LIVE_BASE_URL=http://127.0.0.1:$LIVE_SERVER_PORT"
  echo "LIVE_ENV_FILE=$envfile"
  echo "LIVE_STATE_DIR=$dir"
  echo "LIVE_ROOT=$root"
  env | grep -E '^LIVE_[A-Z0-9_]+_(PORT|MIN|MAX)=' | sort
}

case $cmd in
  up)
    "${compose[@]}" "${profiles[@]}" up -d --wait --wait-timeout "${LIVE_WAIT_TIMEOUT:-600}"
    start_server ;;
  down)
    stop_server; remove_agents
    "${compose[@]}" --profile '*' down -v --remove-orphans ;;
  restart-server) start_server ;;
  stop-server) stop_server ;;
  env) print_env ;;
  *) echo "unknown command $cmd" >&2; exit 2 ;;
esac
