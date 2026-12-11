// Package telemetrytest checks what an app's telemetry exports against what the app allows, so an
// app can prove its metrics, spans and logs name nothing they must not, such as a user's file or
// a customer's data.
package telemetrytest

import (
	"fmt"
	"slices"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Allow says what an app's telemetry may carry.
type Allow struct {
	// Keys are the attribute keys allowed on a metric point, a span, an event or a log record, and
	// in a log body that is a map.
	Keys []attribute.Key
	// Value reports whether a string may appear as a string attribute's value, a span's name, an
	// event's name, a span's status description, a log record's event name, or a
	// string anywhere in a log record's body. Every such string goes through it. Metric names, severities and
	// numeric values do not.
	Value func(string) bool
}

// Exported is what an app's telemetry produced in a test.
type Exported struct {
	// Metrics come from an sdkmetric.ManualReader's Collect.
	Metrics metricdata.ResourceMetrics
	// Spans come from a tracetest.SpanRecorder's Ended.
	Spans []sdktrace.ReadOnlySpan
	// Logs come from a LogRecorder's Records.
	Logs []sdklog.Record
}

// Walked is what Walk read and found.
type Walked struct {
	// Points, Spans, Events and Logs count what the walk read. A test checks them, so a walk over
	// nothing doesn't pass by default.
	Points, Spans, Events, Logs int
	// Problems describe each key and string the walk refused, one per line, naming where it was.
	Problems []string
}

// Walk reads every metric point, span, span event and log record in e against allow. A test reports
// each of Walked.Problems with t.Error. Walk refuses a metric of a data type it can't read rather
// than skip it.
func Walk(e Exported, allow Allow) Walked {
	var w Walked
	for _, sm := range e.Metrics.ScopeMetrics {
		for _, m := range sm.Metrics {
			sets, ok := pointSets(m.Data)
			if !ok {
				w.Problems = append(w.Problems, fmt.Sprintf("metric %s: data of type %T, which the walk can't read", m.Name, m.Data))
			}
			for _, s := range sets {
				w.Points++
				w.check(allow, "metric "+m.Name, nil, s.ToSlice())
			}
		}
	}
	for _, s := range e.Spans {
		w.Spans++
		where := "span " + s.Name()
		w.check(allow, "span", []string{s.Name()}, s.Attributes())
		if d := s.Status().Description; d != "" {
			w.check(allow, where+" status", []string{d}, nil)
		}
		for _, ev := range s.Events() {
			w.Events++
			w.check(allow, where+" event", []string{ev.Name}, ev.Attributes)
		}
	}
	for _, r := range e.Logs {
		w.Logs++
		var attrs []attribute.KeyValue
		r.WalkAttributes(func(kv attribute.KeyValue) bool {
			attrs = append(attrs, kv)
			return true
		})
		var names []string
		if n := r.EventName(); n != "" {
			names = append(names, n)
		}
		w.check(allow, "log", names, attrs)
		w.strings(allow, "log body", r.Body())
	}
	return w
}

func (w *Walked) check(allow Allow, where string, names []string, attrs []attribute.KeyValue) {
	for _, n := range names {
		if !allow.Value(n) {
			w.Problems = append(w.Problems, fmt.Sprintf("%s: name %q", where, n))
		}
	}
	for _, a := range attrs {
		if !slices.Contains(allow.Keys, a.Key) {
			w.Problems = append(w.Problems, fmt.Sprintf("%s: key %q", where, a.Key))
		}
		w.strings(allow, fmt.Sprintf("%s: %s", where, a.Key), a.Value)
	}
}

// strings checks every string in v against allow.Value: a string, each string of a slice, and
// each key and value of a map, at any depth.
func (w *Walked) strings(allow Allow, where string, v attribute.Value) {
	refuse := func(s string) {
		if !allow.Value(s) {
			w.Problems = append(w.Problems, fmt.Sprintf("%s holds %q", where, s))
		}
	}
	switch v.Type() {
	case attribute.STRING:
		refuse(v.AsString())
	case attribute.STRINGSLICE:
		for _, s := range v.AsStringSlice() {
			refuse(s)
		}
	case attribute.SLICE:
		for _, x := range v.AsSlice() {
			w.strings(allow, where, x)
		}
	case attribute.MAP:
		for _, kv := range v.AsMap() {
			refuse(string(kv.Key))
			w.strings(allow, where, kv.Value)
		}
	}
}

// pointSets returns the attribute set of each point in data, and false for a type it can't read.
func pointSets(data metricdata.Aggregation) ([]attribute.Set, bool) {
	switch d := data.(type) {
	case metricdata.Gauge[int64]:
		return sets(d.DataPoints), true
	case metricdata.Gauge[float64]:
		return sets(d.DataPoints), true
	case metricdata.Sum[int64]:
		return sets(d.DataPoints), true
	case metricdata.Sum[float64]:
		return sets(d.DataPoints), true
	case metricdata.Histogram[int64]:
		return histSets(d.DataPoints), true
	case metricdata.Histogram[float64]:
		return histSets(d.DataPoints), true
	case metricdata.ExponentialHistogram[int64]:
		return expSets(d.DataPoints), true
	case metricdata.ExponentialHistogram[float64]:
		return expSets(d.DataPoints), true
	}
	return nil, false
}

func sets[N int64 | float64](ps []metricdata.DataPoint[N]) []attribute.Set {
	out := make([]attribute.Set, len(ps))
	for i, p := range ps {
		out[i] = p.Attributes
	}
	return out
}

func histSets[N int64 | float64](ps []metricdata.HistogramDataPoint[N]) []attribute.Set {
	out := make([]attribute.Set, len(ps))
	for i, p := range ps {
		out[i] = p.Attributes
	}
	return out
}

func expSets[N int64 | float64](ps []metricdata.ExponentialHistogramDataPoint[N]) []attribute.Set {
	out := make([]attribute.Set, len(ps))
	for i, p := range ps {
		out[i] = p.Attributes
	}
	return out
}
