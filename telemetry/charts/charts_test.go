// Package charts holds the render tests for goapplib's Helm charts. It has no code of its own.
package charts

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// render runs helm template on a stub app chart that includes telemetry-hub's templates, with
// sets, and returns each rendered object, or the error output when helm fails.
func render(t *testing.T, sets ...string) (objs []map[string]any, stderr string) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm isn't on PATH")
	}
	lib, err := filepath.Abs("telemetry-hub")
	if err != nil {
		t.Fatal(err)
	}
	app := t.TempDir()
	write := func(name, body string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(app, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Chart.yaml", "apiVersion: v2\nname: demo\nversion: 0.1.0\ndependencies:\n  - name: telemetry-hub\n    version: 0.0.0\n    repository: file://"+lib+"\n")
	write("templates/hub.yaml", `{{ include "telemetry-hub.deployment" . }}
---
{{ include "telemetry-hub.service" . }}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: endpoint
data:
  OTEL_EXPORTER_OTLP_ENDPOINT: {{ include "telemetry-hub.endpoint" . }}
`)
	helm := func(args ...string) (string, string, error) {
		var out, errb bytes.Buffer
		c := exec.Command("helm", args...)
		c.Dir = app
		c.Stdout, c.Stderr = &out, &errb
		err := c.Run()
		return out.String(), errb.String(), err
	}
	if _, e, err := helm("dependency", "build"); err != nil {
		t.Fatalf("helm dependency build: %v\n%s", err, e)
	}
	args := []string{"template", "shop", "."}
	for _, s := range sets {
		args = append(args, "--set", s)
	}
	out, e, err := helm(args...)
	if err != nil {
		return nil, e
	}
	dec := yaml.NewDecoder(strings.NewReader(out))
	for {
		var o map[string]any
		if err := dec.Decode(&o); err != nil {
			break
		}
		if o != nil {
			objs = append(objs, o)
		}
	}
	return objs, ""
}

func kind(objs []map[string]any, k string) map[string]any {
	for _, o := range objs {
		if o["kind"] == k {
			return o
		}
	}
	return nil
}

// get walks a rendered object by keys, with ints indexing lists.
func get(v any, path ...any) any {
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[p]
		case int:
			l, _ := v.([]any)
			if p >= len(l) {
				return nil
			}
			v = l[p]
		}
	}
	return v
}

func TestTheHubRendersWithAnUpstream(t *testing.T) {
	objs, stderr := render(t,
		"telemetryHub.image.tag=v0.8.27",
		"telemetryHub.upstream=http://datadog-agent:4318",
		"telemetryHub.upstreamHeaders.X-Org=7",
		"telemetryHub.upstreamHeadersSecret.name=dd",
		"telemetryHub.upstreamHeadersSecret.key=headers")
	if stderr != "" {
		t.Fatal(stderr)
	}
	d := kind(objs, "Deployment")
	if d == nil || get(d, "metadata", "name") != "shop-telemetry" || get(d, "spec", "replicas") != 1 {
		t.Fatalf("the Deployment is %v, want shop-telemetry with one replica", d)
	}
	c := get(d, "spec", "template", "spec", "containers", 0)
	if img := get(c, "image"); img != "ghcr.io/panyam/goapplib-otelhub:v0.8.27" {
		t.Errorf("image %v", img)
	}
	args := get(c, "args").([]any)
	want := []any{"--listen=:4318", "--tap=:9464", "--upstream=http://datadog-agent:4318", "--upstream-header=X-Org=7"}
	if len(args) != len(want) {
		t.Fatalf("args %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("args[%d] = %v, want %v", i, args[i], want[i])
		}
	}
	if get(c, "env", 0, "name") != "OTELHUB_UPSTREAM_HEADERS" || get(c, "env", 0, "valueFrom", "secretKeyRef", "name") != "dd" {
		t.Errorf("env %v, want OTELHUB_UPSTREAM_HEADERS from the Secret dd", get(c, "env"))
	}
	s := kind(objs, "Service")
	if get(s, "metadata", "name") != "shop-telemetry" || get(s, "spec", "ports", 1, "port") != 9464 {
		t.Errorf("the Service is %v, want shop-telemetry with the tap on 9464", s)
	}
	if get(s, "spec", "selector", "app.kubernetes.io/instance") != "shop" {
		t.Errorf("the Service selects %v", get(s, "spec", "selector"))
	}
	if ep := get(kind(objs, "ConfigMap"), "data", "OTEL_EXPORTER_OTLP_ENDPOINT"); ep != "http://shop-telemetry:4318" {
		t.Errorf("the endpoint is %v, want http://shop-telemetry:4318", ep)
	}
}

