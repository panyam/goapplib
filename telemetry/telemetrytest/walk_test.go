package telemetrytest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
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

// export records a counter, a histogram, a gauge and one span with an event, each with attrs, and
// names the span and event name.
func export(t *testing.T, name string, status string, attrs ...attribute.KeyValue) (metricdata.ResourceMetrics, []sdktrace.ReadOnlySpan) {
	t.Helper()
	ctx := context.Background()
	reader := sdkmetric.NewManualReader()
	recorder := tracetest.NewSpanRecorder()
	m := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")
	at := metric.WithAttributes(attrs...)
	c, _ := m.Int64Counter("test.requests")
	c.Add(ctx, 1, at)
	h, _ := m.Float64Histogram("test.seconds")
	h.Record(ctx, 0.5, at)
	g, _ := m.Int64Gauge("test.held")
	g.Record(ctx, 7, at)
	_, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).Tracer("test").Start(ctx, name, trace.WithAttributes(attrs...))
	span.AddEvent(name, trace.WithAttributes(attrs...))
	if status != "" {
		span.SetStatus(codes.Error, status)
	}
	span.End()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	return rm, recorder.Ended()
}

func TestAnAllowedExportHasNoProblems(t *testing.T) {
	rm, spans := export(t, "check", "", keyKind.String("parse"), keyTags.StringSlice([]string{"a", "b"}))
	w := Walk(rm, spans, allow)
	if w.Points != 3 || w.Spans != 1 || w.Events != 1 {
		t.Errorf("walked %d points, %d spans and %d events, want 3, 1 and 1", w.Points, w.Spans, w.Events)
	}
	if len(w.Problems) != 0 {
		t.Errorf("problems %q, want none", w.Problems)
	}
}

// TestTheWalkFindsSecretText puts the secret in every place an app could: a key of its own, an
// allowed key's value, an allowed slice's item, a span name, an event name and a status description. It
// wants each found on each of the three metric points, the span and the event.
func TestTheWalkFindsSecretText(t *testing.T) {
	rm, spans := export(t, secret, errors.New("no file "+secret).Error(),
		attribute.String("app.uri", "file:///"+secret),
		keyKind.String(secret),
		keyTags.StringSlice([]string{"ok", secret}))
	w := Walk(rm, spans, allow)
	want := []string{
		`metric test.requests: key "app.uri"`,
		`metric test.requests: app.uri = "file:///VDD_3V3"`,
		`metric test.seconds: app.kind = "VDD_3V3"`,
		`metric test.held: app.tags holds "VDD_3V3"`,
		`span: name "VDD_3V3"`,
		`span: key "app.uri"`,
		`span VDD_3V3 status: name "no file VDD_3V3"`,
		`span VDD_3V3 event: name "VDD_3V3"`,
		`span VDD_3V3 event: app.tags holds "VDD_3V3"`,
	}
	for _, p := range want {
		if !slices.Contains(w.Problems, p) {
			t.Errorf("the walk missed %s", p)
		}
	}
	// Each of 5 places carries 4 problems (the key, its value, the kind, the slice), plus the
	// span's name, the event's name and the status.
	if len(w.Problems) != 5*4+3 {
		t.Errorf("found %d problems, want %d: %q", len(w.Problems), 5*4+3, w.Problems)
	}
}

func TestTheWalkRefusesADataTypeItCannotRead(t *testing.T) {
	rm := metricdata.ResourceMetrics{ScopeMetrics: []metricdata.ScopeMetrics{{
		Metrics: []metricdata.Metrics{{Name: "odd", Data: metricdata.Summary{}}},
	}}}
	w := Walk(rm, nil, allow)
	if len(w.Problems) != 1 || !strings.Contains(w.Problems[0], "odd") {
		t.Errorf("problems %q, want one naming the metric odd", w.Problems)
	}
}
