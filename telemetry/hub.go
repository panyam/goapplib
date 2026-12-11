package telemetry

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// hubQueue is how many bodies may wait for the upstream before the hub drops them.
const hubQueue = 256

// Upstream is a collector a Hub forwards every body to, such as a customer's Datadog collector.
type Upstream struct {
	// URL is the collector's OTLP/HTTP base URL. Bodies go to /v1/metrics or /v1/traces under it.
	URL string
	// Header is added to each forwarded post, for a collector that wants an API key.
	Header http.Header
	// Client posts the bodies. Nil means a client with a 10 second timeout.
	Client *http.Client
}

// Hub is an OTLP/HTTP receiver that every pod of a deployment pushes to. It sends each body it
// receives to the clients of its Tap, so one tap shows every pod, and forwards the body unchanged
// to an Upstream when one is set.
//
// A hub passes on bytes each app's own telemetry already made safe, so it checks no allowlist.
// It takes OTLP protobuf only, plain or gzipped, and answers JSON with 415. It answers a pod 200
// once the tap has the body, without waiting for the upstream. A body the upstream can't take is
// lost, and UpstreamDropped counts it with the bodies dropped while the queue was full.
type Hub struct {
	tap      *Tap
	up       Upstream
	queue    chan forward
	posted   atomic.Int64
	upFailed atomic.Int64
}

type forward struct {
	path     string
	encoding string
	body     []byte
}

// NewHub returns a Hub that sends to tap, and to up when up.URL is set. Call Run to forward to the
// upstream.
func NewHub(tap *Tap, up Upstream) *Hub {
	if up.Client == nil {
		up.Client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Hub{tap: tap, up: up, queue: make(chan forward, hubQueue)}
}

// Forwarded counts the bodies the upstream took with a 2xx.
func (h *Hub) Forwarded() int64 { return h.posted.Load() }

// UpstreamDropped counts the bodies the upstream refused or never got.
func (h *Hub) UpstreamDropped() int64 { return h.upFailed.Load() }

// ServeHTTP takes a POST to /v1/metrics or /v1/traces.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var kind byte
	switch r.URL.Path {
	case "/v1/metrics":
		kind = FrameMetrics
	case "/v1/traces":
		kind = FrameTraces
	default:
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST an OTLP body", http.StatusMethodNotAllowed)
		return
	}
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/x-protobuf" {
		http.Error(w, "the hub takes OTLP protobuf, not "+ct, http.StatusUnsupportedMediaType)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxFrame+1))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(raw) > maxFrame {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	body := raw
	encoding := r.Header.Get("Content-Encoding")
	switch encoding {
	case "", "identity":
	case "gzip":
		if body, err = gunzip(raw); err != nil {
			http.Error(w, "a gzip body that doesn't unzip: "+err.Error(), http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "the hub takes gzip or no encoding, not "+encoding, http.StatusUnsupportedMediaType)
		return
	}
	h.tap.send(kind, body)
	if h.up.URL != "" {
		select {
		case h.queue <- forward{r.URL.Path, encoding, raw}:
		default:
			h.upFailed.Add(1)
		}
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusOK)
}

func gunzip(b []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	out, err := io.ReadAll(io.LimitReader(z, maxFrame+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxFrame {
		return nil, io.ErrShortBuffer
	}
	return out, nil
}

// Run forwards queued bodies to the upstream until ctx ends. It returns at once when no upstream
// is set.
func (h *Hub) Run(ctx context.Context) {
	if h.up.URL == "" {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-h.queue:
			if h.post(ctx, f) {
				h.posted.Add(1)
			} else {
				h.upFailed.Add(1)
			}
		}
	}
}

func (h *Hub) post(ctx context.Context, f forward) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.up.URL, "/")+f.path, bytes.NewReader(f.body))
	if err != nil {
		return false
	}
	for k, vs := range h.up.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	if f.encoding != "" {
		req.Header.Set("Content-Encoding", f.encoding)
	}
	resp, err := h.up.Client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode/100 == 2
}
