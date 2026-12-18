---
title: "Local stacks"
description: "One Grafana, one Postgres and one Redis for every goapplib app on a machine, each app seeded with its own dashboards, schemas and data."
---

Picture three apps on one laptop. One sends OpenTelemetry, two keep their records in Postgres, and one of those also queues work in Redis. Each used to start its own containers, on its own ports, and each app's dashboards and schemas went in by hand. Now they share one container per service. Each app gets a folder of its own in Grafana and a database of its own in Postgres and in Redis, and it loads its own dashboards, schemas and data into them.

The `github.com/panyam/goapplib/devstack` module ships each stack as a shell script and a Makefile include. `lgtm` runs Grafana with an OpenTelemetry collector. `dbs` runs Postgres and Redis.

## Adopting it

An app adds the `devstack` command as a tool, then includes the stacks it wants from the module's folder:

```sh
go get -tool github.com/panyam/goapplib/devstack/cmd/devstack
```

```
LGTM_APP = notes
LGTM_DASHBOARDS = deploy/grafana
DBS_APP = notes
DBS_SEEDS = deploy/dbs
DEVSTACK := $(shell go list -m -f '{{`{{.Dir}}`}}' github.com/panyam/goapplib/devstack)
include $(DEVSTACK)/lgtm/lgtm.mk
include $(DEVSTACK)/dbs/dbs.mk
```

The tool line keeps devstack in the app's `go.mod`. Nothing in the app's Go code imports devstack, so without it `go mod tidy` drops the requirement, and the include finds nothing. To skip the requirement, an app can run `go mod download -json github.com/panyam/goapplib/devstack@<version>` and read the folder from its `Dir`.

`go tool devstack <stack> <command>` runs a stack's script by hand, such as `go tool devstack dbs status`. The includes run the script beside them with `sh`, since the module cache drops the executable bit.

Each script's `up` starts its containers and does nothing when they're running. `down` removes the containers and keeps their volumes, so the next `up` finds every app's data. `status` says what's running and where.

## Grafana

`make lgtm` starts one `grafana/otel-lgtm` container, `devstack-lgtm`, with its data in the volume `devstack-lgtm-data`. The container holds Grafana, Prometheus, Tempo and Loki behind an OpenTelemetry collector. Grafana answers on 3000, and OTLP on 4317 (gRPC) and 4318 (HTTP).

It waits for Grafana, creates the folder `notes`, and loads each `deploy/grafana/*.json` into it. It overwrites what's there, so a rerun leaves one copy of each dashboard. A dashboard with no `uid` gets `notes-<file name>`, so the next run overwrites it too. It prints the folder's URL.

Grafana tells apps apart by `service.name`. Each app's telemetry sets it, from the app name it passes to `telemetry.Start` or from `OTEL_SERVICE_NAME`, and each dashboard filters on it. One Prometheus and one Tempo serve every app, so a dashboard may compare two apps too.

The app sends its telemetry by push, with `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318`, or through a tap and `<app> telemetry tap --to http://localhost:4318`. [Telemetry](../telemetry/) covers both. `make lgtm-up`, `make lgtm-down` and `make lgtm-status` run the script's other commands.

Grafana's login is `admin` / `admin`, and anonymous visitors are admins too. That's otel-lgtm's default, and fine on a laptop. The stack isn't meant for anything shared.

## Postgres and Redis

`make dbs` starts `pgvector/pgvector:pg18` as `devstack-postgres` and creates the database `notes` the first time. It applies each `deploy/dbs/*.sql` in name order, runs `DBS_MIGRATE` if the app sets one, and prints the database's URL alone on stdout:

```
postgres://postgres:postgres@localhost:5432/notes?sslmode=disable
```

The image is Postgres 18 with pgvector, so a seed may run `CREATE EXTENSION vector`.

Some apps refuse a password in a URL, since it shows in `ps` and in shell history, and read it from `PGPASSWORD` as libpq does. For such an app, `DBS_NO_PASSWORD = 1` makes `make dbs` print the URL without it, and `$(DBS) password` prints the password to set. `DBS_MIGRATE` gets `PGPASSWORD` either way.

To run the app against it, a target takes the URL from the script:

```
DATABASE_URL = $(shell $(DBS) db $(DBS_APP) $(DBS_SEEDS))
```

`make dbs-redis` starts `redis:8` as `devstack-redis` and gives the app a Redis database number of its own. Redis has no named databases, so database 0 records each app's number in the hash `devstack:apps`, and the first app gets 1. It feeds each `deploy/dbs/*.redis` to `redis-cli` in name order and prints the URL, such as `redis://localhost:6379/1`. Redis keeps 64 databases, so 63 apps fit.

Each database records the seeds it took, with each file's sha256. Postgres keeps them in the table `devstack_seeds`, and Redis in the hash `devstack:seeds`. A rerun applies only the seeds it hasn't seen. A seed edited after it was applied stops the run, since applying it twice is rarely what the edit meant. A Postgres seed and its record go in one transaction, so a seed that fails leaves nothing behind.

`DBS_MIGRATE` runs the app's own migrations after the seeds. The script sets `DATABASE_URL` to the app's URL first, so `DBS_MIGRATE = go run ./cmd/notes migrate` migrates the shared database as the app would migrate its own. In a Makefile, a command writes the variable as `$$DATABASE_URL`.

`make dbs-reset` empties the app's Postgres database and its Redis database, then seeds both again and runs `DBS_MIGRATE`. It leaves every other app's data alone. `make dbs-psql` opens `psql` on the app's database. `make dbs-up`, `make dbs-down` and `make dbs-status` run the script's other commands, and `status` lists each app's databases.

The password is `postgres`, and Redis asks for none. Both are fine on a laptop and wrong anywhere else.

## Compose stacks

Every container joins the docker network `devstack`, and the first `up` creates it. On that network, Postgres has the name `postgres`, Redis has `redis`, and Grafana's collector has `otel-collector` and `lgtm`. A compose stack declares the network as external, and its containers reach each service by that name:

```yaml
services:
  notes:
    environment:
      DATABASE_URL: postgres://postgres:postgres@postgres:5432/notes?sslmode=disable
      OTEL_EXPORTER_OTLP_ENDPOINT: http://otel-collector:4318
    networks: [devstack]
networks:
  devstack:
    external: true
```

Run `make dbs` once first, so the database exists and has its seeds.

## Moving them

The environment moves each stack. `DEVSTACK_NETWORK` sets the network for both.

- lgtm reads `LGTM_NAME`, `LGTM_VOLUME`, `LGTM_IMAGE` (`grafana/otel-lgtm:0.42.0`), `LGTM_GRAFANA_PORT`, `LGTM_OTLP_GRPC_PORT` and `LGTM_OTLP_HTTP_PORT`.
- dbs reads `DBS_PG_NAME`, `DBS_PG_VOLUME`, `DBS_PG_IMAGE`, `DBS_PG_PORT`, `DBS_PG_PASSWORD`, `DBS_REDIS_NAME`, `DBS_REDIS_VOLUME`, `DBS_REDIS_IMAGE`, `DBS_REDIS_PORT` and `DBS_REDIS_DATABASES`.

A Postgres already on 5432, such as Homebrew's, makes `dbs up` fail. Set `DBS_PG_PORT` to move it. `make exercise-devstack` sets every one of these to run its own containers, volumes, network and free ports, beside any stack you already run.

Before devstack, the Grafana stack shipped in the telemetry module as `goapplib-lgtm`. Its old volume, `goapplib-lgtm-data`, keeps the metrics and traces it had. `docker volume rm goapplib-lgtm-data` deletes them.
