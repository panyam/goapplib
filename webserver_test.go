package goapplib

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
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

func TestWebAppServer_OnShutdownBeforeStop(t *testing.T) {
	release := make(chan struct{})
	inFlight := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(inFlight)
		<-release
	})
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {})

	var base string
	hookErr := make(chan error, 1)
	s := &WebAppServer{OnShutdown: func(ctx context.Context) {
		// The listener is still open while the hook runs.
		resp, err := http.Get(base + "/ping")
		if err == nil {
			resp.Body.Close()
		}
		hookErr <- err
	}}
	base, srvErr, stop := startServer(t, s, mux)

	slowDone := make(chan error, 1)
	go func() {
		resp, err := http.Get(base + "/slow")
		if err == nil {
			resp.Body.Close()
		}
		slowDone <- err
	}()
	<-inFlight
	stop <- true

	select {
	case err := <-hookErr:
		if err != nil {
			t.Fatalf("request during OnShutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OnShutdown never ran")
	}
	select {
	case err := <-srvErr:
		t.Fatalf("srvErr got %v while /slow was still in flight", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-slowDone; err != nil {
		t.Fatalf("/slow: %v", err)
	}
	if err := <-srvErr; err != http.ErrServerClosed {
		t.Fatalf("srvErr = %v, want http.ErrServerClosed", err)
	}
	if _, err := http.Get(base + "/ping"); err == nil {
		t.Fatal("server still answers after srvErr")
	}
}

func TestWebAppServer_ShutdownTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	inFlight := make(chan struct{})
	s := &WebAppServer{ShutdownTimeout: 50 * time.Millisecond}
	base, srvErr, stop := startServer(t, s, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(inFlight)
		<-release
	}))
	go http.Get(base + "/")
	<-inFlight
	stop <- true
	select {
	case err := <-srvErr:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("srvErr = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ShutdownTimeout did not cut the drain short")
	}
}

func TestCORSOrigins(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	tests := []struct {
		name                string
		origins             []string
		method, origin      string
		wantStatus          int
		wantAllow, wantCred string
	}{
		{"listed origin echoed", []string{"https://a.example"}, "GET", "https://a.example", 200, "https://a.example", "true"},
		{"listed preflight", []string{"https://a.example"}, "OPTIONS", "https://a.example", 204, "https://a.example", "true"},
		{"unlisted origin", []string{"https://a.example"}, "GET", "https://b.example", 200, "", ""},
		{"unlisted preflight reaches handler", []string{"https://a.example"}, "OPTIONS", "https://b.example", 200, "", ""},
		{"no origin", []string{"https://a.example"}, "GET", "", 200, "", ""},
		{"wildcard", []string{"*"}, "GET", "https://b.example", 200, "*", ""},
		{"listed beats wildcard", []string{"*", "https://a.example"}, "GET", "https://a.example", 200, "https://a.example", "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			CORSOrigins(tt.origins, ok).ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tt.wantAllow {
				t.Errorf("Allow-Origin = %q, want %q", got, tt.wantAllow)
			}
			if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != tt.wantCred {
				t.Errorf("Allow-Credentials = %q, want %q", got, tt.wantCred)
			}
			if got := rec.Header().Get("Vary"); got != "Origin" {
				t.Errorf("Vary = %q, want Origin", got)
			}
		})
	}
}

func TestWebAppServer_CORS(t *testing.T) {
	get := func(base, origin string) string {
		t.Helper()
		req, _ := http.NewRequest("GET", base+"/", nil)
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.Header.Get("Access-Control-Allow-Origin")
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	base, _, stop := startServer(t, &WebAppServer{AllowedOrigins: []string{"https://a.example"}}, ok)
	if got := get(base, "https://a.example"); got != "https://a.example" {
		t.Errorf("AllowedOrigins: Allow-Origin = %q", got)
	}
	stop <- true

	base, _, stop = startServer(t, &WebAppServer{AllowLocalDev: true}, ok)
	if got := get(base, "https://a.example"); got != "" {
		t.Errorf("AllowLocalDev alone: Allow-Origin = %q, want none", got)
	}
	stop <- true
}
