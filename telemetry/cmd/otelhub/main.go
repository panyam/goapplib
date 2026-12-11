// Command otelhub is the telemetry hub every pod of an app pushes to (goapplib #341). It runs an
// OTLP/HTTP receiver, serves one tap for every pod's metrics, spans and logs, and forwards each body to
// an upstream collector when --upstream names one. It serves no app API and reads no app data.
//
//	otelhub --listen :4318 --tap :9464 [--upstream http://collector:4318] [--upstream-header k=v]...
//
// OTELHUB_UPSTREAM_HEADERS adds headers too, as k1=v1,k2=v2, so an API key can come from a
// Kubernetes Secret rather than the command line.
//
// The image is ghcr.io/panyam/goapplib-otelhub, and the telemetry-hub Helm chart runs it. An app
// that would rather not ship a second image runs the same hub as `<app> telemetry hub`.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/panyam/goapplib/telemetry/telemetrycli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := telemetrycli.RunHub(ctx, os.Args[1:], os.Stderr, nil); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "otelhub:", err)
		os.Exit(1)
	}
}
