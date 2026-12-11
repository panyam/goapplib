package telemetry

import (
	"bufio"
	"context"
	"net/http"
	"testing"
)

func TestServeStreamsTheTapUntilCtxEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tap := NewTap()
	bound, wait, err := Serve(ctx, "127.0.0.1:0", tap)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://" + bound + TapPath)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != TapContentType {
		t.Fatalf("Serve answered %q, want a tap's stream", resp.Header.Get("Content-Type"))
	}
	if other, err := http.Get("http://" + bound + "/"); err == nil {
		other.Body.Close()
		if other.StatusCode != http.StatusNotFound {
			t.Errorf("/ answered %s, want 404 since Serve serves the tap alone", other.Status)
		}
	}
	cancel()
	if err := wait(); err != nil {
		t.Errorf("wait returned %v after ctx ended, want nil", err)
	}
	if _, _, err := ReadFrame(bufio.NewReader(resp.Body)); err == nil {
		t.Error("the stream went on after Serve stopped")
	}
}

func TestServeReportsAnAddressInUse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bound, _, err := Serve(ctx, "127.0.0.1:0", NewTap())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Serve(ctx, bound, NewTap()); err == nil {
		t.Errorf("a second Serve on %s succeeded", bound)
	}
}
