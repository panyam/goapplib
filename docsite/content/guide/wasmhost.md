---
title: "Go handlers in a Web Worker"
description: "wasmhost runs an app's own HTTP or Connect handlers as wasm in a Web Worker, so the page's clients get their answers without a round trip."
---

Some apps have a service that's mostly a function of files the user already has in the browser, like a design they dropped in, a project folder or a document. Sending those files to a server costs a round trip on every question about them. Sometimes the files aren't allowed to leave the machine at all. wasmhost takes the service's Go handlers, the ones the server already runs, and runs them as wasm inside a Web Worker. The page's generated clients talk to the worker through a fetch that never touches the network, and they can't tell it from the server.

This is how agni's in-browser engine works, and it's what the demo below is running.

{{ demo "wasmhost-files" 400 }}

The demo is `exercise/wasmhost`'s `FilesService`, a two-method Connect service. `ReadFile` reads a file the page mounted, and `Spin` keeps the worker busy for as long as you ask. On load it runs each step once and checks it; the buttons are there to poke at it afterwards.

## When it fits

It fits when the work is a pure function of inputs the page can hand over, the user would otherwise wait on a server for it, and the Go code already exists. It doesn't fit when the answer needs the server's data, or when the download matters more than the round trips.

A Go wasm build is big. The demo's is 15 MB, about 3.5 MB gzipped, and nearly all of it is protobuf, connect-go and `net/http`, which is pretty much what any Go Connect service compiles to. A service that speaks plain JSON comes out at about half that (the state demo on the [next page]({{.Site.PathPrefix}}/guide/wasmhost-state/) is 1.9 MB gzipped). A page downloads it once and the browser caches it after that, but it's still a few seconds on a slow phone. [Without net/http](#without-nethttp) covers a worker that drops `net/http` altogether.

## The pieces

There are two programs, one Go and one TypeScript, plus three files the page has to serve.

The Go side is a `main` built with `GOOS=js GOARCH=wasm`. It hands its handler to wasmhost and never returns. The namespace (`"files"` here) is the global name its exports go under, and the page has to use the same one. `FilesService` is a connect-go `http.Handler`, so `httphost.Handler` wraps it:

```go
//go:build js && wasm

package main

import (
	"github.com/panyam/goapplib/exercise/wasmhost/service"
	"github.com/panyam/goapplib/wasmhost"
	"github.com/panyam/goapplib/wasmhost/httphost"
)

func main() {
	h := wasmhost.New("files")
	h.Serve(httphost.Handler(service.Handler(h.Root())))
}
```

A handler that doesn't read the mounted files can skip the `Host` and call `httphost.Serve("files", handler)`.

The page serves three files next to its own script:

- **The wasm**, from `GOOS=js GOARCH=wasm go build -o app.wasm ./wasm`. For a release build, `-trimpath -ldflags="-s -w"` drops the build paths and the symbol table, though only about half a MB of the demo's 15.
- **`wasm_exec.js`**, Go's loader, from `$(go env GOROOT)/lib/wasm/`. It has to come from the same Go toolchain that built the wasm, since the two talk through a private ABI that changes between Go versions.
- **`worker.js`**, from the npm package as `@panyam/tsappkit/wasmhost/worker.js`, prebuilt as a classic script (it loads `wasm_exec.js` with `importScripts`, which a module worker can't do). Copy it beside your bundle, as agni's build does with `copyFileSync(require.resolve("@panyam/tsappkit/wasmhost/worker.js"), ...)`.

The worker and the client code have to come from the same tsappkit version, so ship them together. We learned that one the hard way. The v0.2.0 worker treated a request kind it didn't know as an unmount, and a newer page's `addFiles`, sent to a cached old worker, quietly unmounted the files.

Put a version on each URL (a content hash works well) if anything caches them. This site does, because GitHub Pages caches for ten minutes, and a stale `wasm_exec.js` next to a new wasm fails with errors that point nowhere useful.

## Talking to it

The page side is `@panyam/tsappkit/wasmhost`. `startWorker` starts the worker and resolves once the Go program is up:

```ts
import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { mountFiles, startWorker, workerFetch } from "@panyam/tsappkit/wasmhost";

const worker = await startWorker({ worker: "worker.js", wasm: "app.wasm", exec: "wasm_exec.js", ns: "files" });
await mountFiles(worker, "docs", { "hello.txt": new TextEncoder().encode("hello") });

const client = createClient(FilesService, createConnectTransport({ baseUrl: location.origin, fetch: workerFetch(worker) }));
const res = await client.readFile({ path: "docs/hello.txt" });
```

`wasm` takes a URL, or a module the page compiled with `compileWasm`. A page that starts more than one worker should compile once and pass the module to each, as [the state guide]({{.Site.PathPrefix}}/guide/wasmhost-state/#one-compile-for-every-worker) shows.

`workerFetch(worker)` is a fetch, so anything that takes one works. Connect isn't required, either. A plain HTTP handler works the same way, with calls like `fetch(location.origin + "/path")` going through it. Only the path and query reach the worker, so `baseUrl` can be any absolute URL.

**Files go in before the request asks for them.** `mountFiles(worker, name, files)` replaces the mount `name`, and `addFiles` adds to it, keeping what's there. The handler sees every mount as a top-level directory of one `fs.FS`, `Host.Root()`, so mount `"docs"` holding `"hello.txt"` reads as `"docs/hello.txt"`. The rule exists because `fs.FS` is synchronous and every way a browser has of getting bytes is asynchronous, so a handler can't go and fetch a file halfway through a request.

The buffers are transferred to the worker rather than copied, so each `Uint8Array` is empty on the page afterwards; copy anything the page still needs first.

For files the user drops on the page, `filesFromDrop(event.dataTransfer)` reads dropped files and folders into the shape `mountFiles` takes, and `filesFromFileList` does the same for an `<input type="file">`. Try dropping a folder on the demo above.

`workerMemory(worker)` reports how much wasm memory the worker holds. Wasm memory grows and never shrinks, so that's the peak so far, which is worth checking before handing a phone a bigger job. `workerStats(worker, { gc })` adds the Go heap inside it (`heap.heapAlloc` and friends, from `runtime.MemStats`), and with `gc: true` it collects first, so `heapAlloc` is what the worker holds live. The lanes guide uses it to decide whether replacing a worker gets memory back.

## Fixed handlers and rebuilt ones

`Host.Serve(handler)` (or `Host.Handle` and `Host.Export`, for a custom main) gives the host one handler for good. That handler reads the live `Root`, so it sees each mount change on its next read. That suits a handler that opens files per request.

Some handlers read everything when they're made: a parser that loads a whole project, a template set. For those, `wasmhost.ServeRebuild(ns, build)` calls `build(root)` once at the start and again after every mount change, and serves whatever the latest build returned. A build that fails makes requests fail with its error until a later one succeeds. `httphost.ServeRebuild` takes a build that returns an `http.Handler`, and `httphost.Build` wraps one for `Host.Rebuild`.

## Without net/http

Importing `net/http` adds about 1.7 MB of wasm, even when nothing calls it. sdl measured its worker at 26 MB raw, and `net/http` with connect-go made up 3.6 MB of that (sdl#127). The `wasmhost` package doesn't import `net/http`. A worker pays for it only by importing `httphost`, or by importing something else that does.

`wasmhost.Handler` is the handler type `Host` serves. Its request has the method, the URL path and query, a `Header` map and the body. `httphost.Handler` turns an `http.Handler` into one. An app that wants the smaller worker writes the handler itself:

```go
wasmhost.Serve("files", wasmhost.HandlerFunc(func(ctx context.Context, w wasmhost.ResponseWriter, req *wasmhost.Request) {
	switch req.Path() {
	case "/files.v1.FilesService/ReadFile":
		w.Header().Set("content-type", "application/json")
		w.Write(readFile(req.Body))
	default:
		w.WriteHeader(404)
	}
}))
```

`Header` keys are lowercase, as they are in fetch's `Headers`. `Get` and `Set` lowercase the key they're given, so `req.Header.Get("Content-Type")` works, and `req.Header["content-type"]` reads the map directly. `ResponseWriter.Flush` streams the way `http.Flusher` does. A Connect client still works against such a handler, as long as the handler speaks Connect's wire format: a unary call is a POST of the proto or JSON message, and a server stream is enveloped messages, flushed one at a time.

A handler that needs to fetch a URL can call `wasmhost.Fetch(ctx, url)`, which uses the browser's `fetch` and links no `net/http`. It waits on the browser, so call it from the handler, never from a `js.FuncOf` callback. Ending `ctx` aborts the fetch.

## Testing it natively

`Host` doesn't need a browser. `wasmhost.New`, `Mount`, `Handle` and `Do` all run in a normal `go test`, so a service's tests can mount files and send requests in-process:

```go
h := wasmhost.New("files")
h.Handle(httphost.Handler(service.Handler(h.Root())))
_ = h.Mount("docs", map[string][]byte{"hello.txt": []byte("hello")})
hdr := wasmhost.Header{"content-type": {"application/json"}}
res, err := h.Do(ctx, wasmhost.Request{Method: "POST", URL: "/files.v1.FilesService/ReadFile", Header: hdr, Body: body})
```

`Do` buffers the response. `DoStream` hands each `Flush` to a callback as it happens, which is how the browser side streams (see the [next page]({{.Site.PathPrefix}}/guide/wasmhost-state/)). `exercise/wasmhost/service/service_test.go` is a full example, and goapplib's own `make wasm-test` runs the wasmhost tests as wasm under Node.

## Gotchas

- **Exports never block.** Each function the Go side exports copies its arguments and does its work on a goroutine, returning a Promise. Work done inside a `js.FuncOf` callback hangs the moment it waits on JS (a fetch, a timer, the cache). It hangs rather than failing, too, so it's a pretty confusing bug to chase. If you write your own exports, do the same.
- **Under Node, await each Promise as soon as you create it.** Node ends the process on a rejection that has no handler yet, so a wasm test that builds several rejected Promises and awaits them later crashes the test binary.
- **A Go loop that never yields keeps the worker to itself.** The page stays responsive (that's the point of the worker), but a second request to the same worker waits until the first one returns. The [next page]({{.Site.PathPrefix}}/guide/wasmhost-state/) covers lanes, which give long jobs their own worker.
