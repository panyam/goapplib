---
title: "Compressed answers"
description: "Serving files precompressed with brotli, zstd or gzip, keeping immutable Connect answers compressed once with the strongest encoding a caller accepts, and bounding the encoders' memory with a compression stage."
---

Picture a page that loads a 25 MB `app.wasm`, then asks a Connect service for a board's 7.6 MB of layers. A build step can compress the wasm ahead of time. The layers can't be compressed until someone asks for them, but their URL names their content, so the bytes never change once they're built. goapplib has a piece for each case. Both came from agni (agni#2040, agni#2044, agni#2159).

## Precompressed files

`goapplib.PrecompressedFileServer(root, encodings...)` serves the files in `root` as `http.FileServer` does. A copy written beside a file goes out in the file's place when the request accepts its encoding:

| Encoding | Copy |
|---|---|
| `br` | `app.wasm.br` |
| `zstd` | `app.wasm.zst` |
| `gzip` | `app.wasm.gz` |

With no `encodings` it looks for all three in that order. The server's order wins over the browser's, and a `q=0` in Accept-Encoding refuses an encoding. Any file type can have a copy.

A copy older than its file is skipped, since it holds the file's old bytes. A build that rewrites `app.wasm` without rewriting `app.wasm.br` then sends the new file plain rather than the old copy. Write the copies after their files.

Every answer carries `Vary: Accept-Encoding` and the source file's Content-Type. A copy of a file whose type Go's `mime` package doesn't know goes out as `application/octet-stream`. Every answer also has a strong ETag, a hash of the bytes sent, so a reload gets a 304.

`PrecompressedFileServer` sets no Cache-Control. Versioned asset URLs want `immutable`, and unversioned ones want `no-cache`, so the app sets it in a handler around this one:

```go
static := goapplib.PrecompressedFileServer(http.Dir("dist"))
mux.Handle("/static/", http.StripPrefix("/static", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	static.ServeHTTP(w, r)
})))
```

An app that wants plain bytes for some requests deletes their Accept-Encoding before calling it. agni does that for a browser on the same machine. Over a loopback socket its 54.9 MB wasm arrives in about 30 ms, and decoding the brotli copy took about 100 ms.

`GzipFileServer(root)` is `PrecompressedFileServer(root, "gzip")`, and is deprecated. Before 0.8.3 it served copies of `.wasm` and `.js` files alone, and didn't check their age.

## Files in the binary, and cache lifetimes

Say your server embeds its bundle with `go:embed`. No build step wrote `.br` copies, so the browser gets
every script uncompressed, and gets it again on each reload. `static.FileServer` fixes both:

```go
import (
	"github.com/panyam/goapplib/compress"
	"github.com/panyam/goapplib/static"
)

files := static.FileServer(http.FS(embedded), static.Options{
	Encoders: []compress.Encoder{compress.Brotli(9, 0), compress.Gzip(9)},
	Hashed:   static.HashedName,
})
mux.Handle("/static/", http.StripPrefix("/static/", files))
```

- `Encoders` compress a text or wasm file that has no copy on disk. Each file is compressed once per
  encoding, on the first request for it, and the result stays in memory.
- `Hashed` says which names have a hash of their content, such as `chunk-I5SY67OQ.js`. The browser keeps
  those for a year. It asks about every other file each time, and gets a 304 when nothing changed.
- `HashedName` knows esbuild's names, and hashes in hex. Vite puts its hashed files in `assets/`, so pass a
  func that checks for that folder.

A browser offers brotli only over HTTPS and on localhost. Keep gzip in the list for a phone on the
local network.

If another origin loads your files, add `Vary: Origin` to every answer. Otherwise a browser can reuse a
copy it cached without the CORS headers, and then block it.

`static` is a package of its own, so an app can use it without the root package's dependencies.
`PrecompressedFileServer` calls it.

## Immutable answers

`immutable.New(opts).Wrap(handler)` keeps the bytes of every GET answer the handler marks immutable, and sends them again with no work:

