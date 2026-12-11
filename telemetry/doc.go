// Package telemetry sends an app's OpenTelemetry metrics, spans and logs to two outlets. Push sends them
// over OTLP/HTTP to the collector the standard OTEL_* variables name. A Tap streams them to whoever
// connects to it, and Relay posts that stream into a collector the app can't reach, such as
// grafana/otel-lgtm on a laptop.
//
// The package knows no app. Each app makes its own instruments on the providers Start returns, and
// decides what its spans record. telemetrytest checks that nothing an app exports names what it
// must not.
//
// The tap's stream is a run of frames, each a kind byte, a four-byte big-endian length and that
// many bytes. A metrics, traces or logs frame holds the protobuf body an OTLP/HTTP exporter would
// post to /v1/metrics, /v1/traces or /v1/logs. A keepalive frame is empty.
package telemetry
