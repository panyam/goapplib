package telemetry

import "go.opentelemetry.io/otel/attribute"

// Allow says what an app's telemetry may carry. FilterSlog filters log records with it before they
// leave the app, and telemetrytest.Walk proves with the same list what an app exported, so the
// filter and the proof share one list.
type Allow struct {
	// Keys are the attribute keys allowed on a metric point, a span, an event or a log record, and
	// in a log body that is a map.
	Keys []attribute.Key
	// Value reports whether a string may appear as a string attribute's value, a span's name, an
	// event's name, a span's status description, a log record's message or event name, or a
	// string anywhere in a log record's body. Every such string goes through it. Metric names,
	// severities and numeric values do not.
	Value func(string) bool
}
