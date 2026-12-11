package telemetry

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/protobuf/proto"
)

// started runs Start with out, and shuts the providers down when the test ends.
func started(t *testing.T, app string, out Outlets) *Providers {
	t.Helper()
	p, err := Start(context.Background(), app, "v1.2.3", out)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Shutdown(context.Background()) })
	return p
}

// TestATapRelaysIntoACollector serves an app's tap on a listener of its own, relays it into a fake
// OTLP receiver, and wants the app's metric and span there under the app's service name.
func TestATapRelaysIntoACollector(t *testing.T) {
	tap := NewTap()
	p := started(t, "demo", Outlets{Tap: tap, TapInterval: time.Hour})
	srv := httptest.NewServer(tap.Handler(context.Background()))
	defer srv.Close()
	col := newCollector(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	connected := make(chan struct{}, 1)
	go func() { _ = Relay(ctx, srv.URL, col.URL, nil, func() { connected <- struct{}{} }, nil) }()
	<-connected
	for !tap.Connected() {
		time.Sleep(time.Millisecond)
	}
	feed(t, p.Meter, p.Tracer)

	var sawMetric, sawSpan bool
	for !sawMetric || !sawSpan {
		got := col.next(t)
		m, s, svc := decode(t, got.kind, got.body)
		sawMetric = sawMetric || m["test.requests"]
		sawSpan = sawSpan || s["test.span"]
		if !svc["demo"] || len(svc) != 1 {
			t.Errorf("a %q body names services %v, want demo", got.kind, svc)
		}
	}
}

// TestPushSendsWhereTheStandardVariablesSay points OTEL_EXPORTER_OTLP_ENDPOINT at a fake receiver
// and wants both bodies there.
func TestPushSendsWhereTheStandardVariablesSay(t *testing.T) {
	col := newCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", col.URL)
	p := started(t, "demo", Outlets{Push: true})
	feed(t, p.Meter, p.Tracer)
	kinds := map[byte]bool{}
	for len(kinds) < 2 {
		kinds[col.next(t).kind] = true
	}
}

// TestTheEnvironmentNamesTheService wants OTEL_SERVICE_NAME to win over the app's name, and
// OTEL_RESOURCE_ATTRIBUTES to add to the resource, even beside a pair that doesn't parse.
func TestTheEnvironmentNamesTheService(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "demo-canary")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "k8s.pod.name=demo-0,broken")
	tap := NewTap()
	p := started(t, "demo", Outlets{Tap: tap, TapInterval: time.Hour})
	r := openTap(t, tap)
	feed(t, p.Meter, p.Tracer)
	for {
		kind, body, err := ReadFrame(r)
		if err != nil {
			t.Fatal(err)
		}
		if kind != FrameMetrics {
			continue
		}
		m := &colmetrics.ExportMetricsServiceRequest{}
		if err := proto.Unmarshal(body, m); err != nil {
			t.Fatal(err)
		}
		attrs := map[string]string{}
		for _, a := range m.GetResourceMetrics()[0].GetResource().GetAttributes() {
			attrs[a.GetKey()] = a.GetValue().GetStringValue()
		}
		if attrs["service.name"] != "demo-canary" || attrs["service.version"] != "v1.2.3" || attrs["k8s.pod.name"] != "demo-0" {
			t.Errorf("the resource is %v, want service.name demo-canary, version v1.2.3 and k8s.pod.name demo-0", attrs)
		}
		return
	}
}

// TestNoOutletsStillGivesProviders wants Start with no outlet to hand back providers an app can use.
func TestNoOutletsStillGivesProviders(t *testing.T) {
	p := started(t, "demo", Outlets{})
	feed(t, p.Meter, p.Tracer)
}
