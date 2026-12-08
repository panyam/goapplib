# storage/

The storage module, `github.com/panyam/goapplib/storage`: mounts, connections and blobs. The design is on the docsite's reference pages (`storage-module`, `mounts`, `connections`, `blobs`), and the guide page `guide/storage` walks through the notes example in `docsite/examples/notes/`. Mission #150 built it.

## Layout and dependencies

- `mounts/` has the registry, the folder driver (`folder/`), the GitHub driver (`github/`), the bucket logic shared by S3 and GCS (`bucket/`), the folder record store (`fsstore/`) and the contract suites for record stores and drivers (`mountstest/`). `connections/` and `blobs/` follow the same shape. The S3, GCS and msgraph drivers are modules under `drivers/`.
- The root module never imports `storage`. A backend or driver that needs a third-party SDK gets its own module under `storage/backends/` or `storage/drivers/`, as GORM and Datastore did (#161).
- Each nested module requires `storage` at `VERSION` with a `replace` to the local folder. `scripts/check-versions.sh` fails when a require says otherwise, and `release.sh` moves the requires at release. `scripts/CLAUDE.md` has the steps.
- The S3 and GCS modules under `drivers/` hold both the mount driver and the blob store (`s3blobs`, `gcsblobs`), so each cloud's SDK is in one module. `blobs/blobstest` and `mounts/mountstest` are the contract suites a new store or driver runs.
- `make go-test` tests every nested module (`scripts/go-modules.sh` lists them).
- A storage package that imports a new module needs `go mod tidy` in `docsite/` and in every nested module too, since they build storage through the `replace`. Otherwise CI's `build` and `exercise-storage` fail with "updates to go.mod needed" (#266).

## Gotchas

- Two fake GitHubs exist. `mounts/github/githubtest` serves repos (commits, tarballs, contents, hooks), an App's sign-in, permissions and installation tokens, and checks tokens. Its `cmd/fakegithub` serves a seeded fake for exercises outside `go test`, over HTTPS with `--tls-cert` and `--tls-key` (#240). oneauth's `outbound/githubtest` mints installation and user tokens for a connection. `AcceptToken` makes the first trust the second's tokens.
- oneauth's fs and Datastore user-token stores refuse an empty subject. A sealed server secret is kept under provider `goapplib-server-secret:<id>` and subject `server` (#231).
- A read check sees only a base URL and credentials, so it can't tell a GitHub connection from an Entra one. Register each with `connections.WithReadCheckFor(scheme, check, kinds...)`. `WithReadCheck` hands every person connection to one check, and sent Entra tokens to GitHub (#236).
- The Datastore tests skip unless `DATASTORE_PROJECT_ID` is set. `make test-datastore` runs them against the local emulator, in a temp folder. Run from the repo root, the emulator writes `WEB-INF/appengine-generated/`, which then blocks `release.sh`'s clean-tree check.
- A connection's key is its owner and ID, and every call and mount names both (#197). A store change has to keep reading the records it wrote when the key was the ID alone, as each store's old-layout test checks.
- GORM on SQLite needs `_txlock=immediate` in the DSN, or concurrent creates fail with "database is locked". The tests set it.
- A bucket snapshot (S3, GCS, msgraph) gets a host path only with `WithViews` and a store that can link. Then `Prepare` downloads the whole source, because `HostPath` gets no credentials (#220). A bucket blob store needs `blobs.Cached` in front to link (#219). For one file, the mounts page shows `ListAt`, `FetchAt` and `Link`, and #225 waits for a lazy mode. A GitHub snapshot has one, `WithLazySnapshots`, which fetches through `FetchingLocalizer.HostPathWith` (agni 1877).
- `blobs.Handler` refuses every request unless `HandlerOptions.Allow` is set (#297). Encoded copies are `<blob key>.<enc>`, and each store's `Sweep` routes keys through `blobs.CopySweep`. `storage/internal/acceptenc` copies the root module's `internal/acceptenc`, so keep the two in step.
- The folder driver's `IfMatch` check holds within one process only, and `mounts/fsstore` needs hard links to create a record. Both are on the mounts page.
- `TestLiveS3` and `TestLiveGCS` read a real bucket when `STORAGE_LIVE_S3` or `STORAGE_LIVE_GCS` names a source. gofakes3 ignores `If-Match` on a GET, so the S3 test wraps it, and only the live test checks S3's own 412.
- `TestLiveGitHub` (mounts/github) runs against api.github.com with `STORAGE_LIVE_GITHUB=1`. It's the only check of the tarball redirect, of files over the Contents API's 1 MB inline limit, and, with `STORAGE_LIVE_GITHUB_TOKEN` too (`gh auth token` works), of GitHub's tag order. Run it after changing what `githubtest` serves, since the fake can drift from GitHub (#177 found the tag order that way). `TestLiveGitHubLFS` needs `STORAGE_LIVE_GITHUB_LFS=owner/repo:path`, since no small public LFS fixture is known to stay put (#203).
- `TestLiveMSGraph` (drivers/msgraph) reads a real drive with `STORAGE_LIVE_MSGRAPH=msgraph://...` and a Graph token in `STORAGE_LIVE_MSGRAPH_TOKEN` (`az account get-access-token --resource https://graph.microsoft.com`). It's the only check of Graph's own answers, since `graphtest` and `entratest` are fakes (#206).
- CodeQL follows request input through `Registry.Create` into the folder driver's `Resolve` (`go/path-injection`). It doesn't see that `Create` refuses `KindFolder` first. Alert 7 is dismissed as a false positive. A new path into a driver should get the same check before a dismissal.
