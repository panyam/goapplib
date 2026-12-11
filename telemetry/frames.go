package telemetry

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
)

// TapPath is the path a Tap's Handler is served at, and the path Relay reads.
const TapPath = "/otel/tap"

// TapContentType is the Content-Type of a tap's stream. Relay refuses a server that answers with
// any other, since retrying would not change it.
const TapContentType = "application/x-otlp-frames"

// The frame kinds. A keepalive frame is empty, and keeps a proxy or a port-forward from closing an
// idle stream.
const (
	FrameMetrics   byte = 'm'
	FrameTraces    byte = 't'
	FrameLogs      byte = 'l'
	FrameKeepalive byte = 'k'
)

// framePaths maps each data frame's kind to the OTLP/HTTP path its body is posted to.
var framePaths = map[byte]string{FrameMetrics: "/v1/metrics", FrameTraces: "/v1/traces", FrameLogs: "/v1/logs"}

// frameKind returns the kind of frame for an OTLP/HTTP path, and false for a path it doesn't carry.
func frameKind(path string) (byte, bool) {
	for k, p := range framePaths {
		if strings.HasSuffix(path, p) {
			return k, true
		}
	}
	return 0, false
}

// maxFrame bounds one frame's body, so a broken stream can't ask ReadFrame for gigabytes.
const maxFrame = 64 << 20

// WriteFrame writes one frame of a tap's stream. It refuses a body over 64 MiB, as ReadFrame
// would.
func WriteFrame(w io.Writer, kind byte, body []byte) error {
	if len(body) > maxFrame {
		return fmt.Errorf("a tap frame of %d bytes, over the %d the stream allows", len(body), maxFrame)
	}
	var head [5]byte
	head[0] = kind
	binary.BigEndian.PutUint32(head[1:], uint32(len(body))) // #nosec G115 -- len(body) is at most maxFrame, checked above
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}

// ReadFrame reads one frame of a tap's stream. It returns io.EOF at a clean end of the stream, and
// an error for a frame over 64 MiB.
func ReadFrame(r *bufio.Reader) (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > maxFrame {
		return 0, nil, fmt.Errorf("a tap frame of %d bytes, over the %d the stream allows", n, maxFrame)
	}
	body = make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return head[0], body, nil
}
