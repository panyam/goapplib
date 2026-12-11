# telemetry/

The telemetry module, `github.com/panyam/goapplib/telemetry`: OpenTelemetry metrics, traces and logs for any app, by OTLP push or through a tap, plus the hub and the local Grafana stack. The docsite's `reference/telemetry` and `reference/lgtm` pages have the design (#339, #340, #341).

## Layout

- The root package has `Start`, `Tap`, `Relay`, `Serve` and `Hub`. `telemetrycli` is the `<app> telemetry tap` cobra command. `FilterSlog` sends a log record whole to a local handler and only what an `Allow` passes to OpenTelemetry. `telemetrytest.Walk` checks an app's exports against the same `Allow`.
- `telemetrycli.RunHub` is the hub, and both `cmd/otelhub` and `<app> telemetry hub` run it (#351). The chart's `command` and `podSecurityContext` values run it from an app's own image.
- `cmd/otelhub` is the hub binary, shipped as `ghcr.io/panyam/goapplib-otelhub`. `charts/telemetry-hub` is a Helm library chart for an app's chart, and `charts/charts_test.go` renders it with `helm template` (skips without helm).
- `lgtm/` holds the `lgtm` script and `lgtm.mk`. `make exercise-lgtm` runs them against a real `grafana/otel-lgtm`.
- `charts/kindtest` has a sender pod and a stub app chart. `make exercise-hub-kind` installs them with the hub in a kind cluster (#345).

## Gotchas

- The package names no app. Keep consumer names (agni and others) out of its code, docs, commits and PRs.
- Logs use the pre-1.0 `otlploghttp` and `otelslog`, so an otel bump can change their APIs. As of otel v1.48 the log API uses `attribute.KeyValue` and `attribute.Value`, which now have MAP and SLICE kinds.
- A test that cancels the tap command waits for its "tapping" line, not for `Tap.Connected`, which comes first (#343's flaky CI).
- The chart's image tag in a checkout is `unreleased`. `scripts/otelhub-publish.sh` stamps only the `telemetry-hub.version` define, since stamping every match also rewrote the chart's guard.
- The module cache drops the executable bit, so `lgtm.mk` runs the script with `sh`. Grafana adds a copy of a dashboard with no uid on each load, so `lgtm` gives it `<app>-<file>`.
- `FilterSlog` filters after otelslog converts a record, in a wrapping `log.LoggerProvider`, so it agrees with `Walk`. Filtering slog values directly would have to copy otelslog's handling of groups, `Any` values and errors, which it promotes to the record's `Err` and the SDK exports as `exception.type` too (#348).
