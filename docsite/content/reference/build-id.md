---
title: "Build ids"
description: "One id stamped into a server and its wasm build, sent on every answer, so a page can tell which build answered it and notice when two did."
---

Say a page gets answers from two servers in the middle of a deploy, or from a server and its own wasm worker built from another commit. Answers from different builds can disagree, and the page can't tell why unless it knows which build sent each one. Seeds have the same problem. A worker must not restore a cache built by different code ([A warm cache on the first visit]({{.Site.PathPrefix}}/guide/wasmhost-state/)). goapplib has three pieces for this (#281, #282).

## Stamping one id into every build

`buildid.ID()` returns the id the linker stamped into the binary. A Makefile stamps the same id into the server and the wasm:

```make
BUILD_ID := $(shell git rev-parse --short=12 HEAD)$(shell git diff --quiet HEAD || git diff HEAD | sha256sum | cut -c1-8 | sed 's/^/+/')
LDFLAGS  := -X github.com/panyam/goapplib/buildid.stamped=$(BUILD_ID)

server:
	go build -ldflags "$(LDFLAGS)" -o bin/server ./cmd/server
wasm:
	GOOS=js GOARCH=wasm go build -ldflags "$(LDFLAGS)" -o web/app.wasm ./cmd/worker
```

The id names the commit, and for a dirty tree a hash of the uncommitted changes, so two developers' dirty builds of one commit get different ids. Files git doesn't track yet don't count. On macOS without coreutils, `shasum -a 256` stands in for `sha256sum`.

Without a stamp, `ID()` falls back to the VCS revision Go records, but only for a clean tree. A dirty or unknown build gets `""`, which names no build. A worker with `""` takes no seed, and `StampBuild("")` sends no header.

## Sending it on every answer

`goapplib.StampBuild(id)` is a Connect interceptor that sets `X-Build-Id` (`goapplib.BuildHeader`) on every answer. That covers unary answers, the header of a streamed answer, and the metadata of a failed call. `goapplib.StampBuildHandler(id, next)` does the same for a plain `http.Handler`.

```go
path, h := webapiconnect.NewDesignServiceHandler(svc, connect.WithInterceptors(goapplib.StampBuild(buildid.ID())))
```

A wasm worker that serves Connect handlers with the same interceptor names its own build, so the page can tell its worker's answers from the server's. A page on another origin can read the header only if the server's CORS answer lists it in `Access-Control-Expose-Headers`.

## Noticing two builds on one page

tsappkit's `BuildWatch` records the build of each answer, and calls `onMixed` once when the page has seen a second one:

```ts
import { BuildWatch } from "@panyam/tsappkit";

const builds = new BuildWatch();
builds.onMixed(([a, b]) => toast(`This page got answers from two builds (${a} and ${b}). Reload to get one.`));
const transport = createConnectTransport({ baseUrl: "/api", interceptors: [builds.connectInterceptor()] });
```

`observe(response.headers)` records a plain fetch's answer. An answer with no header is skipped.
