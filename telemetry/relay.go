package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrNotATap means the server answered the tap's path with something other than a tap's stream:
// a status other than 200, or a Content-Type other than TapContentType. Relay returns it rather
// than retry, since retrying won't change it.
var ErrNotATap = errors.New("not a telemetry tap")

// Relay reads the tap at server's TapPath, and posts each metrics or traces frame to the OTLP/HTTP
// collector at to, as /v1/metrics or /v1/traces under it. When the stream ends it reconnects,
// waiting a second, then twice as long after each failure, up to half a minute. It returns nil when
// ctx ends, and an error wrapping ErrNotATap when server isn't a tap.
//
// A frame the collector refuses or can't take is lost, and the stream goes on. client is
// http.DefaultClient when nil. connected hears each connection as it opens, and posted each frame a
// collector took with a 2xx; either may be nil.
func Relay(ctx context.Context, server, to string, client *http.Client, connected func(), posted func(kind byte)) error {
	if client == nil {
		client = http.DefaultClient
	}
	tapURL := strings.TrimRight(server, "/") + TapPath
	collector := strings.TrimRight(to, "/")
	wait := time.Second
	for {
		err := relayOnce(ctx, client, tapURL, collector, func() {
			wait = time.Second
			if connected != nil {
				connected()
			}
		}, posted)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrNotATap) {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		wait = min(2*wait, 30*time.Second)
	}
}

func relayOnce(ctx context.Context, client *http.Client, tapURL, collector string, connected func(), posted func(byte)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tapURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != TapContentType {
		return fmt.Errorf("%s answered %s, %q: %w", tapURL, resp.Status, resp.Header.Get("Content-Type"), ErrNotATap)
	}
	connected()
	r := bufio.NewReader(resp.Body)
	for {
		kind, body, err := ReadFrame(r)
		if err != nil {
			return err
		}
		var path string
		switch kind {
		case FrameMetrics:
			path = "/v1/metrics"
		case FrameTraces:
			path = "/v1/traces"
		default:
			continue
		}
		post, err := http.NewRequestWithContext(ctx, http.MethodPost, collector+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		post.Header.Set("Content-Type", "application/x-protobuf")
		presp, err := client.Do(post)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, presp.Body)
		presp.Body.Close()
		if presp.StatusCode/100 == 2 && posted != nil {
			posted(kind)
		}
	}
}
