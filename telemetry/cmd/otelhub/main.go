// Command otelhub is the telemetry hub every pod of an app pushes to (goapplib #341). It runs an
// OTLP/HTTP receiver, serves one tap for every pod's metrics, spans and logs, and forwards each body to
// an upstream collector when --upstream names one. It serves no app API and reads no app data.
//
//	otelhub --listen :4318 --tap :9464 [--upstream http://collector:4318] [--upstream-header k=v]...
//
// OTELHUB_UPSTREAM_HEADERS adds headers too, as k1=v1,k2=v2, so an API key can come from a
// Kubernetes Secret rather than the command line.
//
// The image is ghcr.io/panyam/goapplib-otelhub, and the telemetry-hub Helm chart runs it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/panyam/goapplib/telemetry"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr, nil); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "otelhub:", err)
		os.Exit(1)
	}
}

// headers is a repeatable k=v flag.
type headers http.Header

func (h headers) String() string { return "" }

func (h headers) Set(s string) error {
	k, v, ok := strings.Cut(s, "=")
	if !ok || k == "" {
		return fmt.Errorf("want key=value, got %q", s)
	}
	http.Header(h).Add(k, v)
	return nil
}

// run serves until ctx ends. ready hears the receiver's and the tap's bound addresses.
func run(ctx context.Context, args []string, log io.Writer, ready func(listen, tap string)) error {
	fs := flag.NewFlagSet("otelhub", flag.ContinueOnError)
	fs.SetOutput(log)
	listen := fs.String("listen", ":4318", "where pods push OTLP/HTTP")
	tapAddr := fs.String("tap", ":9464", "where the tap is served, for <app> telemetry tap")
	upstream := fs.String("upstream", "", "an OTLP/HTTP collector's base URL to forward every body to")
	up := headers{}
	fs.Var(up, "upstream-header", "a key=value header for each forwarded post; repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if env := os.Getenv("OTELHUB_UPSTREAM_HEADERS"); env != "" {
		for _, kv := range strings.Split(env, ",") {
			if err := up.Set(strings.TrimSpace(kv)); err != nil {
				return fmt.Errorf("OTELHUB_UPSTREAM_HEADERS: %w", err)
			}
		}
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %q", fs.Args())
	}

	tap := telemetry.NewTap()
	tapBound, tapWait, err := telemetry.Serve(ctx, *tapAddr, tap)
	if err != nil {
		return fmt.Errorf("--tap: %w", err)
	}
	hub := telemetry.NewHub(tap, telemetry.Upstream{URL: *upstream, Header: http.Header(up)})
	go hub.Run(ctx)

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return fmt.Errorf("--listen: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/", hub)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	fmt.Fprintf(log, "otelhub: receiving on %s, tap on %s", ln.Addr(), tapBound)
	if *upstream != "" {
		fmt.Fprintf(log, ", forwarding to %s", *upstream)
	}
	fmt.Fprintln(log)
	if ready != nil {
		ready(ln.Addr().String(), tapBound)
	}
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return errors.Join(err, tapWait())
}