```go
cache := immutable.New(immutable.Options{
	MaxBytes:    256 << 20,
	Encoders:    []immutable.Encoder{immutable.Brotli(5, 0), immutable.Gzip(gzip.BestCompression)},
	DropHeaders: []string{"X-Timing"},
})
path, h := webapiconnect.NewDesignViewServiceHandler(svc, connect.WithCompression("gzip", ...))
mux.Handle(path, cache.Wrap(h))
```

A handler marks an answer by setting a Cache-Control with `immutable`, such as `private, max-age=31536000, immutable`. Only a GET answered 200 is kept. Past `MaxBytes` the least recently used answer goes first.

The key holds the request URI, the encoding, and a hash of the caller's Authorization and Cookie headers. A cached answer then never reaches a caller the handler would have refused.

### Compressed once

A kept answer goes out once compressed with the first of `Encoders` the request accepts. That compression runs once per answer, so it can afford brotli or zstd at a high level. An answer built per request stays on the handler's own compression. agni measured gzip at level 1 as the fastest to draw for those at every link speed it tried.

The first caller never waits on the strong encoder:

1. The first ask gets the handler's own answer, gzip at level 1 say, and the cache keeps it.
2. The cache then asks the handler again in the background, with no Accept-Encoding, and compresses the plain answer with the strong encoder. `immutable.IsBackground(ctx)` tells a handler or interceptor that this ask came from the cache, so it can skip timing or rate limits. The context keeps the first caller's values, so an access check sees the same caller.
3. Every later ask that accepts that encoding gets the strong copy.

On agni's Jetson board, 7.5 MB of layers took 3.3 MB at gzip level 1 and 2.5 MB at brotli quality 5, which took 168 ms to compress. Listing `Gzip` after the strong encoders gives a client that takes gzip alone a smaller copy from its second ask on. `Cache.Wait` blocks until no background compression runs, for a test or a shutdown.

`immutable.Brotli(quality, lgwin)` takes brotli's window as well, as 2^lgwin bytes from 10 to 24. An lgwin of 0 lets brotli pick, which is 4 MB from quality 2 up. The cache compresses its copies on a one-worker compression stage, described below. A host that writes copies of its own passes one stage as `Options.Stage` in place of `Encoders`, so the cache and the host share one bound.

## The compression stage

Say a server writes a brotli copy of each of 30 parts of a 40 MB board while a dozen callers ask for new immutable answers. A brotli encoder at quality 5 with the 4 MB window sets up about 40 MB for a large input. On agni's pour board, a fresh encoder per part, four at once, allocated 2.4 GB and lifted the server's peak from 443 to about 670 MiB (agni issue 2258).

`compress.NewStage` runs a fixed number of workers. Each worker sets up one encoder, and it resets that encoder for the next job of the same encoding:

```go
stage := compress.NewStage(compress.StageOptions{
	Workers:  1,
	Encoders: []compress.Encoder{compress.Brotli(5, 20), compress.Gzip(gzip.BestCompression)},
})
out, err := stage.Compress(ctx, "br", part)     // the bytes
err = stage.CompressTo(ctx, "br", part, file)   // or a stream into a sink
cache := immutable.New(immutable.Options{MaxBytes: 256 << 20, Stage: stage})
```

The stage holds at most `Workers` encoders, however many callers send it jobs. A job that names another encoding makes its worker drop the encoder it holds and set up that one. A worker stops after `Idle` with no job, a second by default, and its encoder goes with it. An idle stage then holds no encoders and no goroutines, so it needs no Close. agni tried a process-wide `sync.Pool` of encoders first. The pool kept each encoder's buffers live between builds, and the live heap and the peak both rose.

The idle spell matters. A build sends a copy, then packs its next part before it sends the next copy, so the queue empties between jobs. A worker that stopped the moment the queue emptied would set up a new encoder for every copy.

A caller waits for a free worker, and gives up when its context ends. Once a worker takes the job, the caller waits for the copy. The memory a deployment sizes is `Workers` times one encoder's footprint, and the encoder's quality and window set that footprint. One reused brotli encoder at quality 5 with the 4 MB window still added about 160 MB to agni's peak on its largest board. An ingest process might run several workers at a high quality, while a serving process runs one at a smaller window. `Stage.Stats` reports the workers alive, the encoders they hold, and the encoders made so far. Made far above `Workers` means the workers seldom reuse theirs.
