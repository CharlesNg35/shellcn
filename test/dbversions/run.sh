#!/usr/bin/env bash
# Runs a SQL plugin's integration suite (the whole package, with the integration tests on) against one server image.
# Usage: test/dbversions/run.sh postgresql|mysql <image>   e.g. mysql mariadb:11
set -euo pipefail
engine=${1:?engine: postgresql or mysql}
image=${2:?image, e.g. postgres:13-alpine}
cd "$(dirname "$0")/../.."
name="shellcn-dbv-$engine-$$"
trap 'docker rm -f "$name" >/dev/null 2>&1 || true; rm -f "${log:-}"' EXIT

case "$engine" in
postgresql)
  docker run -d --rm --name "$name" -e POSTGRES_PASSWORD=shellcn -e POSTGRES_DB=shellcn -p 127.0.0.1::5432 "$image" postgres -c max_prepared_transactions=10 >/dev/null
  ready="pg_isready -h 127.0.0.1 -U postgres -d shellcn && psql -h 127.0.0.1 -U postgres -d shellcn -c 'select 1'"
  port=5432
  ;;
mysql)
  docker run -d --rm --name "$name" -e MYSQL_ROOT_PASSWORD=shellcn -e MYSQL_DATABASE=shellcn -p 127.0.0.1::3306 "$image" >/dev/null
  # MariaDB 11 ships only the mariadb client.
  ready="(command -v mysql >/dev/null && mysql -h127.0.0.1 -uroot -pshellcn -e 'select 1' shellcn) || mariadb -h127.0.0.1 -uroot -pshellcn -e 'select 1' shellcn"
  port=3306
  ;;
*)
  echo "unknown engine: $engine" >&2
  exit 2
  ;;
esac

for _ in $(seq 1 90); do
  docker exec "$name" sh -c "$ready" >/dev/null 2>&1 && break
  sleep 2
done
docker exec "$name" sh -c "$ready" >/dev/null 2>&1 || { echo "$image never became ready" >&2; docker logs "$name" | tail -20; exit 1; }
hostport=$(docker port "$name" "$port/tcp" | head -1 | sed 's/.*://')

if [ "$engine" = postgresql ]; then
  export SHELLCN_POSTGRESQL_INTEGRATION=1
  export SHELLCN_POSTGRESQL_DSN="postgres://postgres:shellcn@127.0.0.1:$hostport/shellcn?sslmode=disable"
else
  export SHELLCN_MYSQL_INTEGRATION=1
  export SHELLCN_MYSQL_DSN="root:shellcn@tcp(127.0.0.1:$hostport)/shellcn"
fi
echo "== $engine on $image"
log=$(mktemp)
set +e
go test -count=1 -timeout 10m "./plugins/$engine/" -v >"$log" 2>&1
status=$?
set -e
grep -E '^(--- |ok|FAIL|panic)|_test\.go:[0-9]+' "$log" || true
[ "$status" -eq 0 ] || tail -60 "$log"
rm -f "$log"
exit "$status"
