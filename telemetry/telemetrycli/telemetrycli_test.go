package telemetrycli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/panyam/goapplib/telemetry"
)

// syncBuffer is a bytes.Buffer a test can read while the command writes it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// run runs `telemetry tap args...` under ctx, writing its output to out, and returns its error.
func run(ctx context.Context, out io.Writer, args ...string) error {
	c := Command("demo")
	c.SetOut(out)
	c.SetErr(out)
	c.SetArgs(append([]string{"tap"}, args...))
	return c.ExecuteContext(ctx)
}

func TestTapWantsAServer(t *testing.T) {
	if err := run(context.Background(), io.Discard); err == nil || !strings.Contains(err.Error(), "--server") {
		t.Errorf("tap with no --server returned %v, want an error naming --server", err)
	}
}

func TestTapRefusesAServerThatIsNotATap(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if err := run(context.Background(), io.Discard, "--server", srv.URL); !errors.Is(err, telemetry.ErrNotATap) {
		t.Errorf("tap returned %v, want ErrNotATap", err)
	}
}

func TestTapRelaysUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tap := telemetry.NewTap()
	bound, _, err := telemetry.Serve(ctx, "127.0.0.1:0", tap)
	if err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(ctx, out, "--server", "http://"+bound, "--to", "http://127.0.0.1:1") }()
	// The command prints "tapping" once it has read the tap's headers, after the tap counts it.
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), "tapping"); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("tap never connected; printed %q", out.String())
		}
	}
	cancel()
	err = <-done
	if err != nil || !strings.Contains(out.String(), "tapping http://"+bound) || !strings.Contains(out.String(), "relayed 0 metric exports, 0 span batches and 0 log batches") {
		t.Errorf("tap returned %v and printed %q", err, out.String())
	}
}

// TestTapCountsEachKind relays a metrics, a traces and a logs body into a collector, and wants each
// counted under its own kind. Relay posts frames in order and counts each before reading the next,
// so a second metrics frame reaching the collector means the logs frame has been counted.
func TestTapCountsEachKind(t *testing.T) {
	got := make(chan string, 4)
	col := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got <- r.URL.Path }))
	defer col.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", telemetry.TapContentType)
		for _, k := range []byte{telemetry.FrameMetrics, telemetry.FrameTraces, telemetry.FrameLogs, telemetry.FrameMetrics} {
			_ = telemetry.WriteFrame(w, k, []byte("x"))
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- run(ctx, out, "--server", srv.URL, "--to", col.URL) }()
	for range 4 {
		select {
		case <-got:
		case <-time.After(5 * time.Second):
			t.Fatal("the collector didn't get four posts")
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The second metrics frame may or may not be counted by the time the command stops.
	if !strings.Contains(out.String(), " metric exports, 1 span batches and 1 log batches") {
		t.Errorf("tap printed %q", out.String())
	}
}

// TestTheTelemetryHubCommandRunsTheHub runs `telemetry hub` through the cobra command an app
// mounts, pushes one body, and wants it on the tap.
func TestTheTelemetryHubCommandRunsTheHub(t *testing.T) {
	listen, tap := spare(t), spare(t)
	ctx, cancel := context.WithCancel(context.Background())
	c := Command("demo")
	var out syncBuffer
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs([]string{"hub", "--listen", listen, "--tap", tap})
	done := make(chan error, 1)
	go func() { done <- c.ExecuteContext(ctx) }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if r, err := http.Get("http://" + listen + "/healthz"); err == nil {
			r.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hub never answered /healthz; printed %q", out.String())
		}
	}
	resp, err := http.Get("http://" + tap + telemetry.TapPath)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	push, err := http.Post("http://"+listen+"/v1/logs", "application/x-protobuf", strings.NewReader("l"))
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
		if kind == telemetry.FrameLogs {
			if string(body) != "l" {
				t.Errorf("the tap got %q, want l", body)
			}
			break
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("telemetry hub returned %v", err)
	}
}

func TestTheTelemetryHubCommandAnswersHelp(t *testing.T) {
	c := Command("demo")
	var out bytes.Buffer
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs([]string{"hub", "-h"})
	if err := c.Execute(); err != nil || !strings.Contains(out.String(), "-upstream-header") {
		t.Errorf("telemetry hub -h returned %v and printed %q", err, out.String())
	}
}

// spare returns a free 127.0.0.1 address.
func spare(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}
