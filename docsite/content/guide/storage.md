---
title: "Records, files and sign-ins"
description: "Keeping an app's records in its own store, the files they point at in mounts (a folder, a GitHub repo, an S3 or GCS bucket, or a SharePoint or OneDrive folder), and the sign-ins that reach them in connections, through a small notes app."
---

Picture a notes app. Each note has a title, an author and a date, and the app keeps those in its own store, the way it keeps anything else. The note's text is a different matter. One team wants its notes in a folder on the server. Another wants them in a private GitHub repo, where each save is a commit they can review. So the app keeps the text in a mount, and the record says which mount and which path.

goapplib's storage module splits things three ways:

- Records live in the app's own store. The library never sees them.
- Files live in mounts. A mount is a named place: a folder, a GitHub repo, a prefix in an S3 or GCS bucket, or a folder in SharePoint or OneDrive. A file in one is `mount://<name>/<path>`.
- Sign-ins live in connections. A connection is a sign-in the server holds for a service, such as a GitHub token or an AWS key. Its record names where the token is, such as the environment variable `env:NOTES_GITHUB_TOKEN`, and never holds the token.

The storage module is its own Go module, so an app that wants it adds a second `go get`:

```sh
go get github.com/panyam/goapplib/storage
```

## The app

Here is the whole app, `docsite/examples/notes` in goapplib's repo. Its test and the storage exercise compile and run it, so this is the code that runs:

```go
{{ includeFileText "examples/notes/notes.go" }}
```

`Open` builds everything from folders under `StoreDir`, so a restart over the same `Config` sees the same notes, mounts and connections. It makes three stores and a registry:

- `mountstore` keeps the runtime mounts' records, one YAML file each.
- `connstore` keeps the connection records, one YAML file each.
- `blobs.NewDir` keeps GitHub snapshots' files, each stored once under its SHA-256.

The registry joins them with two drivers, `folder` and `github`. `WithFixed` adds the `local` folder mount, which comes from the server's configuration and never from a request. `WithCredentials` hands the registry the connections service's `Credentials`, so the GitHub driver sends the mount's connection token with each request.

## Writing and reading a note

`createNote` writes the text into the mount first, then saves the record. If the write fails, there's no record pointing at nothing. In the `local` folder mount, the write is a file. In a GitHub mount, the write is a commit on the branch.

`readNote` reads the record, then reads the text through `FS`, which serves every mount as one `fs.FS`, with each mount as a folder at the top. So `local/notes/1a2b3c4d.md` and `shared/notes/5e6f7a8b.md` read the same way, whichever kind of mount each one is.

## Pinned or live

A GitHub mount has one of two modes, and the app picks one when it makes the mount:

- A snapshot pins the commit the ref pointed at when the mount was made. The driver downloads that commit's files into the blob store once. From then on, the mount serves those bytes, after a restart too, without asking GitHub again.
- A live mount reads the branch's latest commit on every open, and each write is one commit on it.

Pin a mount when a record has to keep meaning the same bytes. agni saves circuit designs that point into a repo, and a design made last month should still open the files it was made from, even after the repo moves on. Use live when the app edits the files, as this notes app does.

A live write passes the version of the file it read. If someone changed the file since, GitHub refuses the commit, and the registry returns `mounts.ErrConflict`. So two people saving the same note can't silently overwrite each other.

## Large files in Git LFS

Say a team keeps its board files in Git LFS. GitHub's tarball, raw host and Contents API all hand back a short pointer file in place of each LFS file. The GitHub driver sees a pointer, fetches the real file from the repo's LFS storage with the mount's token, and checks it against the pointer's size and SHA-256. So a snapshot, a live read and a read at an older commit all give the real bytes, and the app does nothing extra. When the object can't be fetched, the read fails with `mounts.ErrLFS` and names the path, so a short pointer never passes for the file.

A folder mount over a checkout made without `git lfs pull` holds the same pointers, with no remote to fetch from. Reading one fails with `mounts.ErrLFS`, which tells the person to run `git lfs pull`.

## Mounting a bucket

A bucket mount works like a GitHub mount, with a prefix in place of a repo. The S3 and GCS drivers are their own modules, so an app that doesn't use them never downloads a cloud SDK:

```sh
go get github.com/panyam/goapplib/storage/drivers/s3
go get github.com/panyam/goapplib/storage/drivers/gcs
```

The app adds them to the registry beside the others:

