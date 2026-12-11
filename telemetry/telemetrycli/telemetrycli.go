// Package telemetrycli has the cobra commands an app mounts to work with its telemetry, as
// `<app> telemetry tap` and `<app> telemetry hub`.
package telemetrycli

import (
	"errors"
	"flag"
	"fmt"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/panyam/goapplib/telemetry"
)

// Command returns `telemetry`, with `tap` and `hub` under it. app is the binary's name, used in the
// help. An app adds it to its root command.
func Command(app string) *cobra.Command {
	c := &cobra.Command{
		Use:   "telemetry",
		Short: "Work with an app's OpenTelemetry output",
	}
	c.AddCommand(tapCommand(app), hubCommand(app))
	return c
}

func tapCommand(app string) *cobra.Command {
	var server, to string
	c := &cobra.Command{
		Use:   "tap",
		Short: "Relay an app's tap into a local OpenTelemetry collector",
		Long: `tap connects to the tap an app serves, and posts each metric export, span batch and log batch
it streams to the OTLP/HTTP collector --to names. Run it beside a collector the app can't reach, such as
grafana/otel-lgtm on a laptop. It reconnects when the app restarts, and runs until interrupted.`,
		Example: fmt.Sprintf(`  docker run -p 3000:3000 -p 4318:4318 grafana/otel-lgtm
  %s telemetry tap --server http://localhost:9464 --to http://localhost:4318`, app),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if server == "" {
				return fmt.Errorf("--server names the tap's address, such as http://localhost:9464")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			var metrics, traces, logs atomic.Int64
			log := cmd.ErrOrStderr()
			err := telemetry.Relay(ctx, server, to, nil, func() {
				fmt.Fprintf(log, "tapping %s into %s\n", server, to)
			}, func(kind byte) {
				switch kind {
				case telemetry.FrameMetrics:
					metrics.Add(1)
				case telemetry.FrameTraces:
					traces.Add(1)
				case telemetry.FrameLogs:
					logs.Add(1)
				}
			})
			fmt.Fprintf(log, "relayed %d metric exports, %d span batches and %d log batches\n", metrics.Load(), traces.Load(), logs.Load())
			return err
		},
	}
	c.Flags().StringVar(&server, "server", "", "the tap's base URL, such as http://localhost:9464")
	c.Flags().StringVar(&to, "to", "http://localhost:4318", "the OTLP/HTTP collector's base URL; each export goes to /v1/metrics, /v1/traces or /v1/logs under it")
	return c
}

func hubCommand(app string) *cobra.Command {
	return &cobra.Command{
		Use:   "hub [--listen :4318] [--tap :9464] [--upstream URL] [--upstream-header k=v]...",
		Short: "Run the telemetry hub every pod of a deployment pushes to",
		Long: `hub runs an OTLP/HTTP receiver that every pod pushes to, serves one tap for all of them, and
forwards each body to --upstream when it is set. It is the hub the otelhub image runs, from this
binary, so a deployment needs no second image. OTELHUB_UPSTREAM_HEADERS adds upstream headers as
k1=v1,k2=v2. Run it with -h for its flags.`,
		Example: fmt.Sprintf(`  %s telemetry hub --upstream http://datadog-agent:4318`, app),
		// RunHub parses the flags, so the otelhub binary and this command share one set.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			err := RunHub(ctx, args, cmd.ErrOrStderr(), nil)
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		},
	}
}
