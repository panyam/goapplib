# goapplib - Web Application Library

A lightweight, stdlib-native Go library for building server-rendered web applications.

## Module Structure

```
goapplib/
├── go.mod              # Module definition
├── USAGE_GUIDE.md      # A pointer to the docs site, which replaced it
├── SUMMARY.md          # This file
│
├── app.go              # App type, template setup, default funcs
├── view.go             # View, Loader, PageGroup interfaces
├── mixins.go           # BasePage, WithPagination, WithFiltering, WithAuth, WithHtmx
├── htmx.go             # HtmxResponse helpers
├── register.go         # Register, RegisterGroup, RegisterFunc, RegisterHandler
├── muxbuilder.go       # Fluent MuxBuilder API
├── ratelimit.go        # Rate limiting middleware
├── precompressed.go    # PrecompressedFileServer: .br/.zst/.gz copies beside static files
├── static/             # Static files: compressed once, cached by name. Works on embedded files
├── immutable/          # Cache of immutable GET answers, compressed once per answer
├── buildstamp.go       # StampBuild: X-Build-Id on every Connect answer
├── buildid/            # The build id stamped into a server and its wasm
│
├── protos/             # Protocol Buffer definitions
│   └── goapplib/v1/
│       ├── users.proto          # User message and UsersService RPCs
│       ├── gorm/users.proto     # GORM database mapping
│       └── datastore/users.proto # Google Datastore mapping
│
├── gen/                # Generated protobuf code
│   ├── go/goapplib/v1/ # Go protobuf messages
│   ├── gorm/           # GORM models and converters
│   └── datastore/      # Datastore entities and converters
│
├── services/           # Service interfaces and implementations
│   ├── users_service.go         # UsersService interface + BaseUsersService
│   ├── auth_service.go          # AuthService (deprecated - pass-through to oneauth)
│   ├── oneauth_bridge.go        # UserBridge adapts v1.User to accounts.User
│   └── backends/
│       ├── fs/users_service.go      # FileSystem backend
│       ├── gorm/users_service.go    # GORM/PostgreSQL backend
│       └── gae/users_service.go     # Google Datastore backend
│
├── page/               # page.Spec (a page's islands, #30), page.Assets (chunks to preload, #35), CheckIslands (#42)
├── wasmhost/           # Run an app's HTTP/Connect handlers as wasm in a Web Worker (#32)
├── exercise/wasmhost/  # `make exercise-wasmhost`: the worker host end to end in headless Chromium
├── docsite/            # The docs site (s3gen, GitHub Pages) with live demos; `make exercise-docsite` (#91)
├── exercise/islands/   # `make exercise-islands`: lazy islands by load strategy in headless Chromium (#60)
├── scripts/            # npm-publish.sh (publishes the TS packages from a tag, #46), check-versions.sh (#66)
│
├── tsappkit/           # @panyam/tsappkit: BasePage and component lifecycle, IslandPage, wasmhost client
├── tsappkit-solid/     # @panyam/tsappkit-solid: SolidIsland, mounting a Solid tree as an island; signalView, useView
├── tsappkit-dock/      # @panyam/tsappkit-dock: createDock over dockview-core; grid, floats and four-edge drawers; saved layout with reconcile (#133)
├── tsappkit-walk/      # @panyam/tsappkit-walk: walk() drives an app in Playwright with a scripted Tour on the page; live, record, check (#362)
│
└── templates/          # Base templates (copy/symlink to your app)
    ├── BasePage.html
    ├── Header.html
    ├── page/Islands.html   # PageSpecScript (a page.Spec as #page-spec JSON), IslandPreloads
    └── components/
        ├── BorderLayout.html
        ├── Drawer.html
        ├── EntityGrid.html
        ├── EntityTable.html
        ├── Modal.html
        ├── Pagination.html
        ├── SearchFilter.html
        ├── SplashScreen.html
        └── Toast.html
```

## Key Features

### 1. Generic ViewContext
Your application defines its own ViewContext type. The library uses Go generics to work with any ViewContext.

### 2. stdlib-Native
Everything uses `*http.ServeMux` and `http.Handler`. No custom router.

