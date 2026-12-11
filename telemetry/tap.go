package telemetry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// tapQueue is how many frames a client may fall behind by before frames to it are dropped.
const tapQueue = 64

// keepaliveEvery is how often a quiet stream gets a keepalive frame. A test shortens it.
var keepaliveEvery = 15 * time.Second

// Tap streams an app's metric exports, span batches and log batches to every client connected to
// its Handler. With no client connected, its span processor drops each span unbatched, its log
// processor reports itself disabled so a logger skips building the record, and its metric exporter
// skips each export. An app does no tap work until someone connects. A client that reads too
// slowly loses frames, counted in Dropped, rather than growing a buffer.
type Tap struct {
	mu      sync.Mutex
	clients map[chan frame]bool
	dropped atomic.Int64
	// posts counts the bodies the exporters encoded, for a test.
	posts atomic.Int64
}

type frame struct {
	kind byte
	body []byte
}

// NewTap returns a Tap with no client connected. Pass it to Start in Outlets.Tap, and serve its
// Handler with Serve or on a mux of the app's own.
func NewTap() *Tap { return &Tap{clients: map[chan frame]bool{}} }

// Connected reports whether a client is reading the tap.
func (t *Tap) Connected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.clients) > 0
}

// Dropped counts the frames dropped because a client fell 64 frames behind.
func (t *Tap) Dropped() int64 { return t.dropped.Load() }

func (t *Tap) send(kind byte, body []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for c := range t.clients {
		select {
		case c <- frame{kind, body}:
		default:
			t.dropped.Add(1)
		}
	}
}

// Handler streams frames to a client that GETs it, until the client disconnects or ctx ends. It
// sends a keepalive frame after 15 seconds with nothing else to send. It answers any other method
// with 405.
func (t *Tap) Handler(ctx context.Context) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET the tap", http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "this server cannot stream", http.StatusInternalServerError)
			return
		}
		c := make(chan frame, tapQueue)
		t.mu.Lock()
		t.clients[c] = true
		t.mu.Unlock()
		defer func() {
			t.mu.Lock()
			delete(t.clients, c)
			t.mu.Unlock()
		}()
		w.Header().Set("Content-Type", TapContentType)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()
		tick := time.NewTicker(keepaliveEvery)
		defer tick.Stop()
		for {
			var f frame
			select {
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			case f = <-c:
			case <-tick.C:
				f = frame{kind: FrameKeepalive}
			}
			if err := WriteFrame(w, f.kind, f.body); err != nil {
				return
			}
			flusher.Flush()
		}
	})
}

// RoundTrip takes an OTLP/HTTP exporter's post and sends its body to the connected clients. The
// tap's frames are then the bodies an exporter would send a collector, encoded by the OpenTelemetry
// exporters themselves. It takes posts to /v1/metrics, /v1/traces and /v1/logs, and errors on any
// other path.
func (t *Tap) RoundTrip(req *http.Request) (*http.Response, error) {
	t.posts.Add(1)
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	kind, ok := frameKind(req.URL.Path)
	if !ok {
		return nil, fmt.Errorf("telemetry: the tap takes /v1/metrics, /v1/traces and /v1/logs, not %s", req.URL.Path)
	}
	t.send(kind, body)
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header:  http.Header{"Content-Type": {"application/x-protobuf"}},
		Body:    io.NopCloser(bytes.NewReader(nil)),
		Request: req,
	}, nil
}

// tapOutlets are the tap's metric reader, span processor and log processor.
type tapOutlets struct {
	metrics sdkmetric.Reader
	spans   sdktrace.SpanProcessor
	logs    sdklog.Processor
}

// outlets builds the tap's reader and processors. The exporters post to a host that names no
// network, and the tap answers them in process.
func (t *Tap) outlets(ctx context.Context, interval time.Duration) (tapOutlets, error) {
	client := &http.Client{Transport: t}
	mexp, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpoint("tap.invalid"), otlpmetrichttp.WithInsecure(),
		otlpmetrichttp.WithHTTPClient(client), otlpmetrichttp.WithCompression(otlpmetrichttp.NoCompression))
	if err != nil {
		return tapOutlets{}, err
	}
	texp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpoint("tap.invalid"), otlptracehttp.WithInsecure(),
		otlptracehttp.WithHTTPClient(client), otlptracehttp.WithCompression(otlptracehttp.NoCompression))
	if err != nil {
		return tapOutlets{}, errors.Join(err, mexp.Shutdown(ctx))
	}
	lexp, err := otlploghttp.New(ctx, otlploghttp.WithEndpoint("tap.invalid"), otlploghttp.WithInsecure(),
		otlploghttp.WithHTTPClient(client), otlploghttp.WithCompression(otlploghttp.NoCompression))
	if err != nil {
		return tapOutlets{}, errors.Join(err, mexp.Shutdown(ctx), texp.Shutdown(ctx))
	}
	var opts []sdkmetric.PeriodicReaderOption
	if interval > 0 {
		opts = append(opts, sdkmetric.WithInterval(interval))
	}
	return tapOutlets{
		metrics: sdkmetric.NewPeriodicReader(tapMetrics{mexp, t}, opts...),
		spans:   tapSpans{sdktrace.NewBatchSpanProcessor(texp), t},
		logs:    tapLogs{sdklog.NewBatchProcessor(lexp), t},
	}, nil
}

// tapMetrics skips an export while no client reads the tap.
type tapMetrics struct {
	sdkmetric.Exporter
	tap *Tap
}

func (m tapMetrics) Export(ctx context.Context, rm *metricdata.ResourceMetrics) error {
	if !m.tap.Connected() {
		return nil
	}
	return m.Exporter.Export(ctx, rm)
}

// tapSpans drops an ended span, unbatched, while no client reads the tap.
type tapSpans struct {
	sdktrace.SpanProcessor
	tap *Tap
}

func (p tapSpans) OnEnd(s sdktrace.ReadOnlySpan) {
	if p.tap.Connected() {
		p.SpanProcessor.OnEnd(s)
	}
}

// tapLogs reports itself disabled, and drops a record unbatched, while no client reads the tap.
type tapLogs struct {
	sdklog.Processor
	tap *Tap
}

func (p tapLogs) Enabled(ctx context.Context, param sdklog.EnabledParameters) bool {
	return p.tap.Connected() && p.Processor.Enabled(ctx, param)
}

func (p tapLogs) OnEmit(ctx context.Context, r *sdklog.Record) error {
	if !p.tap.Connected() {
		return nil
	}
	return p.Processor.OnEmit(ctx, r)
}
