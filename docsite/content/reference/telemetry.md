---
title: "Telemetry"
description: "Send an app's OpenTelemetry metrics, spans and logs to a collector, by OTLP push or through a tap a laptop relays, gather a deployment's pods in one hub, and prove they name nothing they must not."
---

Picture an app running in a cluster, and you on a laptop with Grafana. The app can push its metrics, spans and logs to a collector in the cluster, if there is one. Your laptop's collector is out of the app's reach, though. So the app serves a tap, which streams its telemetry to whoever connects. On the laptop, `<app> telemetry tap` reads the stream and posts it into the local collector.

`github.com/panyam/goapplib/telemetry` is a Go module of its own in goapplib's repo, tagged `telemetry/vX.Y.Z`. It knows no app. Each app makes its own instruments, and decides what its spans and log lines record.

## Start

`Start` makes a meter provider, a tracer provider and a logger provider. Their resource names the app and its version, and the instance by the host's name as `service.instance.id`. In a Kubernetes pod it names the pod too, as `k8s.pod.name`, since Kubernetes names a pod's host after the pod, so several replicas keep their own series with nothing set in the environment (#355). An app passes attributes of its own as `Start`'s last arguments, such as the role a replica runs. `OTEL_SERVICE_NAME`, `OTEL_SERVICE_INSTANCE_ID` and `OTEL_RESOURCE_ATTRIBUTES` go on top of all of these, so an operator's values win.

```go
tap := telemetry.NewTap()
p, err := telemetry.Start(ctx, "notes", version, telemetry.Outlets{
    Push: pushFlag, // OTLP/HTTP to where OTEL_EXPORTER_OTLP_ENDPOINT says
    Tap:  tap,      // streamed to tap clients; nil for none
})
if err != nil {
    return err
}
defer p.Shutdown(context.Background())
requests, _ := p.Meter.Meter("notes").Int64Counter("notes.requests")
log := slog.New(p.Slog("notes"))
log.InfoContext(ctx, "note saved", "kind", "markdown")
```

`Providers.Slog` returns a `slog.Handler` for the logger provider, so an app keeps logging with `log/slog`. A line logged with a context inside a span carries that span's trace and span ids, and Grafana links the log line to its trace.

`Push` reads the standard variables: `OTEL_EXPORTER_OTLP_ENDPOINT` or its `_METRICS_`, `_TRACES_` and `_LOGS_` forms, with their headers, protocol and timeout. `OTEL_TRACES_SAMPLER` picks which spans are kept. `OTEL_METRIC_EXPORT_INTERVAL` sets how often metrics go. Metrics go to a tap once a minute unless `Outlets.TapInterval` says otherwise.

## The tap

`Serve(ctx, addr, tap)` serves the tap at `/otel/tap` on a listener of its own, away from the app's API mux. An app usually binds it from a `--telemetry :9464` flag. On a pod, `kubectl port-forward pod/<name> 9464` reaches it.

A tap with no client does no work. Its metric exporter skips each export, and its span processor drops each span before batching it. Its log processor reports itself disabled, so slog doesn't even build the record. A client that falls 64 frames behind loses frames rather than growing a buffer, and `Tap.Dropped` counts them. A quiet stream gets a keepalive every 15 seconds, so a port-forward doesn't close it as idle.

The stream's Content-Type is `application/x-otlp-frames`. It's a run of frames, each a kind byte (`m` for metrics, `t` for traces, `l` for logs, `k` for a keepalive), a four-byte big-endian length, and that many bytes. A metrics, traces or logs frame holds the protobuf body an OTLP/HTTP exporter would post to `/v1/metrics`, `/v1/traces` or `/v1/logs`. The OpenTelemetry exporters encode it themselves, and a relay posts it on unchanged. `WriteFrame` and `ReadFrame` read and write the frames.

## The relay

An app mounts `telemetrycli.Command("notes")` on its root command and gets `notes telemetry tap`:

```sh
docker run -p 3000:3000 -p 4318:4318 grafana/otel-lgtm
notes telemetry tap --server http://localhost:9464 --to http://localhost:4318
```

On a machine with several apps, [Local stacks](../devstack/) runs one shared Grafana, and `make lgtm` loads each app's dashboards into a folder of its own.

It posts each frame to the collector, and reconnects when the app restarts. It waits a second before the first retry, then twice as long after each failure, up to half a minute. A frame the collector refuses is lost, and the stream goes on. A server that answers with anything other than a tap's stream stops it with `ErrNotATap`, since a retry wouldn't help. `Relay` does the same from Go.

## One tap for a deployment

A tap is per process. With an app running as five pods, tapping one pod shows a fifth of the traffic, and the whole deployment takes five port-forwards. So the pods push to a hub instead, and the hub serves one tap for all of them.

The hub is `otelhub`, a binary in the telemetry module, shipped as the image `ghcr.io/panyam/goapplib-otelhub`. It runs an OTLP/HTTP receiver on 4318 and the tap on 9464. Each body a pod pushes goes, unchanged, to every tap client. With `--upstream`, it also goes to a collector such as a customer's Datadog agent. The hub passes on bytes each app's own telemetry already checked, so it checks no allowlist of its own. It takes OTLP protobuf, plain or gzipped, and answers JSON with 415. A pod gets 200 once the tap has its body, whether or not the upstream is up.

An app's chart includes the hub from the `telemetry-hub` library chart:

```yaml
# Chart.yaml
dependencies:
  - name: telemetry-hub
    version: 0.8.27
    repository: oci://ghcr.io/panyam/charts
```

```yaml
# templates/telemetry-hub.yaml
{{`{{- if (.Values.telemetryHub | default dict).enabled }}`}}
{{`{{ include "telemetry-hub.deployment" . }}`}}
---
{{`{{ include "telemetry-hub.service" . }}`}}
{{`{{- end }}`}}
```

The app's pods set `OTEL_EXPORTER_OTLP_ENDPOINT` to `{{`{{ include "telemetry-hub.endpoint" . }}`}}`, and `Start` names each pod from its host, so a dashboard can split by pod. `.Values.telemetryHub.upstream` names the upstream. An API key for it goes in a Secret, holding `k1=v1,k2=v2`, which `upstreamHeadersSecret.name` and `.key` point at. The chart's [README](https://github.com/panyam/goapplib/tree/main/telemetry/charts/telemetry-hub) lists every value.

Then one port-forward shows every pod:

```sh
kubectl port-forward svc/<release>-telemetry 9464
notes telemetry tap --server http://localhost:9464 --to http://localhost:4318
```

A registry that approves images one at a time may refuse a second image. The hub also runs from the app's own binary, as `notes telemetry hub`, since `telemetrycli.Command` includes it beside `tap`. The chart runs it from the app's image with three values:

```yaml
telemetryHub:
  enabled: true
  image: {repository: ghcr.io/acme/notes, tag: v1.4.0}
  command: [notes, telemetry, hub]
  podSecurityContext: {runAsNonRoot: true, runAsUser: 10001}
```

`podSecurityContext` carries the uid the app's image runs as. The kubelet won't start an image whose `USER` is a name under `runAsNonRoot` without it. An app with its own command-line framework calls `telemetrycli.RunHub` with the same arguments.

The hub runs one replica, since a second would split the pods' pushes across two taps.

## Logs with free text

An app's own log lines often carry what it must never export, such as a user's file name in an error. `Providers.Slog` sends every field of every record, so an app can only send a line it has checked by hand. `FilterSlog` sends each record whole to a local handler, and a filtered copy to OpenTelemetry:

```go
allow := telemetry.Allow{
    Keys:  []attribute.Key{"kind", "rpc.method", "exception.message"},
    Value: func(v string) bool { return fixedWords[v] },
}
log := slog.New(telemetry.FilterSlog(slog.NewTextHandler(os.Stderr, nil), p.Logger, "notes", allow,
    telemetry.FilterOptions{Placeholder: "redacted"}))
log.Error("opened /home/u/board.kicad_pcb", "path", "/home/u/board.kicad_pcb", "kind", "parse")
```

Stderr gets that line whole. OpenTelemetry gets the message `redacted` and `kind=parse`, and `path` is dropped, since `path` isn't listed. An attribute goes only when its key is listed, or its group's outermost name is, and every string in it passes `Value`. With an empty `Placeholder`, a record whose message fails doesn't go at all. A logged error goes as `exception.message`, under the same two checks, and its type is never sent. The filter reads each record after it is converted to OpenTelemetry's form, so it keeps exactly what `Walk` below accepts with the same `Allow`.

## Proving what the telemetry holds

A span's attribute or a log line can leak what an app must never export, such as a user's file name or a customer's data. `telemetrytest.Walk` reads every metric point, span, event, status description and log record. It checks each attribute key against a list, and each string against a predicate, including every string inside a log body or a map value. A log line's error reaches it as the `exception.message` attribute.

```go
reader := sdkmetric.NewManualReader()
spans := tracetest.NewSpanRecorder()
logs := &telemetrytest.LogRecorder{}
// ... run the app's instruments and logging against providers over reader, spans and logs ...
var rm metricdata.ResourceMetrics
_ = reader.Collect(ctx, &rm)
w := telemetrytest.Walk(telemetrytest.Exported{Metrics: rm, Spans: spans.Ended(), Logs: logs.Records()}, telemetrytest.Allow{
    Keys:  []attribute.Key{"notes.kind", "rpc.method"},
    Value: func(v string) bool { return fixedWords[v] },
})
if w.Points < 5 || w.Spans < 1 || w.Logs < 1 {
    t.Fatalf("walked %d points, %d spans and %d logs", w.Points, w.Spans, w.Logs)
}
for _, p := range w.Problems {
    t.Error(p)
}
```

Check the counts too. A walk over nothing finds no problems.
