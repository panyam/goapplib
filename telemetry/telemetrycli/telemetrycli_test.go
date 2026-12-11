package telemetrycli

import (
	"bytes"
	"context"
	"errors"
	"io"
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
