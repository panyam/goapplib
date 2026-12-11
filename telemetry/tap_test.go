package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// tapped returns providers whose only outlet is tap, so a test can flush them.
func tapped(t *testing.T, tap *Tap) (*sdkmetric.MeterProvider, *sdktrace.TracerProvider) {
	t.Helper()
	reader, spans, err := tap.outlets(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()); _ = mp.Shutdown(context.Background()) })
	return mp, tp
}

// feed adds one to the counter test.requests, ends one span test.span, and flushes both
// providers.
func feed(t *testing.T, mp *sdkmetric.MeterProvider, tp *sdktrace.TracerProvider) {
	t.Helper()
	ctx := context.Background()
	c, err := mp.Meter("test").Int64Counter("test.requests")
	if err != nil {
		t.Fatal(err)
	}
	c.Add(ctx, 1)
	_, span := tp.Tracer("test").Start(ctx, "test.span")
	span.End()
	if err := tp.ForceFlush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mp.ForceFlush(ctx); err != nil {
		t.Fatal(err)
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

// names reads frames until it has seen a metric named metric and a span named span, and fails
// the test on a read error. It returns the service.name each frame's resource carried.
func names(t *testing.T, r *bufio.Reader, metric, span string) (services map[string]bool) {
	t.Helper()
	services = map[string]bool{}
	var sawMetric, sawSpan bool
	for !sawMetric || !sawSpan {
		kind, body, err := ReadFrame(r)
		if err != nil {
			t.Fatalf("reading the tap: %v", err)
		}
		m, s, svc := decode(t, kind, body)
		sawMetric = sawMetric || m[metric]
		sawSpan = sawSpan || s[span]
		for k := range svc {
			services[k] = true
		}
	}
	return services
}

// decode reads an OTLP body of a frame's kind, and returns the metric names, span names and
// service.name values in it.
func decode(t *testing.T, kind byte, body []byte) (metrics, spans, services map[string]bool) {
	t.Helper()
	metrics, spans, services = map[string]bool{}, map[string]bool{}, map[string]bool{}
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
	}
	return metrics, spans, services
}

// TestATappedAppStreamsItsMetricsAndSpans connects a client to the tap and wants a metrics frame
// and a traces frame, each decoding as the OTLP body a collector would get.
func TestATappedAppStreamsItsMetricsAndSpans(t *testing.T) {
	tap := NewTap()
	mp, tp := tapped(t, tap)
	r := openTap(t, tap)
	feed(t, mp, tp)
	names(t, r, "test.requests", "test.span")
}

// TestAnUntappedAppEncodesNothing holds a tap with no client to encoding no metric export and no
// span batch. The control connects a client and wants both bodies encoded.
func TestAnUntappedAppEncodesNothing(t *testing.T) {
	tap := NewTap()
	mp, tp := tapped(t, tap)
	feed(t, mp, tp)
	if n := tap.posts.Load(); n != 0 {
		t.Fatalf("with no client the tap's exporters posted %d bodies, want 0", n)
	}
	openTap(t, tap)
	feed(t, mp, tp)
	if n := tap.posts.Load(); n < 2 {
		t.Errorf("control: with a client the exporters posted %d bodies, want a metrics one and a traces one", n)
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