### 3. Composable Mixins
Embed common behaviors in your pages:
- `BasePage` - Page metadata (title, body class, etc.)
- `WithPagination` - Pagination state and helpers
- `WithFiltering` - Search query, sort, view mode
- `WithAuth` - Authentication state
- `WithHtmx` - HTMX request detection

### 4. Chain Loading
```go
goal.LoadAll(r, w, app, &p.BasePage, &p.WithPagination, goal.AuthLoader[*Site](&p.WithAuth, provider))
```

### 5. Simple Registration
```go
goal.Register[*HomePage](app, mux, "/")
goal.RegisterGroup[GamesGroup](app, mux, "/games")
```

### 6. HTMX-Ready
- `WithHtmx` mixin for request detection
- `HtmxResponse` helpers for response headers
- HTMX-aware template components

### 7. Responsive Components
Templates include mobile-friendly patterns:
- **BorderLayout** — 5-region layout (North/South/East/West/Center) using pure CSS flexbox with configurable flex modes
- Drawers with swipe gestures
- Bottom navigation bar
- Responsive grids

### 8. Rate Limiting
Built-in sliding window rate limiting middleware:
- Separate limits for auth endpoints (stricter) vs API endpoints
- Configurable limits and time windows
- Custom key functions for rate limit identity

```go
// Use default config (10 auth/15min, 100 API/min)
rateLimiter := goal.NewRateLimitMiddleware(nil)

// Apply to routes
mux.Handle("/auth/", rateLimiter.WrapAuth(authHandler))
mux.Handle("/api/", rateLimiter.WrapAPI(apiHandler))
```

### 9. UsersService with Multi-Backend Support
Complete user management with pluggable storage backends:
- **Interface-based design**: `UsersService` interface + `BaseUsersService` with caching
- **Storage abstraction**: `UserStorageProvider` interface for backend implementations
- **Multiple backends**: FileSystem (dev), GORM/PostgreSQL (production), Google Datastore (GAE)
- **Proto-defined**: User message with extensible `extras` field for app-specific data
- **Generated DAL**: Uses protokit/dal (github.com/panyam/protokit/dal) for type-safe database access

```go
// FileSystem backend (development)
import fsgal "github.com/panyam/goapplib/services/backends/fs"
userService := fsgal.NewUsersService("./data/users")

// GORM backend (PostgreSQL, MySQL, SQLite)
import gormgal "github.com/panyam/goapplib/services/backends/gorm"
userService := gormgal.NewUsersService(db)

// Google Datastore backend (GAE)
import gaegal "github.com/panyam/goapplib/services/backends/gae"
userService := gaegal.NewUsersService(client, "namespace")

// Use the service
resp, err := userService.CreateUser(ctx, &v1.CreateUserRequest{
    User: &v1.User{
        Name:  "John Doe",
        Email: "john@example.com",
    },
})
```

### 10. Island Pages

