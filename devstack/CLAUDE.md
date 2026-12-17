# devstack/

The devstack module, `github.com/panyam/goapplib/devstack`: the local stacks every app on a machine shares. The docsite's `reference/devstack` page has the design (#340, #375).

## Layout

- Each stack is a directory with a POSIX `sh` script and a `.mk` an app includes: `lgtm/` runs `grafana/otel-lgtm`, and `dbs/` runs Postgres and Redis. `make exercise-devstack` runs both against real containers.
- `scripts.go` embeds each script, and `cmd/devstack` runs one by hand. The command also gives an app a tool to require, since `go mod tidy` drops a module nothing imports. A new stack adds its script to the embed line and the `stacks` map.
- Every stack's container joins the docker network `devstack` (`DEVSTACK_NETWORK`) with a short alias, such as `postgres` or `otel-collector`.

## Gotchas

- The module cache drops the executable bit, so each `.mk` runs its script with `sh`.
- A script prints only its answer on stdout, such as a URL, and everything else on stderr, so `$(shell ...)` captures the answer alone.
- Grafana adds a copy of a dashboard with no uid on each load, so `lgtm` gives it `<app>-<file>`.
- The Postgres image's first start runs a server on its socket alone, so `dbs` waits with `pg_isready -h 127.0.0.1`.
- `redis-cli` exits 0 when a command fails, so `dbs` reads its replies for `ERR`.
- make expands `$DATABASE_URL` in `DBS_MIGRATE`, so a Makefile writes `$$DATABASE_URL`.
- The package mentions no app by name. Keep consumer names out of its code, docs, commits and PRs.
