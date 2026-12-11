package telemetrycli

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/panyam/goapplib/telemetry"
)

// TestTheHubBinaryWiresItsFlags runs otelhub on spare ports with an upstream and a header, pushes
// one body, and wants it on the tap and at the upstream with the header.
func TestTheHubBinaryWiresItsFlags(t *testing.T) {
	t.Setenv("OTELHUB_UPSTREAM_HEADERS", "X-Org=7, X-Team=a")
	got := make(chan http.Header, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/metrics" {
			got <- r.Header.Clone()
		}
	}))
	defer up.Close()
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan [2]string, 1)
	done := make(chan error, 1)
	var log bytes.Buffer
	go func() {
		done <- RunHub(ctx, []string{"--listen", "127.0.0.1:0", "--tap", "127.0.0.1:0", "--upstream", up.URL, "--upstream-header", "Dd-Api-Key=k"},
			&log, func(listen, tap string) { addrs <- [2]string{listen, tap} })
	}()
	a := <-addrs

	resp, err := http.Get("http://" + a[1] + telemetry.TapPath)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	health, err := http.Get("http://" + a[0] + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Errorf("/healthz answered %s", health.Status)
	}
	push, err := http.Post("http://"+a[0]+"/v1/metrics", "application/x-protobuf", strings.NewReader("m"))
	if err != nil {
		t.Fatal(err)
	}
	push.Body.Close()
	r := bufio.NewReader(resp.Body)
	for {
		kind, body, err := telemetry.ReadFrame(r)
		if err != nil {
			t.Fatal(err)
		}
		if kind == telemetry.FrameMetrics {
			if string(body) != "m" {
				t.Errorf("the tap got %q, want m", body)
			}
			break
		}
	}
	if h := <-got; h.Get("Dd-Api-Key") != "k" || h.Get("X-Org") != "7" || h.Get("X-Team") != "a" {
		t.Errorf("the upstream got headers %v, want Dd-Api-Key, X-Org and X-Team", h)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("run returned %v", err)
	}
	if !strings.Contains(log.String(), "forwarding to "+up.URL) {
		t.Errorf("log %q doesn't name the upstream", log.String())
	}
}

func TestTheHubBinaryRefusesABadHeader(t *testing.T) {
	if err := RunHub(context.Background(), []string{"--upstream-header", "nokey"}, io.Discard, nil); err == nil {
		t.Error("run took --upstream-header nokey")
	}
}

func TestTheHubBinaryRefusesABadEnvHeader(t *testing.T) {
	t.Setenv("OTELHUB_UPSTREAM_HEADERS", "a=1,nokey")
	if err := RunHub(context.Background(), nil, io.Discard, nil); err == nil || !strings.Contains(err.Error(), "OTELHUB_UPSTREAM_HEADERS") {
		t.Errorf("run returned %v, want an error naming OTELHUB_UPSTREAM_HEADERS", err)
	}
}