A server-rendered page names its client-side islands in a `page.Spec`, written into the page as `#page-spec` JSON. tsappkit's `IslandPage` reads it and mounts each island into its `data-slot` from a registry of factories, so apps don't hand-write a `main.ts` per page. Apps extend the spec by embedding `page.Spec` in Go and reading their own fields with `readExtension` in TS. Each island's `Load` (`eager`, `idle`, `visible`, `media:<query>`) says when it mounts; `IslandPage` (tsappkit 0.6.0) waits for it and the slot shows Go's fallback until then, which the island replaces (one owner per region). A `lazy(() => import(...))` registry entry makes an island its own chunk, and `page.Assets` (read from esbuild's metafile) gives the page `modulepreload` links for its entry's chunks and its eager islands' (`For(entry, spec)`). `page.CheckIslands` catches spec islands the registry doesn't have, and `?islands` on a page labels each slot with its island's state. `page/testdata/spec.json` is checked by both the Go and TS tests so the format can't drift. Islands that show the same state share one presenter, built once in `makeContext`, which keeps a tsappkit `Port` per view interface; a port's replay brings an island that mounts late up to the current state, and tsappkit-solid's `useView` attaches a Solid island's view for its lifetime (#41). See the docs site's [Island pages](https://panyam.github.io/goapplib/guide/islands/) guide.

### 11. Wasm Worker Host

`wasmhost.Serve` runs an app's HTTP/Connect handlers as wasm inside a Web Worker (`httphost.Serve` for an `http.Handler`, since `wasmhost` itself links no `net/http`), over files the page pushes in before it asks anything (`mountFiles` replaces a mount, `addFiles` merges into one). The page's generated Connect clients talk to it through `workerFetch` (`@panyam/tsappkit/wasmhost`), so they don't know whether a server or the worker answered. `ServeRebuild` rebuilds the handler on every mount change for apps whose handler snapshots its files, `Host.Do` serves a request in-process for native tests, `workerMemory` reports the wasm's peak memory, and `workerStats` adds the Go heap inside the worker (live after a collection with `gc: true`). The mounts are goutils' `mountfs` over `memfs`. The design reasoning is in docs/PRESENTER_CONTRACT_THESIS.md. State a service builds for itself and could always rebuild (a parsed design, a model) goes in a `wasmhost.Cache`, keyed by a hash of its inputs (`wasmhost.CacheKey`): `BrowserCache` keeps it in the page origin's private file system, so it outlives a reload, and `DirCache` and `MemCache` do the same natively. It's a cache rather than a datastore, so a miss or a lost cache only means a rebuild. A job with a big transient peak (an ingest that parses a large input on the way to a small result) goes through `oneShotFetch`, which runs it in a fresh worker and ends that worker afterwards, since ending a worker is the only way to give wasm memory back; the job leaves its result in the cache, which every worker of the namespace shares, and the long-lived worker loads that. A Go job that never yields keeps its worker's one thread busy, so nothing else reaches that worker; lanes (`startLane`) give each kind of request its own replaceable worker, so quick queries don't wait behind long jobs, and aborting a request on a lane terminates its worker and starts a fresh one, warmed from the cache. A handler that flushes (`ResponseWriter.Flush`) streams to the page as it runs, even from a loop that never yields, since sending is a synchronous call into JS; an abort also cancels the handler's context, for handlers that wait on JS or yield. A lane with `maxMemoryBytes` replaces its worker, warmed again, once it's idle past that much wasm memory, for workers that creep up through many requests rather than one big job; `restartIf` lets it decide on the live heap too, since a worker whose state fills its memory would come back just as large. Cache calls wait on the browser, so they're made from a handler, never a `js.FuncOf` callback.

### 12. Docks and Drawers

`@panyam/tsappkit-dock` builds an IDE-like page on dockview-core 4.13 to 8.x. An app lists its panels and a default layout, and `hostFor` hands each panel its element, so content lives outside dockview and survives moves. A panel lives in the grid, in a floating group, or in a drawer on any edge, and `dock.place` or a ⋯ menu moves it. The saved layout records the registry, so panels added in a later release open while ones the reader closed stay closed. `resolve` adds panels the registry doesn't list. `moved` tells the app when a panel lands somewhere new, and when its element changed document through a dockview popout, which is when a canvas needs rebuilding (#142). It moves DOM elements and needs no UI framework, so Solid and plain-DOM panels sit side by side. A phone page is a dock too, with one panel in the grid and the rest in a bottom drawer that closes on a drag or a flick, and tsappkit's `MobileBottomDrawer` is deprecated in its favour (#140). A reader can pop any panel out into its own browser window from its ⋯ menu, for a second monitor. The dock themes each window, hands its document to the app through `onDocument` (tsappkit-solid's `solidPopoutEvents()` makes Solid's events work there), and brings saved windows back docked on a reload (#294). tsappkit's `KeyboardShortcutManager` hears keys there once the app passes it the document with `listenTo` (#301). goapplib's `PopoutPage()` serves the empty page a window opens at. diffpp, agni and lilbattle each had their own copy of this code (#133). See the docs site's [Docks and drawers](https://panyam.github.io/goapplib/guide/dock/) guide.

`@panyam/tsappkit-walk` walks an app in a real browser from a script (#362). Steps are data: a page half that tsappkit's scripted `Tour` shows, with selectors as targets and an app event to wait for, and a Node half with talking points and a `run` that acts through Playwright. The walk injects `tour.iife.js` into each page, so the app bundles no tsappkit and only puts its event source on `window.appBus`. Live mode waits for a presenter's Enter, record mode saves a video, screenshots and a Markdown guide, and check mode fails CI on the first broken step, naming it and the cause. `make exercise-walk` runs its example. See the docs site's [Scripted walkthroughs](https://panyam.github.io/goapplib/guide/walkthroughs/) guide.

### 13. Storage: Mounts, Connections and Blobs

`github.com/panyam/goapplib/storage` is a separate Go module, so an app without it downloads none of its dependencies. An app keeps its own records in its own store, and they point at files in mounts by `mount://name/path`. A `mounts.Registry` serves fixed mounts from the server's configuration and runtime mounts from a record store, as one `fs.FS` or as host paths. A folder mount is live and writable. A GitHub mount is either a snapshot pinned at a commit, kept in the blob store and served without GitHub after a restart, or live on a branch, where each write is a commit. A private repo is reached through a connection, which is a sign-in the server holds as the server or for one person, built on oneauth's outbound token sources. A connection's record names its secret, as `env:` or `file:`, and never holds it. Blobs are files kept once by SHA-256, and a sweep removes only what no owner names. A store also keeps precompressed copies of a blob, and `blobs.Handler` serves a blob by hash without holding it in memory: a file through `ServeContent`, anything else through a fixed buffer, the `br` copy to a request that takes it, with an `Allow` hook and signed tokens for access (#297). The `Store` interface carries no transport, so a gRPC adapter could serve the same store. Record stores come as folders, and as GORM and Datastore in their own modules. A `VersionReader` driver reads a source at any commit, and the GitHub driver downloads only the files whose git blob id the blob store hasn't seen. `make exercise-storage` runs the notes example against a fake GitHub (mission #150, closed 2026-11-19 once agni moved onto the library in agni#1762). See the docs site's [Storage](https://panyam.github.io/goapplib/guide/storage/) guide and the Mounts, Connections and Blobs reference pages.

### 13a. Online Datastore Migrations

`github.com/panyam/goapplib/dsmigrate` is a separate Go module that depends only on the Datastore client, so oneauth's stores and goapplib's content services can use it. Each kind gets a `Schema`: its current version and one upgrader per older version, with the version in each entity's `schema_version` property. `Get` and `GetAll` upgrade what they load and write it back only if the stored entity hasn't changed since the read, `Put` stamps the current version, and `Backfill` walks a kind while the app serves. The docsite's `reference/dsmigrate` page has the design.

### 13a2. Telemetry

`github.com/panyam/goapplib/telemetry` is a separate Go module that gives any app OpenTelemetry metrics, traces and logs. `Start` makes the providers, with OTLP push to where the standard `OTEL_*` variables say and a tap that streams the same OTLP bodies to whoever connects. `<app> telemetry tap` relays a tap into a local collector. The `otelhub` image gathers every pod's pushes into one tap and an optional upstream, and the `telemetry-hub` library chart deploys it. `telemetrytest.Walk` proves an app's exports name nothing outside its allowlist. The docsite's Telemetry reference page has the design.

`github.com/panyam/goapplib/devstack` holds the local stacks every app on a machine shares, each as a shell script and a Makefile include. `make lgtm` runs one Grafana stack and loads each app's dashboards into a folder of its own. `make dbs` runs one Postgres and one Redis, gives each app a database of its own in each, and seeds it from the app's `.sql` and `.redis` files. Every container joins the docker network `devstack`, so a compose stack reaches them by name. An app requires the module with `go get -tool`, so `go mod tidy` keeps it. The docsite's Local stacks reference page has the design.

### 13b. Compressed Answers

`PrecompressedFileServer` serves a `.br`, `.zst` or `.gz` copy written beside a static file. It picks the first of the server's encodings that the request accepts, and skips a copy older than its file. `GzipFileServer` is the gzip-only form and is deprecated. `static.FileServer` also compresses embedded files, and sets Cache-Control from each file's name. The `immutable` package keeps GET answers that a handler marked `immutable`, keyed by URI, encoding and caller. After the first ask it compresses a plain copy once in the background with brotli or zstd. Both came from agni (#279, #280). The docsite's `reference/compression` page has the details.

### 13c. Seeds and Build Ids

A server builds a wasmhost worker's cache ahead of a visit by running the worker's code over a `wasmhost.SeedRecorder`, and the worker restores it through `SeedHandler` only under the same `buildid.ID()`. `StampBuild` sends that id as `X-Build-Id` on every Connect answer, and tsappkit's `BuildWatch` reports when a page has seen two builds (#281, #282). The docsite's worker-state guide and `reference/build-id` page have the details.

### 14. AuthService Integration (Deprecated)
**Deprecated**: AuthService is now a thin pass-through to oneauth. For new code, use oneauth directly.

The AuthService wrapper is maintained for backwards compatibility but delegates entirely to oneauth:
- `EnsureAuthUser` → `federatedauth.NewEnsureAuthUserFunc` (with channel linking support)
- `CreateLocalUser` → `localauth.NewCreateUserFunc`
- `ValidateLocalCredentials` → `localauth.NewCredentialsValidator`
- Now supports `UsernameStore` for username-based login

Since **oneauth v0.1.x**, the underlying `accounts.UserStore` / `IdentityStore` / `ChannelStore` interfaces use a context + request/response shape. The AuthService pass-throughs mirror that — e.g. `CreateUser(ctx, *accounts.CreateUserRequest) (*accounts.CreateUserResponse, error)`.

```go
// Legacy usage (still works, but deprecated)
import "github.com/panyam/goapplib/services"
authService := services.NewAuthService("/path/to/storage")
user, err := authService.EnsureAuthUser("oauth", "google", token, userInfo)

// Recommended: Use oneauth directly (v0.1.x sub-module imports)
import (
    "github.com/panyam/oneauth/federatedauth"
    "github.com/panyam/oneauth/stores/gorm"
)
config := federatedauth.EnsureAuthUserConfig{
    UserStore:     gorm.NewUserStore(db),
    IdentityStore: gorm.NewIdentityStore(db),
    ChannelStore:  gorm.NewChannelStore(db),
    UsernameStore: gorm.NewUsernameStore(db), // Optional
}
ensureUser := federatedauth.NewEnsureAuthUserFunc(config)
user, err := ensureUser("oauth", "google", token, userInfo)
```

## Quick Start

See the docs site, https://panyam.github.io/goapplib/, for how to use it.

```go
// 1. Define ViewContext
type ViewContext struct {
    ClientMgr *services.ClientMgr
}

// 2. Define Page
type HomePage struct {
    goal.BasePage
}

func (p *HomePage) Load(r *http.Request, w http.ResponseWriter, vc *ViewContext) (error, bool) {
    p.Title = "Home"
    return nil, false
}

// 3. Setup App
vc := &ViewContext{ClientMgr: services.NewClientMgr()}
templates := goal.SetupTemplates("./templates")
app := goal.NewApp(vc, templates)

// 4. Register Routes
mux := http.NewServeMux()
goal.Register[*HomePage](app, mux, "/")

// 5. Serve
http.ListenAndServe(":8080", mux)
```

## Template Installation

Since Go modules can't export static files, copy or symlink the templates directory:

```bash
# Option 1: Symlink
ln -s $(go list -m -f '{{.Dir}}' github.com/panyam/goapplib)/templates ./templates/goapplib

# Option 2: Copy
cp -r $(go list -m -f '{{.Dir}}' github.com/panyam/goapplib)/templates ./templates/goapplib
```

Then configure template loader with fallback:
```go
templates := goal.SetupTemplates(
    "./templates",                    // Your overrides
    "./templates/goapplib",             // Library defaults
)
```

## Next Steps

- [x] Publish to github.com/panyam/goapplib
- [x] Add middleware utilities (rate limiting)
- [x] Add UsersService with multi-backend support (FS, GORM, GAE)
- [x] Add AuthService integration with oneauth
- [ ] Add more component templates
- [ ] Add form helpers
