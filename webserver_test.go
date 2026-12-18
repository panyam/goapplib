package goapplib

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// startServer runs s.StartWithHandler on a free port and waits until it answers.
func startServer(t *testing.T, s *WebAppServer, h http.Handler) (base string, srvErr chan error, stop chan bool) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Address = l.Addr().String()
	l.Close()
	srvErr = make(chan error, 1)
	stop = make(chan bool, 1)
	go s.StartWithHandler(context.Background(), h, srvErr, stop)
	base = "http://" + s.Address
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", s.Address); err == nil {
			c.Close()
			return base, srvErr, stop
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server on %s never answered", s.Address)
	return
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func TestWebAppServer_RequestLog(t *testing.T) {
	var buf syncBuffer
	s := &WebAppServer{RequestLog: slog.New(slog.NewTextHandler(&buf, nil))}
	base, _, stop := startServer(t, s, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer func() { stop <- true }()

	resp, err := http.Post(base+"/brew?x=1", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	line := buf.String()
	for _, want := range []string{"method=POST", "path=/brew", "status=418", "duration="} {
		if !strings.Contains(line, want) {
			t.Errorf("log %q lacks %q", line, want)
		}
	}
}
