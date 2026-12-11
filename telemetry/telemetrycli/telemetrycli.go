// Package telemetrycli has the cobra commands an app mounts to work with its telemetry, as
// `<app> telemetry tap`.
package telemetrycli

import (
	"fmt"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/panyam/goapplib/telemetry"
)

// Command returns `telemetry`, with `tap` under it. app is the binary's name, used in the help.
// An app adds it to its root command.
func Command(app string) *cobra.Command {
	c := &cobra.Command{
		Use:   "telemetry",
		Short: "Work with an app's OpenTelemetry output",
	}
	c.AddCommand(tapCommand(app))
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
