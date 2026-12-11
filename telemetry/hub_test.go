package telemetry

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// hubbed serves a Hub over tap that forwards to up, and runs it until the test ends.
func hubbed(t *testing.T, tap *Tap, up Upstream) (*Hub, *httptest.Server) {
	t.Helper()
	h := NewHub(tap, up)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return h, srv
}

// TestOneTapShowsEveryPod pushes from two senders, each with its own service name, to one hub. It
// wants one tap client to see both senders' metrics, spans and logs, and the upstream to get them
// too.
func TestOneTapShowsEveryPod(t *testing.T) {
	tap := NewTap()
	up := newCollector(t)
	_, hub := hubbed(t, tap, Upstream{URL: up.URL + "/", Header: http.Header{"Dd-Api-Key": {"k"}}})
	r := openTap(t, tap)

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", hub.URL)
	var pods []*Providers
	for _, name := range []string{"demo-0", "demo-1"} {
		t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "k8s.pod.name="+name)
		t.Setenv("OTEL_SERVICE_NAME", name)
		pods = append(pods, started(t, "demo", Outlets{Push: true}))
	}
	for _, p := range pods {
		feed(t, p)
	}

	// seen[service] holds each frame kind whose body named the service and carried what feed sent.
	tapped := map[string]map[byte]bool{}
	for !both(tapped) {
		kind, body, err := ReadFrame(r)
		if err != nil {
			t.Fatal(err)
		}
		note(t, tapped, kind, body)
	}
	upstream := map[string]map[byte]bool{}
	for !both(upstream) {
		p := up.next(t)
		if p.header.Get("Dd-Api-Key") != "k" {
			t.Errorf("the upstream got headers %v, want Dd-Api-Key", p.header)
		}
		note(t, upstream, p.kind, p.body)
	}
}

// note records which services a body of kind named, with what feed sent in it.
func note(t *testing.T, seen map[string]map[byte]bool, kind byte, body []byte) {
	t.Helper()
	d := decode(t, kind, body)
	for name := range d.services {
		if seen[name] == nil {
			seen[name] = map[byte]bool{}
		}
		seen[name][FrameMetrics] = seen[name][FrameMetrics] || d.metrics["test.requests"]
		seen[name][FrameTraces] = seen[name][FrameTraces] || d.spans["test.span"]
		seen[name][FrameLogs] = seen[name][FrameLogs] || d.logs["test.log"]
	}
}

func both(seen map[string]map[byte]bool) bool {
	for _, name := range []string{"demo-0", "demo-1"} {
		if !seen[name][FrameMetrics] || !seen[name][FrameTraces] || !seen[name][FrameLogs] {
			return false
		}
	}
	return true
}

// TestAGzippedPushReachesTheTapUnzipped wants the tap's frame to be plain OTLP protobuf, and the
// upstream to get the gzipped bytes with their encoding, as the pod sent them.
func TestAGzippedPushReachesTheTapUnzipped(t *testing.T) {
	tap := NewTap()
	up := newCollector(t)
	_, hub := hubbed(t, tap, Upstream{URL: up.URL})
	r := openTap(t, tap)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", hub.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_COMPRESSION", "gzip")
	p := started(t, "demo", Outlets{Push: true})
	feed(t, p)
	fed(t, r)
	got := up.next(t)
	if got.encoding != "gzip" {
		t.Fatalf("the upstream got encoding %q, want gzip", got.encoding)
	}
	z, err := gzip.NewReader(bytes.NewReader(got.body))
	if err != nil {
		t.Fatalf("the upstream's body isn't gzip: %v", err)
	}
	plain, _ := io.ReadAll(z)
	if len(plain) == 0 {
		t.Error("the upstream's body unzips to nothing")
	}
}

func TestTheHubRefusesWhatItCannotPassOn(t *testing.T) {
	tap := NewTap()
	_, hub := hubbed(t, tap, Upstream{})
	for _, c := range []struct {
		method, path, ctype, encoding string
		want                          int
	}{
		{"POST", "/v1/metrics", "application/json", "", http.StatusUnsupportedMediaType},
		{"POST", "/v1/traces", "application/x-protobuf", "br", http.StatusUnsupportedMediaType},
		{"POST", "/v1/traces", "application/x-protobuf", "gzip", http.StatusBadRequest},
		{"GET", "/v1/metrics", "", "", http.StatusMethodNotAllowed},
		{"POST", "/v1/profiles", "application/x-protobuf", "", http.StatusNotFound},
		{"POST", "/x/v1/logs", "application/x-protobuf", "", http.StatusNotFound},
		{"POST", "/v1/logs", "application/x-protobuf", "", http.StatusOK},
		{"POST", "/v1/metrics", "application/x-protobuf", "", http.StatusOK},
	} {
		req, _ := http.NewRequest(c.method, hub.URL+c.path, bytes.NewReader([]byte("not gzip")))
		req.Header.Set("Content-Type", c.ctype)
		if c.encoding != "" {
			req.Header.Set("Content-Encoding", c.encoding)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s %s %s %s got %d, want %d", c.method, c.path, c.ctype, c.encoding, resp.StatusCode, c.want)
		}
	}
}

// TestADownUpstreamLosesBodiesNotPods points the hub at an upstream that refuses everything, and
// wants the pod's push answered 200 and the loss counted.
func TestADownUpstreamLosesBodiesNotPods(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusServiceUnavailable)
	}))
	defer down.Close()
	h, hub := hubbed(t, NewTap(), Upstream{URL: down.URL})
	resp, err := http.Post(hub.URL+"/v1/metrics", "application/x-protobuf", bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("the push got %s, want 200", resp.Status)
	}
	for deadline := time.Now().Add(5 * time.Second); h.UpstreamDropped() != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("UpstreamDropped is %d, want 1", h.UpstreamDropped())
		}
	}
	if h.Forwarded() != 0 {
		t.Errorf("Forwarded is %d, want 0", h.Forwarded())
	}
}
