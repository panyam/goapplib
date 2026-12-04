//go:build js && wasm

// A worker that uses only wasmhost's own Handler. deps_test.go checks that it links no net/http.
package main

import (
	"context"

	"github.com/panyam/goapplib/wasmhost"
)

func main() {
	wasmhost.Serve("nohttp", wasmhost.HandlerFunc(func(_ context.Context, w wasmhost.ResponseWriter, req *wasmhost.Request) {
		w.Header().Set("content-type", "text/plain")
		w.Write([]byte(req.Method + " " + req.URL))
	}))
}
