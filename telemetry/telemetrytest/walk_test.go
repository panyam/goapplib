package telemetrytest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// secret is text an app must never export.
const secret = "VDD_3V3"

var (
	keyKind = attribute.Key("app.kind")
	keyTags = attribute.Key("app.tags")
	allow   = Allow{
		Keys:  []attribute.Key{keyKind, keyTags},
		Value: func(v string) bool { return !strings.Contains(v, secret) },
	}
)

// export records a counter, a histogram, a gauge, one span with an event, and one log record,
// each with attrs. The span and event are named name, and the log's body is body.
func export(t *testing.T, name, status string, body attribute.Value, attrs ...attribute.KeyValue) Exported {
	t.Helper()
	ctx := context.Background()
	reader := sdkmetric.NewManualReader()
	spans := tracetest.NewSpanRecorder()
	logs := &LogRecorder{}
	m := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")
	at := metric.WithAttributes(attrs...)
	c, _ := m.Int64Counter("test.requests")
	c.Add(ctx, 1, at)
	h, _ := m.Float64Histogram("test.seconds")
	h.Record(ctx, 0.5, at)
	g, _ := m.Int64Gauge("test.held")
	g.Record(ctx, 7, at)
	_, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("test").Start(ctx, name, trace.WithAttributes(attrs...))
	span.AddEvent(name, trace.WithAttributes(attrs...))
	if status != "" {
		span.SetStatus(codes.Error, status)
	}
	span.End()
	var r otellog.Record
	r.SetBody(body)
	if status != "" {
		r.SetErr(errors.New(status))
	}
	r.AddAttributes(attrs...)
	sdklog.NewLoggerProvider(sdklog.WithProcessor(logs)).Logger("test").Emit(ctx, r)
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	return Exported{Metrics: rm, Spans: spans.Ended(), Logs: logs.Records()}
}

func TestAnAllowedExportHasNoProblems(t *testing.T) {
	w := Walk(export(t, "check", "", attribute.StringValue("checked"), keyKind.String("parse"), keyTags.StringSlice([]string{"a", "b"})), allow)
	if w.Points != 3 || w.Spans != 1 || w.Events != 1 || w.Logs != 1 {
		t.Errorf("walked %d points, %d spans, %d events and %d logs, want 3, 1, 1 and 1", w.Points, w.Spans, w.Events, w.Logs)
	}
	if len(w.Problems) != 0 {
		t.Errorf("problems %q, want none", w.Problems)
	}
}

// TestTheWalkFindsSecretText puts the secret in every place an app could: a key of its own, an
// allowed key's value, an allowed slice's item, a span name, an event name, a status description,
// a log body and a log's error, which the SDK turns into exception attributes. It wants each found on each of the three metric points, the span, the event and
// the log record.
func TestTheWalkFindsSecretText(t *testing.T) {
	w := Walk(export(t, secret, errors.New("no file "+secret).Error(), attribute.StringValue("opened "+secret),
		attribute.String("app.uri", "file:///"+secret),
		keyKind.String(secret),
		keyTags.StringSlice([]string{"ok", secret})), allow)
	want := []string{
		`metric test.requests: key "app.uri"`,
		`metric test.requests: app.uri holds "file:///VDD_3V3"`,
		`metric test.seconds: app.kind holds "VDD_3V3"`,
		`metric test.held: app.tags holds "VDD_3V3"`,
		`span: name "VDD_3V3"`,
		`span: key "app.uri"`,
		`span VDD_3V3 status: name "no file VDD_3V3"`,
		`span VDD_3V3 event: name "VDD_3V3"`,
		`span VDD_3V3 event: app.tags holds "VDD_3V3"`,
		`log: key "app.uri"`,
		`log: app.kind holds "VDD_3V3"`,
		`log body holds "opened VDD_3V3"`,
		`log: exception.message holds "no file VDD_3V3"`,
	}
	for _, p := range want {
		if !slices.Contains(w.Problems, p) {
			t.Errorf("the walk missed %s", p)
		}
	}
	// Each of 6 places carries 4 problems (the key, its value, the kind, the slice), plus the
	// span's name, the event's name, the status and the log body. The log's error becomes
	// exception.message and exception.type, which add two keys and the message.
	if len(w.Problems) != 6*4+4+3 {
		t.Errorf("found %d problems, want %d: %q", len(w.Problems), 6*4+4+3, w.Problems)
	}
}

// TestTheWalkReadsIntoAMapBody wants a secret found as a map key and as a value nested in a slice,
// as a structured log body could carry them.
func TestTheWalkReadsIntoAMapBody(t *testing.T) {
	body := attribute.MapValue(
		attribute.String(secret, "x"),
		attribute.Slice("files", attribute.StringValue("ok"), attribute.StringValue("/"+secret)),
	)
	w := Walk(export(t, "check", "", body), allow)
	if len(w.Problems) != 2 || !slices.Contains(w.Problems, `log body holds "VDD_3V3"`) || !slices.Contains(w.Problems, `log body holds "/VDD_3V3"`) {
		t.Errorf("problems %q, want the map key and the nested value", w.Problems)
	}
}

func TestTheWalkRefusesADataTypeItCannotRead(t *testing.T) {
	rm := metricdata.ResourceMetrics{ScopeMetrics: []metricdata.ScopeMetrics{{
		Metrics: []metricdata.Metrics{{Name: "odd", Data: metricdata.Summary{}}},
	}}}
	w := Walk(Exported{Metrics: rm}, allow)
	if len(w.Problems) != 1 || !strings.Contains(w.Problems[0], "odd") {
		t.Errorf("problems %q, want one naming the metric odd", w.Problems)
	}
}
