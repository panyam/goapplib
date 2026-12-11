package telemetry

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// collector is a fake OTLP/HTTP receiver. It keeps each body posted to /v1/metrics or
// /v1/traces or /v1/logs, by frame kind.
type collector struct {
	*httptest.Server
	bodies chan posted
}

type posted struct {
	kind     byte
	body     []byte
	encoding string
	header   http.Header
}

func newCollector(t *testing.T) *collector {
	t.Helper()
	c := &collector{bodies: make(chan posted, 256)}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var kind byte
		switch r.URL.Path {
		case "/v1/metrics":
			kind = FrameMetrics
		case "/v1/traces":
			kind = FrameTraces
		case "/v1/logs":
			kind = FrameLogs
		default:
			http.NotFound(w, r)
			return
		}
		c.bodies <- posted{kind, body, r.Header.Get("Content-Encoding"), r.Header.Clone()}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(c.Close)
	return c
}

// next waits up to five seconds for the collector's next body.
func (c *collector) next(t *testing.T) posted {
	t.Helper()
	select {
	case p := <-c.bodies:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("the collector got nothing")
		return posted{}
	}
}

func TestRelayPostsEachFrameToTheCollector(t *testing.T) {
	tap := NewTap()
	srv := httptest.NewServer(tap.Handler(context.Background()))
	defer srv.Close()
	col := newCollector(t)
	ctx, cancel := context.WithCancel(context.Background())
	connected := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- Relay(ctx, srv.URL, col.URL+"/", nil, func() { connected <- struct{}{} }, nil)
	}()
	<-connected
	for !tap.Connected() {
		time.Sleep(time.Millisecond)
	}
	tap.send(FrameMetrics, []byte("m1"))
	tap.send(FrameKeepalive, nil)
	tap.send(FrameTraces, []byte("t1"))
	tap.send(FrameLogs, []byte("l1"))
	if p := col.next(t); p.kind != FrameMetrics || string(p.body) != "m1" {
		t.Errorf("first post %q %q, want m1 to /v1/metrics", p.kind, p.body)
	}
	if p := col.next(t); p.kind != FrameTraces || string(p.body) != "t1" {
		t.Errorf("second post %q %q, want t1 to /v1/traces", p.kind, p.body)
	}
	if p := col.next(t); p.kind != FrameLogs || string(p.body) != "l1" {
		t.Errorf("third post %q %q, want l1 to /v1/logs", p.kind, p.body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Relay returned %v after ctx ended, want nil", err)
	}
}

func TestRelayRefusesAServerThatIsNotATap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html>")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Relay(ctx, srv.URL, "http://127.0.0.1:1", nil, nil, nil); !errors.Is(err, ErrNotATap) {
		t.Errorf("Relay returned %v, want ErrNotATap", err)
	}
}

// TestRelayReconnectsWhenTheStreamEnds ends the first stream from the tap's side, as a restarting
// app would, and wants a second connection and the frame sent after it.
func TestRelayReconnectsWhenTheStreamEnds(t *testing.T) {
	tap := NewTap()
	first, endFirst := context.WithCancel(context.Background())
	var served atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.Background()
		if served.Add(1) == 1 {
			ctx = first
		}
		tap.Handler(ctx).ServeHTTP(w, r)
	}))
	defer srv.Close()
	col := newCollector(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	connected := make(chan struct{}, 2)
	go func() { _ = Relay(ctx, srv.URL, col.URL, nil, func() { connected <- struct{}{} }, nil) }()
	<-connected
	endFirst()
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Fatal("the relay never reconnected")
	}
	for !tap.Connected() {
		time.Sleep(time.Millisecond)
	}
	tap.send(FrameMetrics, []byte("after"))
	if p := col.next(t); string(p.body) != "after" {
		t.Errorf("after reconnecting the collector got %q, want after", p.body)
	}
}
