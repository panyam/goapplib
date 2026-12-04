//go:build js && wasm

package httphost

import (
	"io/fs"
	"net/http"

	"github.com/panyam/goapplib/wasmhost"
)

// Serve is wasmhost.Serve for an http.Handler. It never returns.
func Serve(ns string, h http.Handler) {
	wasmhost.Serve(ns, Handler(h))
}

// ServeRebuild is wasmhost.ServeRebuild for a build function that returns an http.Handler. It
// never returns.
func ServeRebuild(ns string, build func(root fs.FS) (http.Handler, error)) {
	wasmhost.ServeRebuild(ns, Build(build))
}
