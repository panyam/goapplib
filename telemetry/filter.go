package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/log/embedded"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// FilterOptions say what FilterSlog does with a record whose message Allow.Value refuses.
type FilterOptions struct {
	// Placeholder replaces a refused message in what goes to OpenTelemetry. Empty means such a
	// record doesn't go to OpenTelemetry at all. The local handler always gets the message.
	Placeholder string
}

// FilterSlog returns a slog.Handler that sends each record whole to local, and a filtered copy to
// logs as the instrumentation scope name. local may be nil, for an app that keeps no local log.
//
// The filtered copy holds what telemetrytest.Walk would accept under allow, and nothing else. The
// filter reads each record after it is converted to OpenTelemetry's form, as Walk does, so the two
// agree on groups, slices, maps and the string forms of other values:
//   - The message goes when allow.Value passes it, and otherwise follows opts.Placeholder.
//   - An attribute goes when its key, or its group's outermost name, is in allow.Keys and every
//     string in it, nested keys included, passes allow.Value. The rest are dropped.
//   - An error logged as an attribute goes as exception.message, under the same two checks. Its
//     type is never sent, since a type name can name the app's internals.
func FilterSlog(local slog.Handler, logs log.LoggerProvider, name string, allow Allow, opts FilterOptions) slog.Handler {
	otel := otelslog.NewHandler(name, otelslog.WithLoggerProvider(filterProvider{logs: logs, allow: allow, opts: opts}))
	if local == nil {
		return otel
	}
	return tee{local, otel}
}

// tee sends each record to two handlers.
type tee struct{ a, b slog.Handler }

func (t tee) Enabled(ctx context.Context, l slog.Level) bool {
	return t.a.Enabled(ctx, l) || t.b.Enabled(ctx, l)
}

func (t tee) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	if t.a.Enabled(ctx, r.Level) {
		errs = append(errs, t.a.Handle(ctx, r.Clone()))
	}
	if t.b.Enabled(ctx, r.Level) {
		errs = append(errs, t.b.Handle(ctx, r.Clone()))
	}
	return errors.Join(errs...)
}

func (t tee) WithAttrs(attrs []slog.Attr) slog.Handler {
	return tee{t.a.WithAttrs(attrs), t.b.WithAttrs(attrs)}
}

func (t tee) WithGroup(name string) slog.Handler {
	if name == "" {
		return t
	}
	return tee{t.a.WithGroup(name), t.b.WithGroup(name)}
}

type filterProvider struct {
	embedded.LoggerProvider
	logs  log.LoggerProvider
	allow Allow
	opts  FilterOptions
}

func (p filterProvider) Logger(name string, options ...log.LoggerOption) log.Logger {
	return filterLogger{inner: p.logs.Logger(name, options...), allow: p.allow, opts: p.opts}
}

type filterLogger struct {
	embedded.Logger
	inner log.Logger
	allow Allow
	opts  FilterOptions
}

func (l filterLogger) Enabled(ctx context.Context, param log.EnabledParameters) bool {
	return l.inner.Enabled(ctx, param)
}

// Emit sends a copy of r holding only what the allowlist passes.
func (l filterLogger) Emit(ctx context.Context, r log.Record) {
	var out log.Record
	out.SetTimestamp(r.Timestamp())
	out.SetObservedTimestamp(r.ObservedTimestamp())
	out.SetSeverity(r.Severity())
	out.SetSeverityText(r.SeverityText())
	if n := r.EventName(); n != "" && l.allow.Value(n) {
		out.SetEventName(n)
	}
	body := r.Body()
	if !passes(l.allow, body) {
		if l.opts.Placeholder == "" {
			return
		}
		body = attribute.StringValue(l.opts.Placeholder)
	}
	out.SetBody(body)
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		if slices.Contains(l.allow.Keys, kv.Key) && passes(l.allow, kv.Value) {
			out.AddAttributes(kv)
		}
		return true
	})
	if err := r.Err(); err != nil {
		msg := semconv.ExceptionMessageKey.String(err.Error())
		if slices.Contains(l.allow.Keys, msg.Key) && l.allow.Value(err.Error()) {
			out.AddAttributes(msg)
		}
	}
	l.inner.Emit(ctx, out)
}

// passes reports whether every string in v, map keys included, passes allow.Value.
func passes(allow Allow, v attribute.Value) bool {
	switch v.Type() {
	case attribute.STRING:
		return allow.Value(v.AsString())
	case attribute.STRINGSLICE:
		for _, s := range v.AsStringSlice() {
			if !allow.Value(s) {
				return false
			}
		}
	case attribute.SLICE:
		for _, x := range v.AsSlice() {
			if !passes(allow, x) {
				return false
			}
		}
	case attribute.MAP:
		for _, kv := range v.AsMap() {
			if !allow.Value(string(kv.Key)) || !passes(allow, kv.Value) {
				return false
			}
		}
	}
	return true
}
