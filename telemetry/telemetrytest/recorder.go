package telemetrytest

import (
	"context"
	"sync"

	sdklog "go.opentelemetry.io/otel/sdk/log"
)

// LogRecorder is a log processor that keeps a copy of every record, for Walk. Pass it to
// sdklog.NewLoggerProvider with sdklog.WithProcessor. It is safe for concurrent use.
type LogRecorder struct {
	mu      sync.Mutex
	records []sdklog.Record
}

// Records returns copies of the records emitted so far, in order.
func (r *LogRecorder) Records() []sdklog.Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sdklog.Record(nil), r.records...)
}

// Enabled reports true for every record.
func (r *LogRecorder) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }

// OnEmit keeps a copy of rec.
func (r *LogRecorder) OnEmit(_ context.Context, rec *sdklog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec.Clone())
	return nil
}

// Shutdown does nothing; the records stay readable.
func (r *LogRecorder) Shutdown(context.Context) error { return nil }

// ForceFlush does nothing, since OnEmit keeps each record at once.
func (r *LogRecorder) ForceFlush(context.Context) error { return nil }