```go
reg := mounts.NewRegistry(mountRecords,
	[]mounts.Driver{folder.New(), github.New(blobStore), s3.New(blobStore), gcs.New(blobStore)},
	mounts.WithCredentials(tokens.Credentials))
reg.Create(ctx, mounts.Mount{Name: "jetson", Kind: mounts.KindS3,
	Source: "s3://designs/boards/jetson", Mode: mounts.ModeSnapshot, Connection: "aws-prod"})
```

A bucket has no commit to pin, so a snapshot pins each object instead. It records each object's version id where the bucket keeps versions, or its ETag where it doesn't. With versions on, the snapshot keeps reading the old bytes after someone overwrites an object. With them off, it can't, so reading a changed object fails with `mounts.ErrConflict` and names the path, and never serves the new bytes as the old ones. A live mount reads each object's latest version.

## Azure Blob Storage

The azblob driver, `storage/drivers/azblob`, mounts a prefix in a Blob Storage container. A source names the storage account, the container and the prefix, such as `azblob://acct/designs/boards/jetson`. It signs with an `entra` connection, and a workload or managed identity works as well as a client secret: the connection mints a token for `https://storage.azure.com` beside its Graph token, so the only grant is an Azure RBAC role on the container. `azblob.SharedKey` signs with an account key, as Azurite needs, and no credentials read a container with public access. `azblob.WithEndpoint("http://127.0.0.1:10000/{account}")` points it at Azurite, and a sovereign cloud's suffix works the same way.

A snapshot pins each blob's version id where the account keeps versions, and its ETag where it doesn't, as a bucket does. A live mount can also be written through `mounts.Writer`, each write guarded by the blob's ETag, so an app can publish files into a container rather than give people Azure roles on it.

## SharePoint and OneDrive

The msgraph driver, `storage/drivers/msgraph`, mounts a folder in a SharePoint document library or a OneDrive through Microsoft Graph. A source names the drive and the folder, such as `msgraph://sites/<site-id>/drives/<drive-id>/root/Boards`, or `msgraph://me/drive/root/Boards` for the signed-in person's OneDrive. It signs with an `entra` or `entra-user` connection. A snapshot pins each file and reads the pinned version from the file's version history after the file changes. A library that keeps no history fails the read with `mounts.ErrConflict`, as an unversioned bucket does.

## Hearing about changes

An app that follows a branch or a prefix can poll `ResolveAt`, and a new version means something changed. Each source can also push:

- GitHub sends a webhook. `github.ParsePush` checks its signature and returns a `mounts.Change`.
- S3 sends object events to SQS or SNS. `s3.ParseEvent` reads an SQS message, and `s3.SNSVerifier.ParseSNS` checks an SNS push's signature first.
- GCS sends object events through a Pub/Sub push. `gcs.ParsePush` checks the push's OIDC token first.
- Blob Storage sends `BlobCreated` and `BlobDeleted` through an Event Grid subscription to a webhook. `azblob.ParseEventGrid` reads a delivery, and `azblob.ValidationResponse` and `azblob.ValidateOptions` answer the subscription's handshakes. Event Grid can't sign a delivery, so the app checks a secret in the endpoint URL first.
- Graph sends change notifications to a subscription. `msgraph.ParseNotification` reads one, and `Delta` lists what changed since the app's last token.

Each gives a `mounts.Change`. `Registry.Following` turns it into the mounts to check, and a bucket change for one object finds every mount whose prefix holds it. The app then calls `ResolveAt` on each mount, as it would after a poll.

## Blobs in a bucket

The notes app keeps snapshot files in `blobs.NewDir`, on the server's disk. A server with no persistent disk, on Kubernetes or Cloud Run, keeps them in a bucket instead, with the same `aws` or `gcp` connection:

```go
blobStore, err := s3blobs.New(ctx, "s3://acme-notes/blobs", creds)
```

`gcsblobs.New` does the same for `gs://`, and `azblobblobs.New` for `azblob://<account>/<container>/<prefix>`. Each blob is stored under its SHA-256, in the layout `blobs.Dir` uses, so an existing folder copies into a bucket as it is. A bucket can't make hard links, so a snapshot over a bucket store has no host path. [Blobs](../../reference/blobs/) covers how `Put` and the sweep work on a bucket.

## Connections and secrets

The app saves a connection through `PutConnection`, and the store validates the record first. A token field has to hold a reference such as `env:NOTES_GITHUB_TOKEN` or `file:/run/secrets/github`. A pasted token fails validation, and the app answers 400. So the token never reaches the store, and the store's folder can be backed up as it is.

