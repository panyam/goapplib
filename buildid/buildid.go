// Package buildid names the build a binary came from, so a server, its wasm worker and the pages
// they answer can tell whether they agree (#281, #282).
//
// Say a server builds a seed for a worker, or a page gets answers from two servers mid-deploy.
// Each side needs to know which build it is talking to. A Makefile stamps one id into every
// binary it builds, the server and the wasm alike, with the linker:
//
//	BUILD_ID := $(shell git rev-parse --short=12 HEAD)$(shell git diff --quiet HEAD || git diff HEAD | sha256sum | cut -c1-8 | sed 's/^/+/')
//	LDFLAGS  := -X github.com/panyam/goapplib/buildid.stamped=$(BUILD_ID)
//	go build -ldflags "$(LDFLAGS)" ./cmd/server
//	GOOS=js GOARCH=wasm go build -ldflags "$(LDFLAGS)" -o web/app.wasm ./cmd/worker
//
// The id then names the commit and, for a dirty tree, a hash of the uncommitted changes. That way
// two developers' dirty builds of one commit get different ids.
package buildid

import "runtime/debug"

// stamped is set at link time with -X github.com/panyam/goapplib/buildid.stamped=<id>.
var stamped string

// ID returns this binary's build id. A stamped id wins. Without one, it's the VCS revision Go
// recorded, but only for a build from a clean tree. A dirty or unknown build returns "", since two
// such builds could differ and still share a revision. Callers treat "" as "no build to name":
// wasmhost.ApplySeed refuses it, and goapplib.StampBuild sends no header.
func ID() string {
	bi, ok := debug.ReadBuildInfo()
	return resolve(stamped, bi, ok)
}

func resolve(stamped string, bi *debug.BuildInfo, ok bool) string {
	if stamped != "" {
		return stamped
	}
	if !ok || bi == nil {
		return ""
	}
	var rev string
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				return ""
			}
		}
	}
	return rev
}
