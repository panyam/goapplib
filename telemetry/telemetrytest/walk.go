// Package telemetrytest checks what an app's telemetry exports against what the app allows, so an
// app can prove its metrics and spans name nothing they must not, such as a user's file or a
// customer's data.
package telemetrytest

import (
	"fmt"
	"slices"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Allow says what an app's telemetry may carry.
type Allow struct {
	// Keys are the attribute keys allowed on a metric point, a span or an event.
	Keys []attribute.Key
	// Value reports whether a string may appear as a string attribute's value, a span's name, an
	// event's name or a span's status description. Every such string goes through it. Metric
	// names and numeric values do not.
	Value func(string) bool
}

// Walked is what Walk read and found.
type Walked struct {
	// Points, Spans and Events count what the walk read. A test checks them, so a walk over
	// nothing doesn't pass by default.
	Points, Spans, Events int
	// Problems describe each key and string the walk refused, one per line, naming where it was.
	Problems []string
}

// Walk reads every metric point in rm, and every span and span event in spans, against allow. A
// test gets rm from an sdkmetric.ManualReader and spans from a tracetest.SpanRecorder, and reports
// each of Walked.Problems with t.Error. Walk refuses a metric of a data type it can't read rather
// than skip it.
func Walk(rm metricdata.ResourceMetrics, spans []sdktrace.ReadOnlySpan, allow Allow) Walked {
	var w Walked
	for _, sm := range rm.ScopeMetrics {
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
	for _, s := range spans {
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
		if a.Value.Type() == attribute.STRING && !allow.Value(a.Value.AsString()) {
			w.Problems = append(w.Problems, fmt.Sprintf("%s: %s = %q", where, a.Key, a.Value.AsString()))
		}
		if a.Value.Type() == attribute.STRINGSLICE {
			for _, v := range a.Value.AsStringSlice() {
				if !allow.Value(v) {
					w.Problems = append(w.Problems, fmt.Sprintf("%s: %s holds %q", where, a.Key, v))
				}
			}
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
