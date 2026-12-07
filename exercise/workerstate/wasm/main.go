//go:build js && wasm

// The worker side of the worker-state exercise: the toy service as wasm, behind wasmhost. POST
// /seed restores a seed the server built (goapplib issue 281), under this build's id.
package main

import (
	"context"

	"github.com/panyam/goapplib/buildid"
	"github.com/panyam/goapplib/exercise/workerstate/service"
	"github.com/panyam/goapplib/wasmhost"
	"github.com/panyam/goapplib/wasmhost/httphost"
)

func main() {
	cache := wasmhost.BrowserCache()
	seed := wasmhost.SeedHandler(cache, buildid.ID())
	app := httphost.Handler((&service.Service{Cache: cache}).Handler())
	wasmhost.Serve("state", wasmhost.HandlerFunc(func(ctx context.Context, w wasmhost.ResponseWriter, req *wasmhost.Request) {
		if req.Path() == "/seed" {
			seed.ServeWasm(ctx, w, req)
			return
		}
		app.ServeWasm(ctx, w, req)
	}))
}
