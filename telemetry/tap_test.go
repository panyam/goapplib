package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// tapped returns providers whose only outlet is tap, so a test can flush them.
func tapped(t *testing.T, tap *Tap) *Providers {
	t.Helper()
	o, err := tap.outlets(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p := &Providers{
		Meter:  sdkmetric.NewMeterProvider(sdkmetric.WithReader(o.metrics)),
		Tracer: sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(o.spans)),
		Logger: sdklog.NewLoggerProvider(sdklog.WithProcessor(o.logs)),
	}
	t.Cleanup(func() { _ = p.Shutdown(context.Background()) })
	return p
}

// feed adds one to the counter test.requests, ends one span test.span with the log line
// "test.log" inside it, and flushes every provider.
func feed(t *testing.T, p *Providers) {
	t.Helper()
	ctx := context.Background()
	c, err := p.Meter.Meter("test").Int64Counter("test.requests")
	if err != nil {
		t.Fatal(err)
	}
	c.Add(ctx, 1)
	ctx, span := p.Tracer.Tracer("test").Start(ctx, "test.span")
	slog.New(p.Slog("test")).InfoContext(ctx, "test.log", "kind", "parse")
	span.End()
	for _, flush := range []func(context.Context) error{p.Tracer.ForceFlush, p.Logger.ForceFlush, p.Meter.ForceFlush} {
		if err := flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// openTap opens the tap's stream from a client, and waits until the tap counts it.
func openTap(t *testing.T, tap *Tap) *bufio.Reader {
	t.Helper()
	srv := httptest.NewServer(tap.Handler(context.Background()))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + TapPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != TapContentType {
		t.Fatalf("the tap answered %s, %q", resp.Status, resp.Header.Get("Content-Type"))
	}
	for deadline := time.Now().Add(5 * time.Second); !tap.Connected(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the tap never counted the client")
		}
	}
	return bufio.NewReader(resp.Body)
}

// fed reads frames until it has seen everything feed sends: the metric, the span, and the log
// line. It fails the test on a read error, and on a log line without the span's trace id.
func fed(t *testing.T, r *bufio.Reader) {
	t.Helper()
	var got decoded
	for !got.all() {
		kind, body, err := ReadFrame(r)
		if err != nil {
			t.Fatalf("reading the tap: %v", err)
		}
		got.add(decode(t, kind, body))
	}
}

// decoded is what OTLP bodies held: metric names, span names, log bodies, and service.name
// values.
type decoded struct {
	metrics, spans, logs, services map[string]bool
	// logInSpan is set once a log body test.log carried a trace id.
	logInSpan bool
}

func (d *decoded) add(o decoded) {
	for _, pair := range [][2]*map[string]bool{{&d.metrics, &o.metrics}, {&d.spans, &o.spans}, {&d.logs, &o.logs}, {&d.services, &o.services}} {
		if *pair[0] == nil {
			*pair[0] = map[string]bool{}
		}
		for k := range *pair[1] {
			(*pair[0])[k] = true
		}
	}
	d.logInSpan = d.logInSpan || o.logInSpan
}

func (d decoded) all() bool {
	return d.metrics["test.requests"] && d.spans["test.span"] && d.logs["test.log"] && d.logInSpan
}

// decode reads an OTLP body of a frame's kind.
func decode(t *testing.T, kind byte, body []byte) decoded {
	t.Helper()
	metrics, spans, logs, services := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	var logInSpan bool
	switch kind {
	case FrameMetrics:
		m := &colmetrics.ExportMetricsServiceRequest{}
		if err := proto.Unmarshal(body, m); err != nil {
			t.Fatal(err)
		}
		for _, rm := range m.GetResourceMetrics() {
			for _, a := range rm.GetResource().GetAttributes() {
				if a.GetKey() == "service.name" {
					services[a.GetValue().GetStringValue()] = true
				}
			}
			for _, sm := range rm.GetScopeMetrics() {
				for _, x := range sm.GetMetrics() {
					metrics[x.GetName()] = true
				}
			}
		}
	case FrameTraces:
		m := &coltrace.ExportTraceServiceRequest{}
		if err := proto.Unmarshal(body, m); err != nil {
			t.Fatal(err)
		}
		for _, rs := range m.GetResourceSpans() {
			for _, a := range rs.GetResource().GetAttributes() {
				if a.GetKey() == "service.name" {
					services[a.GetValue().GetStringValue()] = true
				}
			}
			for _, ss := range rs.GetScopeSpans() {
				for _, s := range ss.GetSpans() {
					spans[s.GetName()] = true
				}
			}
		}
	case FrameLogs:
		m := &collogs.ExportLogsServiceRequest{}
		if err := proto.Unmarshal(body, m); err != nil {
			t.Fatal(err)
		}
		for _, rl := range m.GetResourceLogs() {
			for _, a := range rl.GetResource().GetAttributes() {
				if a.GetKey() == "service.name" {
					services[a.GetValue().GetStringValue()] = true
				}
			}
			for _, sl := range rl.GetScopeLogs() {
				for _, l := range sl.GetLogRecords() {
					b := l.GetBody().GetStringValue()
					logs[b] = true
					logInSpan = logInSpan || (b == "test.log" && len(l.GetTraceId()) == 16)
				}
			}
		}
	}
	return decoded{metrics, spans, logs, services, logInSpan}
}

// TestATappedAppStreamsItsMetricsSpansAndLogs connects a client to the tap and wants a metrics,
// a traces and a logs frame, each decoding as the OTLP body a collector would get.
func TestATappedAppStreamsItsMetricsSpansAndLogs(t *testing.T) {
	tap := NewTap()
	p := tapped(t, tap)
	r := openTap(t, tap)
	feed(t, p)
	fed(t, r)
}

// TestAnUntappedAppEncodesNothing holds a tap with no client to encoding no metric export, span
// batch or log batch, and to a logger that reports itself disabled. The control connects a client
// and wants all three bodies encoded.
func TestAnUntappedAppEncodesNothing(t *testing.T) {
	tap := NewTap()
	p := tapped(t, tap)
	feed(t, p)
	if n := tap.posts.Load(); n != 0 {
		t.Fatalf("with no client the tap's exporters posted %d bodies, want 0", n)
	}
	if slog.New(p.Slog("test")).Enabled(context.Background(), slog.LevelError) {
		t.Error("with no client a logger reports itself enabled")
	}
	openTap(t, tap)
	feed(t, p)
	if n := tap.posts.Load(); n < 3 {
		t.Errorf("control: with a client the exporters posted %d bodies, want a metrics, a traces and a logs one", n)
	}
}

func TestASlowClientLosesFrames(t *testing.T) {
	tap := NewTap()
	c := make(chan frame, tapQueue)
	tap.clients[c] = true
	for range tapQueue + 6 {
		tap.send(FrameMetrics, []byte("x"))
	}
	if len(c) != tapQueue || tap.Dropped() != 6 {
		t.Errorf("queued %d and dropped %d, want %d and 6", len(c), tap.Dropped(), tapQueue)
	}
}

func TestAQuietTapSendsKeepalives(t *testing.T) {
	was := keepaliveEvery
	keepaliveEvery = 10 * time.Millisecond
	defer func() { keepaliveEvery = was }()
	r := openTap(t, NewTap())
	kind, body, err := ReadFrame(r)
	if err != nil || kind != FrameKeepalive || len(body) != 0 {
		t.Errorf("first frame %q of %d bytes (%v), want an empty keepalive", kind, len(body), err)
	}
}

func TestTheTapRefusesAPost(t *testing.T) {
	srv := httptest.NewServer(NewTap().Handler(context.Background()))
	defer srv.Close()
	resp, err := http.Post(srv.URL+TapPath, "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("a POST got %s, want 405", resp.Status)
	}
}

func TestFramesRoundTrip(t *testing.T) {
	var b bytes.Buffer
	if err := WriteFrame(&b, FrameTraces, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	kind, body, err := ReadFrame(bufio.NewReader(&b))
	if err != nil || kind != FrameTraces || string(body) != "abc" {
		t.Errorf("read %q %q %v, want t abc", kind, body, err)
	}
	if err := WriteFrame(&b, FrameMetrics, make([]byte, maxFrame+1)); err == nil {
		t.Error("a frame over the limit was written")
	}
	b.Reset()
	b.Write([]byte{FrameMetrics, 0xff, 0xff, 0xff, 0xff})
	if _, _, err := ReadFrame(bufio.NewReader(&b)); err == nil {
		t.Error("a 4 GiB frame read without an error")
	}
}
