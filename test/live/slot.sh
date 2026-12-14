#!/usr/bin/env bash
# Isolated live-test instance per slot: own targets, ports, data dir and server.
# Usage: test/live/slot.sh <slot> up|down|restart-server|stop-server|status|env [profiles...]
# Profiles: shell sql nosql files containers desktop k8s directory proxmox (or "all").
set -euo pipefail
slot=${1:?slot number}; cmd=${2:?command}; shift 2
root=$(cd "$(dirname "$0")/../.." && pwd)
base=$((20000 + slot * 100))

export LIVE_SLOT=$slot
export LIVE_SERVER_PORT=$((base + 81))
export LIVE_PROXY_PORT=$((base + 82))
export LIVE_METRICS_PORT=$((base + 83))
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
export LIVE_RDP_NLA_PORT=$((base + 88))
export LIVE_K8S_PORT=$((base + 43))
export LIVE_LDAP_PORT=$((base + 38))
export LIVE_PVE_PORT=$((base + 6))

dir=${LIVE_DIR:-$root/tmp/live/slot-$slot}
export LIVE_STATE_DIR=$dir
mkdir -p "$dir/data" "$dir/tls"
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
all_profiles="shell sql nosql files containers desktop k8s directory proxmox"
requested=${*:-shell sql}
[[ $requested == all ]] && requested=$all_profiles
profiles=()
for p in $requested; do profiles+=(--profile "$p"); done

port_pids() {
  ss -ltnpH "sport = :$LIVE_SERVER_PORT" 2>/dev/null | grep -o 'pid=[0-9]*' | cut -d= -f2 | sort -u || true
}

stop_pids() {
  local pid
  for pid in "$@"; do kill "$pid" 2>/dev/null || true; done
  for _ in $(seq 1 50); do
    local alive=0
    for pid in "$@"; do kill -0 "$pid" 2>/dev/null && alive=1; done
    [[ $alive == 0 ]] && return 0
    sleep 0.1
  done
  for pid in "$@"; do kill -9 "$pid" 2>/dev/null || true; done
}

# True when pid runs a shellcn server binary (a rebuilt binary reads "(deleted)").
is_server() {
  local exe
  [[ $1 =~ ^[0-9]+$ ]] || return 1
  exe=$(readlink "/proc/$1/exe" 2>/dev/null) || return 1
  [[ $(basename "${exe% (deleted)}") == shellcn ]]
}

# Stops the recorded server and any stale shellcn server on the slot port;
# refuses to touch any other process holding the port.
stop_server() {
  local pids=() pid
  if [[ -f $dir/server.pid ]]; then
    pid=$(<"$dir/server.pid")
    is_server "$pid" && pids+=("$pid")
  fi
  for pid in $(port_pids); do
    if is_server "$pid"; then
      pids+=("$pid")
    else
      echo "port $LIVE_SERVER_PORT is held by a non-shellcn process (pid $pid); not killing it" >&2
      return 1
    fi
  done
  ((${#pids[@]})) && stop_pids "${pids[@]}"
  rm -f "$dir/server.pid"
  for _ in $(seq 1 50); do [[ -z $(port_pids) ]] && return 0; sleep 0.1; done
  echo "port $LIVE_SERVER_PORT is still in use by pid(s) $(port_pids | xargs)" >&2
  return 1
}

start_server() {
  stop_server
  (
    set -a; . "$envfile"; set +a
    cd "$dir"
    SHELLCN_PROXY_ADDR="127.0.0.1:$LIVE_PROXY_PORT" SHELLCN_SERVER_METRICS_ADDR="127.0.0.1:$LIVE_METRICS_PORT" exec setsid "$root/bin/shellcn" --addr "127.0.0.1:$LIVE_SERVER_PORT" --db "$dir/data/shellcn.db"
  ) </dev/null >"$dir/server.log" 2>&1 &
  local pid=$!
  echo "$pid" > "$dir/server.pid"
  for _ in $(seq 1 100); do
    if [[ $(port_pids) == "$pid" ]] && curl -sf "http://127.0.0.1:$LIVE_SERVER_PORT/healthz" >/dev/null; then
      return 0
    fi
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.2
  done
  echo "server pid $pid did not become healthy on :$LIVE_SERVER_PORT; see $dir/server.log" >&2
  return 1
}

print_status() {
  local pid owner
  pid=$(cat "$dir/server.pid" 2>/dev/null || echo none)
  owner=$(port_pids | xargs)
  echo "pid=$pid port=$LIVE_SERVER_PORT listener=${owner:-none}"
  echo "binary=$root/bin/shellcn mtime=$(date -r "$root/bin/shellcn" '+%F %T' 2>/dev/null || echo missing)"
  if [[ $pid != none && $owner == "$pid" ]] && curl -sf "http://127.0.0.1:$LIVE_SERVER_PORT/healthz" >/dev/null; then
    echo "health=ok"
  else
    echo "health=down"
  fi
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
  status) print_status ;;
  env) print_env ;;
  *) echo "unknown command $cmd" >&2; exit 2 ;;
esac
