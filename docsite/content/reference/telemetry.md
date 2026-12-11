---
title: "Telemetry"
description: "Send an app's OpenTelemetry metrics and spans to a collector, by OTLP push or through a tap a laptop relays, and prove they name nothing they must not."
---

Picture an app running in a cluster, and you on a laptop with Grafana. The app can push its metrics and spans to a collector in the cluster, if there is one. Your laptop's collector is out of the app's reach, though. So the app serves a tap, which streams its telemetry to whoever connects. On the laptop, `<app> telemetry tap` reads the stream and posts it into the local collector.

`github.com/panyam/goapplib/telemetry` is a Go module of its own in goapplib's repo, tagged `telemetry/vX.Y.Z`. It came from agni's server, and it knows no app. Each app makes its own instruments and decides what its spans record.

## Start

`Start` makes a meter provider and a tracer provider. Their resource names the app and its version. `OTEL_SERVICE_NAME` and `OTEL_RESOURCE_ATTRIBUTES` go on top, so an operator's name wins.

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
```

`Push` reads the standard variables: `OTEL_EXPORTER_OTLP_ENDPOINT` or its `_METRICS_` and `_TRACES_` forms, with their headers, protocol and timeout. `OTEL_TRACES_SAMPLER` picks which spans are kept. `OTEL_METRIC_EXPORT_INTERVAL` sets how often metrics go. Metrics go to a tap once a minute unless `Outlets.TapInterval` says otherwise.

## The tap

`Serve(ctx, addr, tap)` serves the tap at `/otel/tap` on a listener of its own, away from the app's API mux. An app usually binds it from a `--telemetry :9464` flag. On a pod, `kubectl port-forward pod/<name> 9464` reaches it.

A tap with no client does no work. Its metric exporter skips each export, and its span processor drops each span before batching it. A client that falls 64 frames behind loses frames rather than growing a buffer, and `Tap.Dropped` counts them. A quiet stream gets a keepalive every 15 seconds, so a port-forward doesn't close it as idle.

The stream's Content-Type is `application/x-otlp-frames`. It's a run of frames, each a kind byte (`m` for metrics, `t` for traces, `k` for a keepalive), a four-byte big-endian length, and that many bytes. A metrics or traces frame holds the protobuf body an OTLP/HTTP exporter would post to `/v1/metrics` or `/v1/traces`. The OpenTelemetry exporters encode it themselves, and a relay posts it on unchanged. `WriteFrame` and `ReadFrame` read and write the frames.

## The relay

An app mounts `telemetrycli.Command("notes")` on its root command and gets `notes telemetry tap`:

```sh
docker run -p 3000:3000 -p 4318:4318 grafana/otel-lgtm
notes telemetry tap --server http://localhost:9464 --to http://localhost:4318
```

It posts each frame to the collector, and reconnects when the app restarts. It waits a second before the first retry, then twice as long after each failure, up to half a minute. A frame the collector refuses is lost, and the stream goes on. A server that answers with anything other than a tap's stream stops it with `ErrNotATap`, since a retry wouldn't help. `Relay` does the same from Go.

## Proving what the telemetry holds

A span's attribute can leak what an app must never export, such as a user's file name or a customer's data. `telemetrytest.Walk` reads every metric point, span, event and status description, and checks each attribute key against a list and each string against a predicate:

```go
reader := sdkmetric.NewManualReader()
spans := tracetest.NewSpanRecorder()
// ... run the app's instruments against providers over reader and spans ...
var rm metricdata.ResourceMetrics
_ = reader.Collect(ctx, &rm)
w := telemetrytest.Walk(rm, spans.Ended(), telemetrytest.Allow{
    Keys:  []attribute.Key{"notes.kind", "rpc.method"},
    Value: func(v string) bool { return fixedWords[v] },
})
if w.Points < 5 || w.Spans < 1 {
    t.Fatalf("walked %d points and %d spans", w.Points, w.Spans)
}
for _, p := range w.Problems {
    t.Error(p)
}
```

Check the counts too. A walk over nothing finds no problems.
