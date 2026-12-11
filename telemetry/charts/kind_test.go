package charts

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"github.com/panyam/goapplib/telemetry"
)

// TestTheHubChartInKind installs the telemetry-hub chart in a kind cluster, inside a stub app whose
// two sender pods push to the hub. It port-forwards the hub's Service, relays the tap into a fake
// OTLP receiver, and wants both pods' metrics, spans and logs there, each named by its pod (#345).
//
// It needs docker, kind, kubectl and helm, takes a few minutes, and runs only with
// TELEMETRY_KIND=1, as make exercise-hub-kind sets. It makes its own cluster and deletes it.
func TestTheHubChartInKind(t *testing.T) {
	if os.Getenv("TELEMETRY_KIND") != "1" {
		t.Skip("set TELEMETRY_KIND=1, or run make exercise-hub-kind")
	}
	for _, tool := range []string{"docker", "kind", "kubectl", "helm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s isn't on PATH", tool)
		}
	}
	module, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	cluster := fmt.Sprintf("goapplib-hub-%d", os.Getpid())
	kctx := "kind-" + cluster

	run(t, module, "docker", "build", "-q", "-f", "cmd/otelhub/Dockerfile", "-t", "goapplib-otelhub:kindtest", ".")
	run(t, module, "docker", "build", "-q", "-f", "charts/kindtest/sender/Dockerfile", "-t", "goapplib-kindtest-sender:kindtest", ".")
	run(t, module, "kind", "create", "cluster", "--name", cluster, "--wait", "2m")
	t.Cleanup(func() { _ = exec.Command("kind", "delete", "cluster", "--name", cluster).Run() })
	run(t, module, "kind", "load", "docker-image", "--name", cluster, "goapplib-otelhub:kindtest", "goapplib-kindtest-sender:kindtest")

	app := copyChart(t, filepath.Join(module, "charts/kindtest/app"), filepath.Join(module, "charts/telemetry-hub"))
	run(t, app, "helm", "dependency", "build")
	run(t, app, "helm", "install", "shop", ".", "--kube-context", kctx, "--wait", "--timeout", "3m")
	pods := strings.Fields(run(t, app, "kubectl", "--context", kctx, "get", "pods", "-l", "app=shop-sender",
		"-o", "jsonpath={.items[*].metadata.name}"))
	if len(pods) != 2 {
		t.Fatalf("sender pods %q, want 2", pods)
	}

	port := freePort(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	fwd := exec.CommandContext(ctx, "kubectl", "--context", kctx, "port-forward", "svc/shop-telemetry", fmt.Sprintf("%d:9464", port))
	if err := fwd.Start(); err != nil {
		t.Fatal(err)
	}
	waitListening(t, port)

	got := newSeen()
	col := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.add(t, r.URL.Path, body)
	}))
	t.Cleanup(col.Close)
	go func() { _ = telemetry.Relay(ctx, fmt.Sprintf("http://127.0.0.1:%d", port), col.URL, nil, nil, nil) }()

	deadline := time.Now().Add(2 * time.Minute)
	for !got.all(pods) {
		if time.Now().After(deadline) {
			t.Fatalf("after two minutes the tap relayed %v, want metrics, traces and logs from %q", got.snapshot(), pods)
		}
		time.Sleep(time.Second)
	}
}

// run runs a command in dir, fails the test on an error, and returns its stdout.
func run(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

// copyChart copies the stub app chart into a temp directory and points its dependency at hub, so
// helm dependency build writes nothing into the checkout.
func copyChart(t *testing.T, src, hub string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if rel == "Chart.yaml" {
			b = bytes.ReplaceAll(b, []byte("file://../../telemetry-hub"), []byte("file://"+hub))
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitListening(t *testing.T, port int) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("kubectl port-forward never listened on %d", port)
		}
	}
}

// seen records which pods each OTLP path named, from the bodies the fake receiver got.
type seen struct {
	mu   sync.Mutex
	pods map[string]map[string]bool
}

func newSeen() *seen { return &seen{pods: map[string]map[string]bool{}} }

func (s *seen) add(t *testing.T, path string, body []byte) {
	var resources []*resourcepb.Resource
	switch path {
	case "/v1/metrics":
		m := &colmetrics.ExportMetricsServiceRequest{}
		if proto.Unmarshal(body, m) != nil {
			return
		}
		for _, r := range m.GetResourceMetrics() {
			resources = append(resources, r.GetResource())
		}
	case "/v1/traces":
		m := &coltrace.ExportTraceServiceRequest{}
		if proto.Unmarshal(body, m) != nil {
			return
		}
		for _, r := range m.GetResourceSpans() {
			resources = append(resources, r.GetResource())
		}
	case "/v1/logs":
		m := &collogs.ExportLogsServiceRequest{}
		if proto.Unmarshal(body, m) != nil {
			return
		}
		for _, r := range m.GetResourceLogs() {
			resources = append(resources, r.GetResource())
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range resources {
		for _, a := range r.GetAttributes() {
			if a.GetKey() == "k8s.pod.name" {
				if s.pods[path] == nil {
					s.pods[path] = map[string]bool{}
				}
				s.pods[path][a.GetValue().GetStringValue()] = true
			}
		}
	}
}

func (s *seen) all(pods []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, path := range []string{"/v1/metrics", "/v1/traces", "/v1/logs"} {
		for _, p := range pods {
			if !s.pods[path][p] {
				return false
			}
		}
	}
	return true
}

func (s *seen) snapshot() map[string][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]string{}
	for path, ps := range s.pods {
		for p := range ps {
			out[path] = append(out[path], p)
		}
	}
	return out
}
