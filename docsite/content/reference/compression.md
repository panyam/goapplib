---
title: "Compressed answers"
description: "Serving files precompressed with brotli, zstd or gzip, and keeping immutable Connect answers compressed once with the strongest encoding a caller accepts."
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

It sets no Cache-Control. Versioned asset URLs want `immutable`, and unversioned ones want `no-cache`, so the app sets it in a handler around this one:

```go
static := goapplib.PrecompressedFileServer(http.Dir("dist"))
mux.Handle("/static/", http.StripPrefix("/static", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	static.ServeHTTP(w, r)
})))
```

An app that wants plain bytes for some requests deletes their Accept-Encoding before calling it. agni does that for a browser on the same machine. Over a loopback socket its 54.9 MB wasm arrives in about 30 ms, and decoding the brotli copy took about 100 ms.

`GzipFileServer(root)` is `PrecompressedFileServer(root, "gzip")`, and is deprecated. Before 0.8.3 it served copies of `.wasm` and `.js` files alone, and didn't check their age.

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
