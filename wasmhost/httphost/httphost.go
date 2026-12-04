// Package httphost serves an http.Handler, such as a connect-go handler, from a wasmhost worker.
//
// wasmhost links no net/http, and this package links it on purpose. A worker that imports httphost
// pays about 1.7 MB of wasm for net/http, and one that writes a wasmhost.Handler doesn't.
package httphost

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"

	"github.com/panyam/goapplib/wasmhost"
)

// Handler wraps h as a wasmhost.Handler. h gets an *http.Request carrying ctx, the page's method,
// URL, headers and body, and a ResponseWriter that also implements http.Flusher, so a streaming
// handler's Flush reaches the page as it does under wasmhost.Host.DoStream.
//
// A method or URL that net/http can't parse answers 400 with the parse error as the body.
func Handler(h http.Handler) wasmhost.Handler {
	return wasmhost.HandlerFunc(func(ctx context.Context, w wasmhost.ResponseWriter, req *wasmhost.Request) {
		r, err := http.NewRequestWithContext(ctx, req.Method, req.URL, bytes.NewReader(req.Body))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(err.Error()))
			return
		}
		r.RequestURI = req.URL
		r.ContentLength = int64(len(req.Body))
		for k, vs := range req.Header {
			for _, v := range vs {
				r.Header.Add(k, v)
			}
		}
		hw := &writer{w: w, header: http.Header{}}
		defer hw.copyHeader()
		h.ServeHTTP(hw, r)
	})
}

// Build wraps a build function for wasmhost.Host.Rebuild, wrapping each handler it returns with
// Handler.
func Build(build func(root fs.FS) (http.Handler, error)) func(root fs.FS) (wasmhost.Handler, error) {
	return func(root fs.FS) (wasmhost.Handler, error) {
		h, err := build(root)
		if err != nil {
			return nil, err
		}
		return Handler(h), nil
	}
}

// writer is the http.ResponseWriter an http.Handler writes to. Its http.Header is copied into the
// wasmhost writer's Header before each write and flush, and once more when the handler returns,
// so the final Response carries the header as the handler left it.
type writer struct {
	w      wasmhost.ResponseWriter
	header http.Header
}

func (x *writer) Header() http.Header { return x.header }

func (x *writer) WriteHeader(status int) {
	x.copyHeader()
	x.w.WriteHeader(status)
}

func (x *writer) Write(b []byte) (int, error) {
	x.copyHeader()
	return x.w.Write(b)
}

func (x *writer) Flush() {
	x.copyHeader()
	x.w.Flush()
}

func (x *writer) copyHeader() {
	out := x.w.Header()
	clear(out)
	for k, vs := range x.header {
		for _, v := range vs {
			out.Add(k, v)
		}
	}
}
