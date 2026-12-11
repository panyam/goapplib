package telemetry

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Outlets say where Start sends metrics and spans. An app may set both, or neither, which still
// gives working providers that send nothing anywhere.
type Outlets struct {
	// Push sends them over OTLP/HTTP to where the standard variables say:
	// OTEL_EXPORTER_OTLP_ENDPOINT, or its _METRICS_ and _TRACES_ forms, with their headers,
	// protocol and timeout. OTEL_TRACES_SAMPLER picks which spans are kept, and
	// OTEL_METRIC_EXPORT_INTERVAL how often metrics go.
	Push bool
	// Tap streams them to the clients connected to its Handler.
	Tap *Tap
	// TapInterval is how often metrics go to the tap. Zero means once a minute.
	TapInterval time.Duration
}

// Providers are the meter and tracer providers Start made. An app makes its instruments on Meter
// and starts its spans on Tracer, or installs both with otel.SetMeterProvider and
// otel.SetTracerProvider.
type Providers struct {
	Meter  *sdkmetric.MeterProvider
	Tracer *sdktrace.TracerProvider
}

// Shutdown flushes what is pending, then stops both providers and every exporter under them.
func (p *Providers) Shutdown(ctx context.Context) error {
	return errors.Join(p.Tracer.Shutdown(ctx), p.Meter.Shutdown(ctx))
}

// Start makes a meter provider and a tracer provider whose metrics and spans go to out. Their
// resource names the service app at version. OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES go
// on top, so an operator's service name wins over app. A malformed OTEL_RESOURCE_ATTRIBUTES is
// read as far as it parses.
func Start(ctx context.Context, app, version string, out Outlets) (*Providers, error) {
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		semconv.ServiceName(app), semconv.ServiceVersion(version)))
	if err != nil {
		return nil, err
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
		mopts = append(mopts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(mexp)))
		topts = append(topts, sdktrace.WithBatcher(texp))
	}
	if out.Tap != nil {
		reader, spans, err := out.Tap.outlets(ctx, out.TapInterval)
		if err != nil {
			return nil, errors.Join(err, stop(ctx))
		}
		mopts = append(mopts, sdkmetric.WithReader(reader))
		topts = append(topts, sdktrace.WithSpanProcessor(spans))
	}
	return &Providers{
		Meter:  sdkmetric.NewMeterProvider(append(mopts, sdkmetric.WithResource(res))...),
		Tracer: sdktrace.NewTracerProvider(append(topts, sdktrace.WithResource(res))...),
	}, nil
}
