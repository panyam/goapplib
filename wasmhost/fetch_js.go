//go:build js && wasm

package wasmhost

import (
	"context"
	"fmt"
	"syscall/js"
)

// Fetch GETs url with the browser's fetch and returns the body. A status outside 200-299 is an
// error naming the status. Ending ctx aborts the fetch.
//
// Fetch waits on the browser, so call it from a handler's goroutine, never from a js.FuncOf
// callback, where it would deadlock the worker. It links no net/http, so a worker that fetches
// stays as small as one that doesn't.
func Fetch(ctx context.Context, url string) ([]byte, error) {
	g := js.Global()
	ctl := g.Get("AbortController").New()
	stop := context.AfterFunc(ctx, func() { ctl.Call("abort") })
	defer stop()
	opts := g.Get("Object").New()
	opts.Set("signal", ctl.Get("signal"))
	res, err := awaitJS(ctx, "fetch", g.Call("fetch", url, opts))
	if err != nil {
		return nil, err
	}
	if !res.Get("ok").Bool() {
		return nil, fmt.Errorf("wasmhost: fetch %s: status %d", url, res.Get("status").Int())
	}
	buf, err := awaitJS(ctx, "fetch", res.Call("arrayBuffer"))
	if err != nil {
		return nil, err
	}
	return bytesFromJS(buf)
}
