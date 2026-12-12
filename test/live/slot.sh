#!/usr/bin/env bash
# Isolated live-test instance per slot: own targets, ports, data dir and server.
# Usage: test/live/slot.sh <slot> up|down|restart-server|env [profiles...]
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
dir=${LIVE_DIR:-$root/tmp/live/slot-$slot}
mkdir -p "$dir/data"
envfile=$dir/.env
if [[ ! -f $envfile ]]; then
  umask 077
  {
    echo "SHELLCN_MASTER_KEY=$(openssl rand -base64 32)"
    echo "SHELLCN_BOOTSTRAP_ADMIN_USERNAME=admin"
    echo "SHELLCN_BOOTSTRAP_ADMIN_PASSWORD=Live-$(openssl rand -hex 8)"
  } > "$envfile"
fi
compose=(docker compose -f "$root/test/live/compose.yml")
profiles=()
for p in "${@:-shell sql}"; do for q in $p; do profiles+=(--profile "$q"); done; done

start_server() {
  stop_server
  (set -a; . "$envfile"; set +a; cd "$dir" && setsid nohup "$root/bin/shellcn" --addr "127.0.0.1:$LIVE_SERVER_PORT" --db "$dir/data/shellcn.db" </dev/null >"$dir/server.log" 2>&1 & echo $! > "$dir/server.pid")
  for _ in $(seq 1 50); do curl -sf "http://127.0.0.1:$LIVE_SERVER_PORT/healthz" >/dev/null && return 0; sleep 0.2; done
  echo "server did not become healthy; see $dir/server.log" >&2; return 1
}
stop_server() {
  if [[ -f $dir/server.pid ]]; then kill "$(cat "$dir/server.pid")" 2>/dev/null || true; rm -f "$dir/server.pid"; sleep 0.5; fi
}

case $cmd in
  up) "${compose[@]}" "${profiles[@]}" up -d --wait; start_server ;;
  down) stop_server; "${compose[@]}" --profile '*' down -v --remove-orphans ;;
  restart-server) start_server ;;
  env)
    echo "LIVE_SLOT=$LIVE_SLOT"; echo "LIVE_BASE_URL=http://127.0.0.1:$LIVE_SERVER_PORT"
    echo "LIVE_SSH_PORT=$LIVE_SSH_PORT"; echo "LIVE_PG_PORT=$LIVE_PG_PORT"; echo "LIVE_MYSQL_PORT=$LIVE_MYSQL_PORT"
    echo "LIVE_MONGO_PORT=$LIVE_MONGO_PORT"; echo "LIVE_REDIS_PORT=$LIVE_REDIS_PORT"; echo "LIVE_ENV_FILE=$envfile" ;;
  *) echo "unknown command $cmd" >&2; exit 2 ;;
esac
