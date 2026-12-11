package telemetry_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/panyam/goapplib/telemetry"
	"github.com/panyam/goapplib/telemetry/telemetrytest"
)

// secret is text an app must never export.
const secret = "VDD_3V3"

var allow = telemetry.Allow{
	Keys:  []attribute.Key{"kind", "count", "tags", "req", "exception.message"},
	Value: func(v string) bool { return !strings.Contains(v, secret) },
}

// filtered returns a FilterSlog logger, the buffer its local JSON handler writes, and the recorder
// holding what reached OpenTelemetry.
func filtered(t *testing.T, opts telemetry.FilterOptions) (*slog.Logger, *bytes.Buffer, *telemetrytest.LogRecorder) {
	t.Helper()
	var local bytes.Buffer
	rec := &telemetrytest.LogRecorder{}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(rec))
	t.Cleanup(func() { _ = lp.Shutdown(context.Background()) })
	h := telemetry.FilterSlog(slog.NewJSONHandler(&local, nil), lp, "test", allow, opts)
	return slog.New(h), &local, rec
}

// exported returns each record's body and its attributes by key.
func exported(rec *telemetrytest.LogRecorder) (bodies []string, attrs []map[string]attribute.Value) {
	for _, r := range rec.Records() {
		bodies = append(bodies, r.Body().Emit())
		m := map[string]attribute.Value{}
		r.WalkAttributes(func(kv attribute.KeyValue) bool {
			m[string(kv.Key)] = kv.Value
			return true
		})
		attrs = append(attrs, m)
	}
	return bodies, attrs
}

// TestFilterSlogExportsOnlyWhatTheAllowlistPasses is #348's acceptance test. Records carry listed
// and unlisted keys and free text in every place slog allows. Walk must find no problem in what
// reached OpenTelemetry, and the local handler must have every field.
func TestFilterSlogExportsOnlyWhatTheAllowlistPasses(t *testing.T) {
	log, local, rec := filtered(t, telemetry.FilterOptions{Placeholder: "redacted"})
	log.Info("opened /boards/"+secret+".kicad_pcb",
		"path", "/boards/"+secret, "kind", "parse", "count", 3,
		"tags", []string{"ok", secret}, slog.Group("req", "id", "r1"),
		"err", errors.New("no file "+secret))
	log.Warn("saved", "kind", "parse", "err", errors.New("disk full"))

	w := telemetrytest.Walk(telemetrytest.Exported{Logs: rec.Records()}, allow)
	if w.Logs != 2 || len(w.Problems) != 0 {
		t.Fatalf("walked %d logs with problems %q, want 2 and none", w.Logs, w.Problems)
	}
	bodies, attrs := exported(rec)
	if bodies[0] != "redacted" || bodies[1] != "saved" {
		t.Errorf("bodies %q, want redacted and saved", bodies)
	}
	first := attrs[0]
	for _, k := range []string{"kind", "count", "req"} {
		if _, ok := first[k]; !ok {
			t.Errorf("the first record lost %s, which the allowlist passes: %v", k, first)
		}
	}
	for _, k := range []string{"path", "tags", "exception.message", "exception.type"} {
		if _, ok := first[k]; ok {
			t.Errorf("the first record kept %s: %v", k, first)
		}
	}
	if v := attrs[1]["exception.message"]; v.AsString() != "disk full" {
		t.Errorf("the second record's exception.message is %q, want disk full", v.Emit())
	}
	if _, ok := attrs[1]["exception.type"]; ok {
		t.Error("the second record kept exception.type")
	}
	for _, want := range []string{`"msg":"opened /boards/VDD_3V3.kicad_pcb"`, `"path":"/boards/VDD_3V3"`, `"tags":["ok","VDD_3V3"]`, `"err":"no file VDD_3V3"`, `"req":{"id":"r1"}`} {
		if !strings.Contains(local.String(), want) {
			t.Errorf("the local log lacks %s: %s", want, local.String())
		}
	}
}

func TestFilterSlogDropsARefusedMessageWithNoPlaceholder(t *testing.T) {
	log, local, rec := filtered(t, telemetry.FilterOptions{})
	log.Info("opened " + secret)
	log.Info("saved")
	if bodies, _ := exported(rec); len(bodies) != 1 || bodies[0] != "saved" {
		t.Errorf("OpenTelemetry got %q, want saved alone", bodies)
	}
	if !strings.Contains(local.String(), "opened "+secret) {
		t.Errorf("the local log lacks the dropped record: %s", local.String())
	}
}

// TestFilterSlogFiltersWithAttrsAndGroups wants attributes bound with WithAttrs filtered like a
// record's own, and a group exported only when its outermost name is listed.
func TestFilterSlogFiltersWithAttrsAndGroups(t *testing.T) {
	log, local, rec := filtered(t, telemetry.FilterOptions{Placeholder: "redacted"})
	log.With("path", secret, "kind", "parse").WithGroup("req").Info("ok", "id", "r1")
	log.WithGroup("secrets").Info("ok", "file", "a")
	log.WithGroup("req").Info("ok", "file", secret)
	_, attrs := exported(rec)
	if len(attrs) != 3 {
		t.Fatalf("got %d records, want 3", len(attrs))
	}
	if _, ok := attrs[0]["path"]; ok || attrs[0]["kind"].AsString() != "parse" || attrs[0]["req"].Type() != attribute.MAP {
		t.Errorf("the first record has %v, want kind and req and no path", attrs[0])
	}
	if len(attrs[1]) != 0 {
		t.Errorf("an unlisted group got through: %v", attrs[1])
	}
	if _, ok := attrs[2]["req"]; ok {
		t.Errorf("a listed group holding the secret got through: %v", attrs[2])
	}
	if !strings.Contains(local.String(), `"secrets":{"file":"a"}`) {
		t.Errorf("the local log lacks the unlisted group: %s", local.String())
	}
}

type secretValuer struct{}

func (secretValuer) LogValue() slog.Value { return slog.StringValue("/boards/" + secret) }

func TestFilterSlogResolvesLogValuers(t *testing.T) {
	log, _, rec := filtered(t, telemetry.FilterOptions{Placeholder: "redacted"})
	log.Info("ok", "kind", secretValuer{})
	if _, attrs := exported(rec); len(attrs) != 1 || len(attrs[0]) != 0 {
		t.Errorf("a LogValuer resolving to the secret got through: %v", attrs)
	}
}

func TestFilterSlogKeepsTheSpan(t *testing.T) {
	log, _, rec := filtered(t, telemetry.FilterOptions{})
	ctx, span := sdktrace.NewTracerProvider().Tracer("test").Start(context.Background(), "op")
	log.InfoContext(ctx, "saved")
	span.End()
	r := rec.Records()
	if len(r) != 1 || r[0].TraceID() != span.SpanContext().TraceID() {
		t.Errorf("the record lost its span's trace id")
	}
}

func TestFilterSlogWithNoLocalHandler(t *testing.T) {
	rec := &telemetrytest.LogRecorder{}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(rec))
	slog.New(telemetry.FilterSlog(nil, lp, "test", allow, telemetry.FilterOptions{})).Info("saved", "kind", "parse")
	if len(rec.Records()) != 1 {
		t.Errorf("got %d records, want 1", len(rec.Records()))
	}
}
