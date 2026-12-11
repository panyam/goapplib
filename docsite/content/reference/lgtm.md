---
title: "Local Grafana"
description: "One grafana/otel-lgtm stack for every goapplib app on a machine, and make lgtm to load each app's dashboards into a folder of its own."
---

Picture three goapplib apps on one laptop, each sending OpenTelemetry somewhere. Checking any of them in Grafana used to mean its own `docker run`, its own ports, and importing its dashboards by hand. Now all three share one stack, and each app's dashboards go in a folder named after it.

The stack is one `grafana/otel-lgtm` container: Grafana, Prometheus, Tempo and Loki, with an OpenTelemetry collector in front. It runs as `goapplib-lgtm`, keeps its data in the volume `goapplib-lgtm-data`, and listens on the usual ports. Grafana is on 3000, and OTLP on 4317 (gRPC) and 4318 (HTTP).

Apps stay apart by `service.name`. Each app's telemetry sets it, from the app name it passes to `telemetry.Start` or from `OTEL_SERVICE_NAME`, and each dashboard filters on it. One Prometheus and one Tempo serve every app, so a dashboard may compare two apps too.

## Adopting it

The script and the Makefile include ship in the `github.com/panyam/goapplib/telemetry` module, under `lgtm/`. An app that requires the module includes `lgtm.mk` from the module cache:

```
LGTM_APP = notes
LGTM_DASHBOARDS = deploy/grafana
include $(shell go list -m -f '{{`{{.Dir}}`}}' github.com/panyam/goapplib/telemetry)/lgtm/lgtm.mk
```

Then `make lgtm` starts the stack if it isn't running, waits for Grafana, creates the folder `notes`, and loads each `deploy/grafana/*.json` into it. It overwrites what's there, so a rerun leaves one copy of each dashboard. A dashboard with no `uid` gets `notes-<file name>`, so it's overwritten on the next run too, rather than added again. It prints the folder's URL.

The app sends its telemetry to the stack by push, with `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318`, or through a tap and `<app> telemetry tap --to http://localhost:4318`. [Telemetry](../telemetry/) covers both.

`make lgtm-up`, `make lgtm-down` and `make lgtm-status` run the script's other commands:

- `lgtm up` starts the stack, and does nothing when it's already running.
- `lgtm down` stops and removes the container. The volume keeps every app's metrics, traces and dashboards for the next `up`.
- `lgtm status` says whether it's running, and prints its URLs.

The module cache drops the executable bit, so `lgtm.mk` runs the script with `sh`. Run it by hand the same way: `sh $(go list -m -f '{{`{{.Dir}}`}}' github.com/panyam/goapplib/telemetry)/lgtm/lgtm status`.

Grafana's login is `admin` / `admin`, and anonymous visitors are admins too. That's otel-lgtm's default, and fine on a laptop. The stack isn't meant for anything shared.

## Moving it

The environment moves the stack: `LGTM_NAME`, `LGTM_VOLUME`, `LGTM_IMAGE` (`grafana/otel-lgtm:0.42.0`), `LGTM_GRAFANA_PORT`, `LGTM_OTLP_GRPC_PORT` and `LGTM_OTLP_HTTP_PORT`. `make exercise-lgtm` uses them to run its own stack on free ports, beside any stack you already have.
