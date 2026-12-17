#!/bin/sh
# make exercise-devstack (#340): lgtm up, down and status, and an app's make lgtm, against a real
# grafana/otel-lgtm. It runs its own container, volume and ports, so a stack you already run
# isn't touched, and removes both at the end.
set -u
cd "$(dirname "$0")"
lgtm="sh ../../../devstack/lgtm/lgtm"
port() { python3 -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
export LGTM_NAME="goapplib-lgtm-exercise-$$" LGTM_VOLUME="goapplib-lgtm-exercise-$$"
export LGTM_GRAFANA_PORT=$(port) LGTM_OTLP_GRPC_PORT=$(port) LGTM_OTLP_HTTP_PORT=$(port)
export DEVSTACK_NETWORK="devstack-exercise-$$"
grafana="http://localhost:$LGTM_GRAFANA_PORT"
cleanup() {
  docker rm -f "$LGTM_NAME" >/dev/null 2>&1
  docker volume rm "$LGTM_VOLUME" >/dev/null 2>&1
  docker network rm "$DEVSTACK_NETWORK" >/dev/null 2>&1
}
trap cleanup EXIT

failed=0
check() { # check NAME WANT GOT
  if [ "$2" = "$3" ]; then echo "ok    $1"; else echo "FAIL  $1: want $2, got $3"; failed=1; fi
}
containers() { docker ps -a -q --filter "name=^$LGTM_NAME\$" | wc -l | tr -d ' '; }
# copies TITLE: how many dashboards titled TITLE the folder holds.
copies() {
  curl -fsS -u admin:admin "$grafana/api/search?folderUIDs=exercise-demo&type=dash-db" 2>/dev/null |
    python3 -I -c '
import json, sys
try:
    print(sum(1 for d in json.load(sys.stdin) if d["title"] == sys.argv[1]))
except ValueError:
    print("no answer from Grafana")' "$1"
}

$lgtm up >/dev/null && $lgtm up >/dev/null
check "lgtm up twice runs one container" 1 "$(containers)"
check "lgtm status says it's running" 1 "$($lgtm status | grep -c 'is running')"
# lgtm up doesn't wait for the collector, so the probe asks for up to a minute.
check "a container on the network reaches the collector as otel-collector" 200 \
  "$(docker run --rm --network "$DEVSTACK_NETWORK" grafana/otel-lgtm:0.42.0 sh -c '
    for i in $(seq 60); do
      c=$(curl -s -o /dev/null -w "%{http_code}" -X POST -H "Content-Type: application/json" -d {} http://otel-collector:4318/v1/traces)
      [ "$c" = 200 ] && break
      sleep 1
    done
    echo "$c"' 2>/dev/null)"

make -s -C app lgtm || failed=1
make -s -C app lgtm >/dev/null || failed=1
check "make lgtm made the folder" 200 "$(curl -s -o /dev/null -w '%{http_code}' -u admin:admin "$grafana/api/folders/exercise-demo")"
check "two runs leave one Demo requests" 1 "$(copies 'Demo requests')"
check "two runs leave one Demo exported, which had a stale id and no uid" 1 "$(copies 'Demo exported')"

$lgtm down >/dev/null
check "lgtm down removes the container" 0 "$(containers)"
check "lgtm down keeps the volume" "$LGTM_VOLUME" "$(docker volume inspect -f '{{.Name}}' "$LGTM_VOLUME" 2>/dev/null)"

LGTM_WAIT=120 $lgtm up >/dev/null
i=0; until curl -fsS -o /dev/null "$grafana/api/health" 2>/dev/null || [ $i -ge 120 ]; do i=$((i + 1)); sleep 1; done
check "the dashboards survive down and up" 1 "$(copies 'Demo requests')"

check "make lgtm without LGTM_APP says so" 1 "$(make -s -C app lgtm LGTM_APP= 2>&1 | grep -c 'set LGTM_APP')"

[ $failed = 0 ] && echo "exercise-lgtm: every check passed"
exit $failed
