#!/bin/sh
# make exercise-devstack (#375): dbs up, down, status, db, redis and reset, and an app's make dbs,
# against a real Postgres and Redis. It runs its own containers, volumes and ports, so a stack you
# already run isn't touched, and removes them at the end.
set -u
cd "$(dirname "$0")"
dbs="sh ../../../devstack/dbs/dbs"
port() { python3 -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
export DBS_PG_NAME="devstack-postgres-exercise-$$" DBS_PG_VOLUME="devstack-postgres-exercise-$$"
export DBS_REDIS_NAME="devstack-redis-exercise-$$" DBS_REDIS_VOLUME="devstack-redis-exercise-$$"
export DBS_PG_PORT=$(port) DBS_REDIS_PORT=$(port) DEVSTACK_NETWORK="devstack-exercise-$$"
work=$(mktemp -d)
cleanup() {
  docker rm -f "$DBS_PG_NAME" "$DBS_REDIS_NAME" >/dev/null 2>&1
  docker volume rm "$DBS_PG_VOLUME" "$DBS_REDIS_VOLUME" >/dev/null 2>&1
  docker network rm "$DEVSTACK_NETWORK" >/dev/null 2>&1
  rm -rf "$work"
}
trap cleanup EXIT
cp -R app/seeds "$work/seeds"

failed=0
check() { # check NAME WANT GOT
  if [ "$2" = "$3" ]; then echo "ok    $1"; else echo "FAIL  $1: want $2, got $3"; failed=1; fi
}
containers() { docker ps -a -q --filter "name=^$1\$" | wc -l | tr -d ' '; }
sql() { docker exec -i "$DBS_PG_NAME" psql -X -tA -U postgres -d "$1" -c "$2" 2>/dev/null; }
rcli() { n=$1; shift; docker exec -i "$DBS_REDIS_NAME" redis-cli -n "$n" "$@" 2>/dev/null | tr -d '\r'; }
mk() { make -s -C app "$@" DBS_SEEDS="$work/seeds"; }

$dbs up >/dev/null 2>&1 && $dbs up >/dev/null 2>&1
check "dbs up twice runs one Postgres" 1 "$(containers "$DBS_PG_NAME")"
check "dbs up twice runs one Redis" 1 "$(containers "$DBS_REDIS_NAME")"
check "a container on the network reaches Postgres as postgres" 1 \
  "$(docker run --rm --network "$DEVSTACK_NETWORK" pgvector/pgvector:pg18 pg_isready -q -h postgres -U postgres >/dev/null 2>&1 && echo 1)"
check "a container on the network reaches Redis as redis" PONG \
  "$(docker run --rm --network "$DEVSTACK_NETWORK" redis:8 redis-cli -h redis ping 2>/dev/null | tr -d '\r')"

url=$(mk dbs DBS_MIGRATE="echo \"\$\$DATABASE_URL\" > $work/migrated" 2>/dev/null)
check "make dbs prints the URL alone" "postgres://postgres:postgres@localhost:$DBS_PG_PORT/exercise-demo?sslmode=disable" "$url"
check "make dbs runs DBS_MIGRATE with DATABASE_URL" "$url" "$(cat "$work/migrated" 2>/dev/null)"
check "dbs db --no-password leaves the password out" "postgres://postgres@localhost:$DBS_PG_PORT/exercise-demo?sslmode=disable" "$($dbs db --no-password exercise-demo 2>/dev/null)"
check "make dbs with DBS_NO_PASSWORD leaves it out" "postgres://postgres@localhost:$DBS_PG_PORT/exercise-demo?sslmode=disable" "$(mk dbs DBS_NO_PASSWORD=1 2>/dev/null)"
check "dbs password prints it" postgres "$($dbs password 2>/dev/null)"
check "DBS_MIGRATE gets PGPASSWORD" postgres "$(mk dbs DBS_MIGRATE='echo $$PGPASSWORD >&2' 2>&1 >/dev/null | tail -1)"
check "make dbs again prints the same URL" "$url" "$(mk dbs 2>/dev/null)"
check "a rerun with nothing new prints nothing on stderr" "" "$(mk dbs 2>&1 >/dev/null)"
check "two runs apply a seed once" 1 "$(sql exercise-demo 'SELECT count(*) FROM notes')"
check "the URL answers from this machine" 1 "$(python3 -I -c '
import socket, sys
s = socket.create_connection(("127.0.0.1", int(sys.argv[1])), 5)
s.sendall(b"\x00\x00\x00\x08\x04\xd2\x16\x2f")  # SSLRequest: Postgres answers N or S
print(1 if s.recv(1) in (b"N", b"S") else 0)' "$DBS_PG_PORT" 2>/dev/null)"

printf "INSERT INTO notes (body) VALUES ('second');\n" >"$work/seeds/002-more.sql"
mk dbs >/dev/null 2>&1
check "a new seed is applied on the next run, alone" 2 "$(sql exercise-demo 'SELECT count(*) FROM notes')"

printf "INSERT INTO notes (body) VALUES ('second, changed');\n" >"$work/seeds/002-more.sql"
check "a changed seed stops the run" 1 "$(mk dbs 2>&1 | grep -c 'changed after exercise-demo took it')"
rm "$work/seeds/002-more.sql"

printf "INSERT INTO notes (body) VALUES ('half');\nSELECT * FROM missing;\n" >"$work/seeds/003-bad.sql"
mk dbs >/dev/null 2>&1
check "a failing seed fails make dbs" 2 "$(mk dbs >/dev/null 2>&1; echo $?)"
check "a failing seed leaves no rows" 2 "$(sql exercise-demo 'SELECT count(*) FROM notes')"
check "a failing seed leaves no record" 0 "$(sql exercise-demo "SELECT count(*) FROM devstack_seeds WHERE name = '003-bad.sql'")"
rm "$work/seeds/003-bad.sql"

$dbs db other >/dev/null 2>&1
check "an app may create the vector extension" 1 "$(sql other 'CREATE EXTENSION IF NOT EXISTS vector' >/dev/null && sql other "SELECT count(*) FROM pg_extension WHERE extname = 'vector'")"
check "another app gets a database without the first app's tables" "" "$(sql other "SELECT to_regclass('notes')")"

check "make dbs-redis gives the first app database 1" "redis://localhost:$DBS_REDIS_PORT/1" "$(mk dbs-redis 2>/dev/null)"
check "make dbs-redis again keeps database 1" "redis://localhost:$DBS_REDIS_PORT/1" "$(mk dbs-redis 2>/dev/null)"
check "the Redis seed ran once" "2" "$(rcli 1 LLEN queue)"
check "another app gets database 2" "redis://localhost:$DBS_REDIS_PORT/2" "$($dbs redis other 2>/dev/null)"
check "another app's Redis database is empty" "" "$(rcli 2 GET greeting)"
rcli 2 SET mine kept >/dev/null

printf "SET ok yes\nNOSUCHCOMMAND x\n" >"$work/seeds/002-bad.redis"
check "a failing Redis seed fails make dbs-redis" 1 "$(mk dbs-redis >/dev/null 2>&1 || echo 1)"
rm "$work/seeds/002-bad.redis"
rcli 1 DEL ok >/dev/null

sql exercise-demo "INSERT INTO notes (body) VALUES ('scratch')" >/dev/null
rcli 1 SET scratch x >/dev/null
mk dbs-reset >/dev/null 2>&1
check "reset leaves the seeded rows alone" 1 "$(sql exercise-demo 'SELECT count(*) FROM notes')"
check "reset clears the app's Redis database" "" "$(rcli 1 GET scratch)"
check "reset seeds Redis again" hello "$(rcli 1 GET greeting)"
check "reset leaves another app's Redis alone" kept "$(rcli 2 GET mine)"
check "reset leaves another app's database alone" 1 "$(sql postgres "SELECT count(*) FROM pg_database WHERE datname = 'other'")"

check "dbs status lists both apps' databases" 2 "$($dbs status 2>/dev/null | grep -cE 'database  (exercise-demo|other)$')"

$dbs down >/dev/null 2>&1
check "dbs down removes Postgres" 0 "$(containers "$DBS_PG_NAME")"
check "dbs down removes Redis" 0 "$(containers "$DBS_REDIS_NAME")"
$dbs up >/dev/null 2>&1
check "Postgres data survives down and up" 1 "$(sql exercise-demo 'SELECT count(*) FROM notes')"
check "Redis data survives down and up" hello "$(rcli 1 GET greeting)"

check "make dbs without DBS_APP says so" 1 "$(make -s -C app dbs DBS_APP= 2>&1 | grep -c 'set DBS_APP')"

[ $failed = 0 ] && echo "exercise-devstack dbs: every check passed"
exit $failed
