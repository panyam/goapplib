---
title: "Blobs"
description: "The design of the storage module's blob store: files kept once by their SHA-256, never changed, linked into views, and removed only by a sweep that every owner of blobs takes part in."
---

Picture agni snapshotting a repo at a commit, then snapshotting the next commit a week later. Most files didn't change, so most of the second snapshot is bytes the server already has. agni keeps each file once, named by the SHA-256 of its contents, and builds each snapshot's folder out of hard links to those files. A sweep removes a file only once nothing points at it.

This page is the design for [#154](https://github.com/panyam/goapplib/issues/154). The `storage/blobs` package holds the store interface, a folder store, and the manifest that lists a snapshot's files, rendered at the bottom of the page. It starts from agni's `BlobDir` (agni#1739). [Mounts](../mounts/) uses it for GitHub snapshots, and an app can use it for uploads, as agni does for designs.

## Where blobs live

Blobs get a package of their own, rather than sitting inside the GitHub driver, because the driver isn't their only owner. agni's uploaded designs are blobs in the same store, and one sweep has to see both.

A hash is `sha256:` and 64 lowercase hex digits, agni's format. A malformed hash fails `ParseHash`, and nothing that fails it can name a file, so no hash reaches outside a store's folder.

## The interface

`Store` has eight methods:

- `Put` streams the contents in and returns their hash. Putting contents the store already holds writes nothing new. It does refresh the blob's age, though. Without that, a sweep could remove an old blob in the moment after a client uploaded it again and before the client's record named it. agni's `BlobDir` has that gap.
- `Open` returns a reader that hashes as it goes. If the bytes no longer match, the last read returns `ErrCorrupt` instead of `io.EOF`. Only a caller who reads to the end gets the check, which is the case for every copy and every hash.
- `Has` reports whether a blob is there, and `Stat` gives its size without reading it.
- `PutEncoded` and `OpenEncoded` keep a precompressed copy of a blob, such as `br`, beside it. A copy isn't named by its own hash, and the store doesn't check it, so the caller promises it decodes to the blob's bytes. `PutEncoded` needs the blob stored first. A bucket keeps the copy as `<blob key>.<enc>`, and `Dir` as `<blob file>.<enc>`.
- `SignURL` returns a URL that reads a blob or a copy straight from the store, until it expires. `Handler` redirects to it, as "Redirecting to signed URLs" below describes. A store that can't sign returns `ErrUnsupported`.
- `Sweep` removes blobs. The next section covers it.

`Linker` adds `Link`, for a store on the server's disk. It hard-links a blob into a folder, so a snapshot's view takes no extra space, and copies when the filesystem refuses links. A linked file keeps its contents after the sweep removes the blob, because a hard link is a second name for the same file.

## The sweep

Several things own blobs in one store: an app's designs, and the mounts registry's snapshots. No one of them knows the whole set in use. So `Sweep` takes a `Referrer` from each owner, a function that calls `keep` for every hash the owner still names. The store keeps the union. It also keeps anything written within the grace period, which spares a blob a caller has put but not yet named.

If any referrer fails, `Sweep` removes nothing and returns the error. A referrer that couldn't reach its own records doesn't know what is in use, and treating that as "nothing" would delete live files.

A blob's encoded copies go with it, and don't count in the number `Sweep` returns. A copy whose blob went some other way, such as by hand, goes once it is older than the grace period. The folder store's sweep also removes temp files older than the grace period, which a crashed `Put` left behind.

## Manifests

A snapshot can have 100,000 files, and a mount record can't hold a list that long in Datastore. So a snapshot's file list is a blob too. `Manifest` lists each file's path, hash and size. `PutManifest` sorts it by path before storing it, so the same files give the same hash in any order. It refuses paths that are absolute, unclean, climbing or duplicated.

A mount record keeps one hash, the manifest's. `ManifestRefs` expands that hash into the manifest plus every file it lists. The mounts registry's `BlobRefs` does that for every snapshot mount, and passes the hashes to `Sweep`.

## The folder store

`blobs.Dir` keeps a blob at `<root>/sha256/ab/cdef...`. That is agni's layout, so agni can point `NewDir` at its existing `uploads/blobs` folder and keep every blob it has. Writes go through a temp file and a rename in the same folder, so a reader sees a whole blob or none, and several processes can share one `Dir`. Reads and removals go through `os.Root`, so a link planted in the folder can't lead a sweep outside it.

`blobs.Memory` keeps every blob in memory until a `Sweep` removes it. Tests use it, and so do hosts with no disk and few blobs. agni's viewer uses it when it has no parts store. It never evicts, because a `Store` may not lose a blob, so a long-lived host with many blobs uses a `Dir`. `Later` moves its clock forward for a test of the sweep's grace period, and `Held` reports the bytes it keeps.

## Bucket stores

Say agni runs on Kubernetes with no persistent volume. It keeps uploads in a bucket with `s3blobs.New(ctx, "s3://acme-agni/uploads", creds)` or `gcsblobs.New(ctx, "gs://acme-agni/uploads", creds)` (#205). The packages live in the S3 and GCS driver modules, `storage/drivers/s3/s3blobs` and `storage/drivers/gcs/gcsblobs`, so an app that uses a cloud for both mounts and blobs downloads its SDK once. The credentials come from an `aws` or `gcp` connection, through `connections.Service.Credentials`, as the mount drivers' do.

- Each blob is the object `<prefix>/sha256/ab/cdef...`, the same layout `Dir` uses on disk (`blobs.Key`). So `aws s3 sync uploads/blobs s3://acme-agni/uploads` moves an existing `Dir` into a bucket.
- A bucket needs the object's name before the upload, and the name is the hash. So `Put` first copies its input into a local temp file and hashes it (`blobs.Spool`), then uploads once. `WithTempDir` sets where, and it needs room for the largest blob.
- The upload is conditional, with `If-None-Match: *` on S3 and `ifGenerationMatch=0` on GCS. Two servers putting the same bytes never overwrite each other. The loser finds the blob there, and moves its written time forward in the object's metadata, so the sweep's grace period starts again as `Put` promises. On S3 that copies the object onto itself, since S3 can't change metadata in place.
- `Open` checks the bytes against the hash as it reads, through `blobs.Verify`, as `Dir` does.
- `Sweep` lists `<prefix>/sha256/` and ages each unreferenced blob by its written time, or by the object's own time for a blob copied in some other way. On S3 it reads each unreferenced blob's metadata with a HEAD, since a listing leaves metadata out. Objects under the prefix that aren't named like blobs are left alone.
- They implement `Store` without `Linker`, since a bucket can't hard-link. On its own, a snapshot over them serves an `fs.FS` and has no host path. An app that needs files on disk puts `blobs.Cached` in front (see below).

`blobs/blobstest.RunStore` checks any `Store` against this page's contract: round trips, a missing or malformed hash, corruption, the refresh on a second `Put`, the sweep's grace period and referrers, and concurrent `Put`s of the same bytes. `Dir`, `s3blobs` and `gcsblobs` all run it, the bucket stores against gofakes3 and fake-gcs-server. Live tests run with `STORAGE_LIVE_S3=s3://<bucket>/<prefix>` or `STORAGE_LIVE_GCS=gs://<bucket>/<prefix>`, using each cloud's default credentials.

## A local cache in front of a bucket

Say agni keeps its blobs in S3, and its engine opens real files. A view needs blobs on the server's disk, so it needs a `Linker`, and `s3blobs` isn't one. `blobs.NewCached(remote, localDir)` wraps the bucket store with a local `Dir`, and the result is a `Linker` (#219).

- `Put` writes the local copy, then uploads that copy, and returns after both. A pod that dies after `Put` loses nothing.
- `Open` and `Link` serve the local copy. On a miss they fetch the blob from the remote and keep it. The remote's reader checks the hash, so a corrupt remote blob fails with `ErrCorrupt` and is never kept.
- `Has` asks the local copy first, then the remote.
- `Sweep` calls the referrers once. It sweeps the remote with what they named, then the local `Dir` with the same names and grace. A local copy can outlive its remote blob by one sweep, when it was fetched after the remote wrote it. `WithMaxAge(d)` also drops any local copy fetched or put more than `d` ago, since the remote still holds it.
- `Trim(ctx, maxBytes)` bounds the local `Dir` by size. It removes copies, least recently read first, until the folder holds at most `maxBytes`, and a read marks a copy's time. A copy a folder view links is kept, since removing it frees nothing, and a trimmed copy refills from the remote on its next read (#319).
- A pod that restarts with an empty disk refills the local folder on demand.

```go
remote, _ := s3blobs.New(ctx, "s3://acme-agni/uploads", creds)
local, _ := blobs.NewDir("/var/cache/agni/blobs")
store := blobs.NewCached(remote, local, blobs.WithMaxAge(7*24*time.Hour))
```

`blobstest.RunCached` runs `RunStore` and `RunLinker` on a `Cached` over any remote, and then the checks above: a lost local folder, a corrupt remote blob, the sweep and the max age. A `Dir`, `s3blobs` and `gcsblobs` all run it as the remote. `RunLinker` checks `Link` alone, and `Dir` runs it too.

## Serving blobs

A viewer asks for a small catalog of hashes, then fetches each part it shows by hash. `Handler(store, opts)` serves `GET` and `HEAD` at any path whose last segment is the hash, such as `/parts/sha256:ab12...`, and never holds a blob in memory:

```go
mux.Handle("/parts/", blobs.Handler(store, blobs.HandlerOptions{
	Allow: blobs.AllowToken(key),
	Type:  func(h blobs.Hash) string { return "application/x-layer" },
}))
```

- A blob never changes, so every answer is cached for a year as immutable, with the hash as its ETag. A matching `If-None-Match` answers 304 without touching the store.
- A request whose `Accept-Encoding` takes one of `opts.Encodings` (default `br`, `zstd`, `gzip`) gets the store's copy in that encoding, with `Content-Encoding` set. Every answer carries `Vary: Accept-Encoding`.
- A `Filer` (`Dir`, or `Cached` after it fills its local copy) serves the file through `http.ServeContent`, so the kernel sends it and `Range` works. Any other store streams the blob through a 32 KB buffer, with `Content-Length` from `Stat`. A test serves a 64 MB blob both ways and allocates under 1 MB, against 165 MB for a handler that reads the blob whole.
- `Allow` runs before the store is touched, and an error answers 403. A nil `Allow` refuses everything, since a hash that leaks into a log is otherwise enough to read the blob. `AllowAll` serves anyone who has the hash. `MintToken(key, hash, subject, exp)` signs a token for one hash, and `AllowToken(key)` requires it as `?t=`. An app mints them on the call that lists the hashes.

A client learns about a blob from a `BlobRef` (`protos/goapplib/v1/blobs.proto`, on the BSR as `buf.build/goal/goapplib`): its hash, size, type and the encodings the server keeps. It says nothing about where the blob is, so a cached list of BlobRefs stays valid for a server, a replica or a browser worker. In the browser, tsappkit's `fetchBlob(ref, {base, token})` fetches `${base}/${hash}`, sends the token as `?t=`, and checks the size and the SHA-256 of the bytes, which the browser has already decoded from any `br` copy.

`MemoryCache` keeps the blobs it opened most recently in memory, up to a byte cap, in front of a store that holds them all. It may evict, since losing a cached copy costs only a fetch.

## Redirecting to signed URLs

Picture a team whose blobs sit in a private Azure storage account, with every browser on the company VPN. Streaming each blob through the server puts every byte on the server's network, though the browsers could reach the account themselves. So `Handler` can answer with a 302 to a URL the store signs, and the store sends the bytes:

```go
vpn := []netip.Prefix{netip.MustParsePrefix("10.8.0.0/16")}
frontDoor := []netip.Prefix{netip.MustParsePrefix("147.243.0.0/16")}
mux.Handle("/parts/", blobs.Handler(store, blobs.HandlerOptions{
	Allow:    blobs.AllowToken(key),
	Type:     typeOf,
	Redirect: blobs.FromNetworks(vpn, frontDoor),
}))
```

- `Redirect` decides per request. `FromNetworks(clients, proxies)` says yes when the client's address is in `clients`. Behind Front Door or a load balancer, it takes the client from `X-Forwarded-For`, and reads that header only when the connection comes from `proxies`, so nobody outside can spoof it. Everyone else gets the bytes streamed, as before.
- The handler signs the first encoding the request accepts and the store has a copy in, or else the blob itself. The URL asks the store to answer with the type from `Type`, the encoding as `Content-Encoding`, and the same year-long cache header the handler sends.
- A 302 carries `Cache-Control: private, no-store`. The answer depends on who asks, so a CDN in front of the handler must never hand one client's redirect to another.
- A URL expires one to two windows after it's signed (`HandlerOptions.SignWindow`, one hour by default). Every URL signed in one window is the same, so a browser's cache answers a repeat request. A shorter window limits how long a leaked URL keeps working, and it also bounds how long someone keeps reading after losing access. Blobs never change, so expiry has nothing to do with staleness: an edit writes a new blob under a new hash.
- `SignURL` returns `ErrUnsupported` from `Dir`, `Memory`, from GCS for now, and from any bucket store with nil credentials. The handler streams those. `Cached` and `MemoryCache` sign through the store behind them, so the redirect skips the local copy.

S3 presigns `GetObject`. A URL from temporary credentials, such as a role's, stops working when they expire, even before its own expiry.

Azure signs a service SAS with an account key. With an Entra credential, such as a managed identity, it signs a user-delegation SAS instead, and that needs two things on the account:

- the "Storage Blob Delegator" role for the server's identity, beside its data role;
- a CORS rule allowing the app's origin, for `fetchBlob`. A plain `<img>` needs none.

Before turning `Redirect` on, check from a laptop on the VPN that a browser there reaches the account. `nslookup <account>.blob.core.windows.net` should give a private address when the account has a private endpoint. Then sign a URL with the Azure CLI and open it in the browser:

```sh
az storage blob generate-sas --account-name <account> --container-name <container> \
  --name <some blob> --permissions r --expiry <an hour from now, UTC> \
  --as-user --auth-mode login --full-uri
```

If the browser shows the blob, add the VPN's ranges to `FromNetworks`. If it can't resolve or connect, leave `Redirect` nil, and the handler keeps streaming.

## Blobs and wasmhost's caches

wasmhost's `Cache` (`MemCache`, `DirCache`, the browser cache) looks similar, and the two are kept apart. A cache may lose an entry and rebuild it, but a blob store may not, since a record pointing at a missing blob has lost data. Their keys differ too: a cache key is any string the caller picks, and a blob's name is computed from its contents. The two share no lower layer.

## Aliases

A source can have its own name for a file's contents, such as a git blob id. `Aliases` is an optional interface on a store that remembers which blob such a name points at, in a namespace like `git`. The GitHub driver uses it so a second read of a repo downloads only files whose git blob id it hasn't seen (#172). `Dir` keeps each alias as a file under `<root>/aliases/<ns>/<id>`, beside the blobs, so `Sweep` never walks them. An alias is a hint. Its blob can be swept, so a caller checks `Has` before trusting it.

## The package

{{ apiref "storage/blobs" }}
