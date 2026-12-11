// Command sender is the app pod in the telemetry-hub chart's kind test (#345). It pushes one metric,
// one span and one log line a second over OTLP, to where OTEL_EXPORTER_OTLP_ENDPOINT says, until
// it is stopped. Each pod names itself with k8s.pod.name in OTEL_RESOURCE_ATTRIBUTES.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/panyam/goapplib/telemetry"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "sender:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	p, err := telemetry.Start(ctx, "kindtest", "v0", telemetry.Outlets{Push: true})
	if err != nil {
		return err
	}
	defer p.Shutdown(context.Background())
	ticks, err := p.Meter.Meter("kindtest").Int64Counter("kindtest.ticks")
	if err != nil {
		return err
	}
	tracer := p.Tracer.Tracer("kindtest")
	log := slog.New(p.Slog("kindtest"))
	every := time.NewTicker(time.Second)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-every.C:
		}
		ticks.Add(ctx, 1)
		sctx, span := tracer.Start(ctx, "kindtest.tick")
		log.InfoContext(sctx, "kindtest.tick")
		span.End()
		for _, flush := range []func(context.Context) error{p.Tracer.ForceFlush, p.Logger.ForceFlush, p.Meter.ForceFlush} {
			_ = flush(ctx)
		}
	}
}
