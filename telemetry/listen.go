package telemetry

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// Serve serves tap's Handler at TapPath on a listener of its own at addr, apart from the app's API
// mux, as an app's --telemetry flag would. It returns the address it bound, so addr may end in :0.
// It stops when ctx ends. wait blocks until then and returns the error the server stopped with,
// nil for a clean stop.
//
// The tap's stream holds only what the app's telemetry already exports, so Serve adds no
// authentication. An operator reaches a pod's tap with kubectl port-forward.
func Serve(ctx context.Context, addr string, tap *Tap) (bound string, wait func() error, err error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(TapPath, tap.Handler(ctx))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
	}()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	return ln.Addr().String(), func() error { return <-done }, nil
}