func TestTheHubRendersWithNoUpstream(t *testing.T) {
	objs, stderr := render(t, "telemetryHub.image.tag=v1")
	if stderr != "" {
		t.Fatal(stderr)
	}
	c := get(kind(objs, "Deployment"), "spec", "template", "spec", "containers", 0)
	if args := get(c, "args").([]any); len(args) != 2 || get(c, "env") != nil {
		t.Errorf("args %v and env %v, want the two address flags and no env", args, get(c, "env"))
	}
}

// TestACheckoutChartWantsAnImageTag holds the chart from a checkout, whose version is 0.0.0, to
// refusing to render without a tag rather than pointing at an image that doesn't exist.
func TestACheckoutChartWantsAnImageTag(t *testing.T) {
	if _, stderr := render(t); !strings.Contains(stderr, "telemetryHub.image.tag") {
		t.Errorf("helm said %q, want an error naming telemetryHub.image.tag", stderr)
	}
}

// TestTheHubRunsFromAnAppsImage renders the hub from an app's own image, as an app whose registry
// takes one image does: its command runs `<app> telemetry hub`, and the pod runs as the app's uid.
func TestTheHubRunsFromAnAppsImage(t *testing.T) {
	objs, stderr := render(t,
		"telemetryHub.image.repository=ghcr.io/panyam/agni",
		"telemetryHub.image.tag=v0.18.2",
		"telemetryHub.command={agni,telemetry,hub}",
		"telemetryHub.podSecurityContext.runAsNonRoot=true",
		"telemetryHub.podSecurityContext.runAsUser=10001")
	if stderr != "" {
		t.Fatal(stderr)
	}
	d := kind(objs, "Deployment")
	c := get(d, "spec", "template", "spec", "containers", 0)
	if img := get(c, "image"); img != "ghcr.io/panyam/agni:v0.18.2" {
		t.Errorf("image %v", img)
	}
	cmd, _ := get(c, "command").([]any)
	if len(cmd) != 3 || cmd[0] != "agni" || cmd[1] != "telemetry" || cmd[2] != "hub" {
		t.Errorf("command %v, want agni telemetry hub", cmd)
	}
	if args, _ := get(c, "args").([]any); len(args) != 2 || args[0] != "--listen=:4318" {
		t.Errorf("args %v, want the address flags after the command", args)
	}
	if uid := get(d, "spec", "template", "spec", "securityContext", "runAsUser"); uid != 10001 {
		t.Errorf("the pod runs as %v, want 10001", uid)
	}
}

func TestTheHubKeepsTheOtelhubEntrypointByDefault(t *testing.T) {
	objs, stderr := render(t, "telemetryHub.image.tag=v1")
	if stderr != "" {
		t.Fatal(stderr)
	}
	pod := get(kind(objs, "Deployment"), "spec", "template", "spec")
	if cmd := get(pod, "containers", 0, "command"); cmd != nil {
		t.Errorf("command %v, want none, so the otelhub image's entrypoint runs", cmd)
	}
	if sc, _ := get(pod, "securityContext").(map[string]any); len(sc) != 1 || sc["runAsNonRoot"] != true {
		t.Errorf("securityContext %v, want runAsNonRoot alone", sc)
	}
}
