// Package compress compresses bytes for a Content-Encoding, with a fixed number of workers that each
// reuse one encoder (#314).
//
// Say a server keeps a brotli copy of each of 30 parts of a 40 MB board. A brotli encoder at quality
// 5 with its default window sets up about 40 MB for a large input. A fresh encoder per copy, four at
// once, made agni's server allocate 2.4 GB for the copies and lifted its peak from 443 to about 670
// MiB (agni issue 2258). A Stage holds at most its workers' encoders, however many callers send it
// work, and a worker drops its encoder once no job has come for a while, so an idle Stage holds none.
package compress

import (
	"compress/gzip"
	"io"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// A Writer compresses what is written to it into the writer it was made or last Reset with. Close
// flushes the compressed stream. Reset starts a new, independent stream into another writer, and
// keeps the buffers the encoder already set up, so a reused Writer allocates little per stream.
// brotli's, zstd's and gzip's writers all satisfy it.
type Writer interface {
	io.WriteCloser
	Reset(dst io.Writer)
}

// An Encoder compresses for one Content-Encoding, with its settings fixed. The settings set one
// encoder's memory, so a Stage's footprint is its workers times the largest Encoder's.
type Encoder struct {
	// Name is the Content-Encoding token, such as "br".
	Name string
	// NewWriter returns a Writer that compresses into dst. A Stage calls it once per worker and
	// reuses the Writer through Reset.
	NewWriter func(dst io.Writer) (Writer, error)
}

// Brotli compresses at quality, from 0 to 11, with a sliding window of 2^lgwin bytes, from 10 to 24.
// An lgwin of 0 lets brotli pick from quality, which is 22 (4 MB) at quality 2 and above. A smaller
// window takes less memory and gives a bigger copy. agni measured quality 5 on a 7.5 MB answer at 2.5
// MB in 168 ms, and quality 9 at the same size in 644 ms, both with the default window.
func Brotli(quality, lgwin int) Encoder {
	return Encoder{Name: "br", NewWriter: func(dst io.Writer) (Writer, error) {
		return brotli.NewWriterOptions(dst, brotli.WriterOptions{Quality: quality, LGWin: lgwin}), nil
	}}
}

// Zstd compresses at level, on zstd's own scale from 1 to 22. klauspost/compress maps it to the
// nearest of its four speeds.
func Zstd(level int) Encoder {
	return Encoder{Name: "zstd", NewWriter: func(dst io.Writer) (Writer, error) {
		return zstd.NewWriter(dst, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(level)))
	}}
}

// Gzip compresses at level, as compress/gzip takes it.
func Gzip(level int) Encoder {
	return Encoder{Name: "gzip", NewWriter: func(dst io.Writer) (Writer, error) {
		return gzip.NewWriterLevel(dst, level)
	}}
}
