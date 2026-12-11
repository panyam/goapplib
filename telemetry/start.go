package telemetry

import (
	"context"
	"errors"
	"go.opentelemetry.io/otel/attribute"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Outlets say where Start sends metrics, spans and logs. An app may set both, or neither, which still
// gives working providers that send nothing anywhere.
type Outlets struct {
	// Push sends them over OTLP/HTTP to where the standard variables say:
	// OTEL_EXPORTER_OTLP_ENDPOINT, or its _METRICS_, _TRACES_ and _LOGS_ forms, with their headers,
	// protocol and timeout. OTEL_TRACES_SAMPLER picks which spans are kept, and
	// OTEL_METRIC_EXPORT_INTERVAL how often metrics go.
	Push bool
	// Tap streams them to the clients connected to its Handler.
	Tap *Tap
	// TapInterval is how often metrics go to the tap. Zero means once a minute.
	TapInterval time.Duration
}

// Providers are the meter, tracer and logger providers Start made. An app makes its instruments
// on Meter, starts its spans on Tracer, and logs through Slog or Logger. It may install them with
// otel.SetMeterProvider, otel.SetTracerProvider and global.SetLoggerProvider.
type Providers struct {
	Meter  *sdkmetric.MeterProvider
	Tracer *sdktrace.TracerProvider
	Logger *sdklog.LoggerProvider
}

// Slog returns a slog.Handler whose records go to the Logger provider's outlets, as log records
// of the instrumentation scope name. A record logged inside a span carries the span's trace and
// span ids, so a collector links the two.
func (p *Providers) Slog(name string) slog.Handler {
	return otelslog.NewHandler(name, otelslog.WithLoggerProvider(p.Logger))
}

// Shutdown flushes what is pending, then stops every provider and every exporter under them.
func (p *Providers) Shutdown(ctx context.Context) error {
	return errors.Join(p.Tracer.Shutdown(ctx), p.Logger.Shutdown(ctx), p.Meter.Shutdown(ctx))
}

// Start makes a meter provider, a tracer provider and a logger provider whose metrics, spans and
// logs go to out. Their resource names the service app at version, and the instance by the host's
// name, as service.instance.id. In a Kubernetes pod, which KUBERNETES_SERVICE_HOST shows, it names
// the pod too, as k8s.pod.name, since Kubernetes names a pod's host after the pod. So several
// replicas pushing to one collector keep their own series, with nothing set in the environment
// (goapplib issue 355). attrs adds an app's own attributes, such as the role a replica runs. The
// environment goes on top of all of these: OTEL_SERVICE_NAME, OTEL_SERVICE_INSTANCE_ID and
// OTEL_RESOURCE_ATTRIBUTES, so an operator's values win. A malformed OTEL_RESOURCE_ATTRIBUTES is
// read as far as it parses.
func Start(ctx context.Context, app, version string, out Outlets, attrs ...attribute.KeyValue) (*Providers, error) {
	base := []attribute.KeyValue{semconv.ServiceName(app), semconv.ServiceVersion(version)}
	if host, err := os.Hostname(); err == nil && host != "" {
		base = append(base, semconv.ServiceInstanceID(host))
		if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
			base = append(base, semconv.K8SPodName(host))
		}
	}
	// resource.Default would read the environment once per process and keep it, so a second Start
	// saw the first one's OTEL_RESOURCE_ATTRIBUTES. The SDK's own attributes come from
	// WithTelemetrySDK, and the environment is read below on each call.
	sdk, err := resource.New(ctx, resource.WithTelemetrySDK())
	if err != nil {
		return nil, err
	}
	res, err := resource.Merge(sdk, resource.NewSchemaless(append(base, attrs...)...))
	if err != nil {
		return nil, err
	}
	if id := os.Getenv("OTEL_SERVICE_INSTANCE_ID"); id != "" {
		if merged, err := resource.Merge(res, resource.NewSchemaless(semconv.ServiceInstanceID(id))); err == nil {
			res = merged
		}
	}
	// A malformed OTEL_RESOURCE_ATTRIBUTES gives a partial resource and an error. Keep what parsed
	// rather than refuse to start.
	if env, _ := resource.New(ctx, resource.WithFromEnv()); env != nil {
		if merged, err := resource.Merge(res, env); err == nil {
			res = merged
		}
	}
	var mopts []sdkmetric.Option
	var topts []sdktrace.TracerProviderOption
	var lopts []sdklog.LoggerProviderOption
	var stops []func(context.Context) error
	stop := func(ctx context.Context) error {
		var errs []error
		for _, s := range stops {
			errs = append(errs, s(ctx))
		}
		return errors.Join(errs...)
	}
	if out.Push {
		mexp, err := otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, errors.Join(err, stop(ctx))
		}
		stops = append(stops, mexp.Shutdown)
		texp, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, errors.Join(err, stop(ctx))
		}
		stops = append(stops, texp.Shutdown)
		lexp, err := otlploghttp.New(ctx)
		if err != nil {
			return nil, errors.Join(err, stop(ctx))
		}
		mopts = append(mopts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(mexp)))
		topts = append(topts, sdktrace.WithBatcher(texp))
		lopts = append(lopts, sdklog.WithProcessor(sdklog.NewBatchProcessor(lexp)))
	}
	if out.Tap != nil {
		o, err := out.Tap.outlets(ctx, out.TapInterval)
		if err != nil {
			return nil, errors.Join(err, stop(ctx))
		}
		mopts = append(mopts, sdkmetric.WithReader(o.metrics))
		topts = append(topts, sdktrace.WithSpanProcessor(o.spans))
		lopts = append(lopts, sdklog.WithProcessor(o.logs))
	}
	return &Providers{
		Meter:  sdkmetric.NewMeterProvider(append(mopts, sdkmetric.WithResource(res))...),
		Tracer: sdktrace.NewTracerProvider(append(topts, sdktrace.WithResource(res))...),
		Logger: sdklog.NewLoggerProvider(append(lopts, sdklog.WithResource(res))...),
	}, nil
}