The kinds of connection follow the services:

- `github-token` is a fixed token, such as a personal access token. `github-app` is a GitHub App installation, which mints an hour-long token from the App's private key. `github-user` is a person's own GitHub account, connected through OAuth, whose token oneauth keeps sealed and refreshes.
- `aws` signs S3 requests with a key pair from secret references, or with the host's default credential chain, such as an IAM role, and can assume a role on top.
- `gcp` sends Cloud Storage a token from a service account key, or from Application Default Credentials, such as workload identity on GKE.
- `entra` signs in to Microsoft Graph as an app registration, with a client secret, a certificate, the Azure host's managed identity, or an AKS workload identity's token. `entra-user` is a person's own Microsoft account, kept and refreshed like `github-user`.

A public repo or bucket needs no connection. [Connections](../../reference/connections/) covers each kind, and where a secret can and can't end up.

## Errors

The storage packages return errors that wrap sentinels such as `mounts.ErrNotFound` and `mounts.ErrConflict`. `fail` maps them onto HTTP statuses with `errors.Is`, the way any app maps them onto its own transport. A private repo the token can't read answers `ErrNotFound`, because GitHub answers 404 rather than reveal the repo exists.

## Deleting a mount

`WithInUse` gives the registry the app's answer to "do any records still point into this mount?" The notes app checks its notes. So deleting a mount that holds a note's text answers 409, and so does deleting the `local` mount, which comes from the configuration.

## Adding a driver

A driver serves one kind of mount. It implements `mounts.Driver`, which resolves a ref to a version and opens a mount as an `fs.FS`. Three optional interfaces sit on top. `Writer` adds `Stat`, `Put` and `Delete`. `Localizer` adds `HostPath`, for code that needs a real file on disk. `Preparer` adds a step when a mount is made, such as downloading a snapshot. The app passes the driver to `NewRegistry` beside the others.

A driver gets `mounts.Credentials` for each call, or nil for a public source, and knows nothing about connections. GitHub takes a bearer token, and S3 takes an AWS key pair or the default chain. One that needs a big SDK goes in its own module under `storage/drivers/`, as the S3 and GCS drivers do, so apps that don't use it never download it. [Mounts](../../reference/mounts/) has the contracts, and how the GitHub driver meets them.

## Testing against a fake GitHub

`storage/mounts/github/githubtest` is a fake GitHub that serves a repo's commits, tarballs and contents from memory, and makes a real commit for each write. A private repo answers only an accepted token, and the fake records the token each request carried. The app's test uses it, and so does the storage exercise:

```sh
make exercise-storage
```

The exercise writes a note into the folder mount, restarts the app over the same folders, and reads the note back. Then it makes a token connection, writes a note into a private repo on the fake, and pins a snapshot before changing the repo. After a second restart, the snapshot still reads the old commit with no GitHub requests, and the live mount reads the new one. Last, it checks that every request carried the connection's token, and that the token appears in no file on disk:

```
exercise-storage: ok   wrote note eb431dc0 into the folder mount at notes/eb431dc0.md
exercise-storage: ok   restarted the app over the same folders
exercise-storage: ok   read note eb431dc0 back after the restart: "eggs, flour, butter"
exercise-storage: ok   made connection acme, whose record names env:NOTES_GITHUB_TOKEN
exercise-storage: ok   wrote note e1289fec to the private repo as commit 1b2349a
exercise-storage: ok   made snapshot mount pinned at commit 1b2349a, then changed the repo
exercise-storage: ok   after a restart, pinned still reads commit 1b2349a with no GitHub requests, and shared reads the latest
exercise-storage: ok   the app holds mounts local (folder live), pinned (github snapshot), shared (github live) and connection acme (github-token)
exercise-storage: ok   every one of 9 requests to GitHub carried the connection's token
exercise-storage: ok   no secret in any of the 8 files on disk
exercise-storage: ok
```

With `GITHUB_TOKEN` and `STORAGE_EXERCISE_REPO=owner/repo` set, it also snapshots a private repo of yours on github.com through a token connection, and lists its top folder.

## Further reading

- [The storage module](../../reference/storage-module/) covers why storage is its own module, and how it's versioned.
- [Mounts](../../reference/mounts/), [Connections](../../reference/connections/) and [Blobs](../../reference/blobs/) cover the design of each package, with its API. Mounts has each driver's details, the bucket events, and the fakes for tests.
