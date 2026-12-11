package telemetry

import (
	"context"
	"go.opentelemetry.io/otel/attribute"
	"net/http/httptest"
	"os"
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
// OTLP receiver, and wants the app's metric, span and log line there under the app's service name.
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
	feed(t, p)

	var all decoded
	for !all.all() {
		got := col.next(t)
		d := decode(t, got.kind, got.body)
		if !d.services["demo"] || len(d.services) != 1 {
			t.Errorf("a %q body names services %v, want demo", got.kind, d.services)
		}
		all.add(d)
	}
}

// TestPushSendsWhereTheStandardVariablesSay points OTEL_EXPORTER_OTLP_ENDPOINT at a fake receiver
// and wants the metric, the span and the log line there.
func TestPushSendsWhereTheStandardVariablesSay(t *testing.T) {
	col := newCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", col.URL)
	p := started(t, "demo", Outlets{Push: true})
	feed(t, p)
	var all decoded
	for !all.all() {
		got := col.next(t)
		all.add(decode(t, got.kind, got.body))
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
	feed(t, p)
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
	feed(t, p)
}

// resourceOf starts the app with attrs and reads the resource of its first metrics frame.
func resourceOf(t *testing.T, attrs ...attribute.KeyValue) map[string]string {
	t.Helper()
	tap := NewTap()
	p, err := Start(context.Background(), "demo", "v1.2.3", Outlets{Tap: tap, TapInterval: time.Hour}, attrs...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Shutdown(context.Background()) })
	r := openTap(t, tap)
	feed(t, p)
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
		out := map[string]string{}
		for _, a := range m.GetResourceMetrics()[0].GetResource().GetAttributes() {
			out[a.GetKey()] = a.GetValue().GetStringValue()
		}
		return out
	}
}

// Several replicas pushing to one collector each need an instance of their own, and in Kubernetes
// a pod name, without every chart deploying the app setting them (goapplib issue 355). Start names
// both from the host, and the environment still wins.
func TestStartNamesTheInstanceAndPodFromTheHost(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
	t.Setenv("OTEL_SERVICE_INSTANCE_ID", "")
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	if got := resourceOf(t); got["service.instance.id"] != host || got["k8s.pod.name"] != "" {
		t.Errorf("outside a pod the resource is %v; want service.instance.id %q and no k8s.pod.name", got, host)
	}
	t.Setenv("KUBERNETES_SERVICE_HOST", "10.96.0.1")
	if got := resourceOf(t); got["service.instance.id"] != host || got["k8s.pod.name"] != host {
		t.Errorf("in a pod the resource is %v; want service.instance.id and k8s.pod.name %q", got, host)
	}
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.instance.id=x,k8s.pod.name=y")
	if got := resourceOf(t); got["service.instance.id"] != "x" || got["k8s.pod.name"] != "y" {
		t.Errorf("with OTEL_RESOURCE_ATTRIBUTES the resource is %v; want its x and y", got)
	}
}

// An app's own attributes, such as the role a replica runs, go on every export (goapplib issue 355).
func TestStartAddsTheAppsAttributes(t *testing.T) {
	if got := resourceOf(t, attribute.String("app.role", "serve")); got["app.role"] != "serve" || got["service.name"] != "demo" {
		t.Errorf("the resource is %v; want app.role serve beside service.name demo", got)
	}
}
