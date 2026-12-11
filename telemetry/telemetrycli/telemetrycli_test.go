package telemetrycli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/panyam/goapplib/telemetry"
)

// run runs `telemetry tap args...` under ctx and returns its stderr and error.
func run(ctx context.Context, args ...string) (string, error) {
	c := Command("demo")
	var out bytes.Buffer
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(append([]string{"tap"}, args...))
	err := c.ExecuteContext(ctx)
	return out.String(), err
}

func TestTapWantsAServer(t *testing.T) {
	if _, err := run(context.Background()); err == nil || !strings.Contains(err.Error(), "--server") {
		t.Errorf("tap with no --server returned %v, want an error naming --server", err)
	}
}

func TestTapRefusesAServerThatIsNotATap(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := run(context.Background(), "--server", srv.URL); !errors.Is(err, telemetry.ErrNotATap) {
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
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := run(ctx, "--server", "http://"+bound, "--to", "http://127.0.0.1:1")
		done <- result{out, err}
	}()
	for deadline := time.Now().Add(5 * time.Second); !tap.Connected(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("tap never connected")
		}
	}
	cancel()
	r := <-done
	if r.err != nil || !strings.Contains(r.out, "tapping http://"+bound) || !strings.Contains(r.out, "relayed 0 metric exports") {
		t.Errorf("tap returned %v and printed %q", r.err, r.out)
	}
}
