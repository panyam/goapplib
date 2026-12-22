#!/usr/bin/env bash
# All of CI, in one place, so GitHub's runs and local runs run the same commands
# (panyam/ci-actions local-ci). Each job in .github/workflows/test.yml sets up tools and runs one
# `make ci-<group>`. `make ci` runs every group, one after another.
#
#   scripts/ci.sh test                   the workflows check, make test, versions, READMEs, npm dry run, otelhub image and chart
#   scripts/ci.sh exercise-wasmhost      and the other exercise-* groups: one browser exercise each
#   scripts/ci.sh azurite                the azblob tests against its own Azurite on a free port
#   scripts/ci.sh exercise-storage       the notes app over a folder mount and a fake GitHub
#   scripts/ci.sh exercise-devstack      devstack's stacks against real containers, with docker
#   scripts/ci.sh exercise-hub-kind      the telemetry-hub chart in a kind cluster, with docker, kind and helm
#   scripts/ci.sh windows                go vet and go test in each storage module; GitHub runs it on Windows
#   scripts/ci.sh all                    every group
#
# Each step's output goes to a log folder, and a failing step prints its tail. The run ends with a
# `local-ci-summary:` line, also written to $GITHUB_STEP_SUMMARY on GitHub.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
groups_all=(test exercise-wasmhost exercise-islands exercise-worker-state exercise-tour exercise-walk azurite exercise-storage exercise-devstack exercise-hub-kind windows)
group=${1:-all}
case " all ${groups_all[*]} " in *" $group "*) ;; *) echo "usage: $0 [all|${groups_all[*]// /|}]" >&2; exit 2 ;; esac

log_dir=${LOCAL_CI_ARTIFACTS:-$(mktemp -d)}
failed=0
count() { grep -cE "$1" "$log_dir/$2.log" || true; }
# step <name> <command...>: runs it with its output in the log folder, and prints one line.
step() {
  local name=$1; shift
  echo "ci: $name start"
  local start=$SECONDS
  if "$@" >"$log_dir/$name.log" 2>&1; then
    echo "ci: $name pass, $((SECONDS - start))s"
  else
    echo "ci: $name FAIL, $((SECONDS - start))s. Log: $log_dir/$name.log" >&2
    { grep -E '^(FAIL|XPASS|--- FAIL)' "$log_dir/$name.log" || tail -20 "$log_dir/$name.log"; } | head -20 | sed 's/^/  /' >&2
    # On GitHub the log folder goes away with the runner, so the whole log goes in the job output.
    [ -z "${GITHUB_ACTIONS:-}" ] || cat "$log_dir/$name.log" >&2
    failed=1
  fi
}
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

run_group() {
  case "$1" in
    test)
      step workflows scripts/local-ci check-workflows
      step binaries scripts/local-ci check-binaries
      step make-test make test
      step versions scripts/check-versions.sh
      step readmes scripts/check-readmes.mjs
      step npm-dry-run env DRY_RUN=1 scripts/npm-publish.sh
      step otelhub scripts/otelhub-publish.sh check
      ;;
    azurite)
      local port; port=$(free_port)
      step azurite make test-azurite AZURITE_PORT="$port"
      ;;
    exercise-wasmhost) step exercise-wasmhost make exercise-wasmhost ;;
    exercise-islands) step exercise-islands make exercise-islands ;;
    exercise-worker-state) step exercise-worker-state make exercise-worker-state ;;
    exercise-tour) step exercise-tour make exercise-tour ;;
    exercise-walk) step exercise-walk make exercise-walk ;;
    exercise-storage) step exercise-storage make exercise-storage ;;
    exercise-devstack) step exercise-devstack make exercise-devstack ;;
    exercise-hub-kind) step exercise-hub-kind make exercise-hub-kind ;;
    windows)
      # Every module runs before the group fails, so one run shows each module that breaks.
      for m in $(scripts/go-modules.sh | grep '^storage'); do
        step "windows-${m//\//-}" bash -c "cd $m && go vet ./... && go test ./..."
      done
      ;;
  esac
}

echo "ci: $group (logs in $log_dir)"
if [ "$group" = all ]; then
  for g in "${groups_all[@]}"; do run_group "$g"; done
else
  run_group "$group"
fi

# make ci leaves the tracked files as it found them.
dirty=$(git status --porcelain)
if [ -n "$dirty" ]; then
  echo "ci: the run left the tree dirty:" >&2
  echo "$dirty" | sed 's/^/  /' >&2
  failed=1
fi

# total <pattern> <step>...: matching lines across the steps that ran.
total() {
  local pattern=$1 n=0 f; shift
  for f in "$@"; do
    if [ -f "$log_dir/$f.log" ]; then n=$((n + $(count "$pattern" "$f"))); fi
  done
  echo "$n"
}
summary=()
# Not GOFLAGS=-v: tests that shell out to go run would inherit it and print package names.
go_pkgs=$(total '^ok[[:space:]]' make-test azurite exercise-storage exercise-hub-kind $(cd "$log_dir" && ls windows-*.log 2>/dev/null | sed 's/\.log$//'))
[ "$go_pkgs" = 0 ] || summary+=("$go_pkgs Go packages")
ts_tests=$({ grep -hE '^[[:space:]]*Tests[[:space:]]+[0-9]+ passed' "$log_dir"/make-test.log 2>/dev/null || true; } | { grep -oE '[0-9]+ passed' || true; } | awk '{n += $1} END {print n + 0}')
[ "$ts_tests" = 0 ] || summary+=("$ts_tests TS tests")
# The tour and walk mark a check `ok` or `pending <ticket>`; the other exercises `PASS` or `FAIL (pending <ticket>)`.
checks=$(total '^(PASS|ok) ' exercise-wasmhost exercise-islands exercise-worker-state exercise-tour exercise-walk exercise-devstack)
pending=$(total '^(FAIL \(pending|pending) ' exercise-wasmhost exercise-islands exercise-worker-state exercise-tour exercise-walk)
[ "$checks" = 0 ] || summary+=("$checks exercise checks, $pending pending")
[ "$failed" = 0 ] || summary+=("FAILED")
line="local-ci-summary: $group: $(printf '%s, ' ${summary[@]+"${summary[@]}"} | sed 's/, $//; s/^$/no counts/')"
echo "$line"
[ -z "${GITHUB_STEP_SUMMARY:-}" ] || echo "$line" >>"$GITHUB_STEP_SUMMARY"
exit "$failed"
