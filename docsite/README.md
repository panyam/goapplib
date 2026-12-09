# goapplib's documentation site

The site at https://panyam.github.io/goapplib/, built with [s3gen](https://github.com/panyam/s3gen).
This directory is its own Go module, so s3gen and its dependencies never reach goapplib's. Its
layout and tests follow jaala's docsite, which follows agni's.

## Commands

```sh
make -C docsite run       # serve at http://localhost:8085/goapplib/ (builds once; restart after an edit)
make -C docsite build     # bundle the demos and build into docsite/dist
make -C docsite test      # build, then the Go tests: templates parse, nav is wired, links resolve
make exercise-docsite     # mission #91's exercise: test, then run every page and demo in headless Chromium
```

`.github/workflows/docs.yml` runs the exercise and deploys `dist/` to Pages on each published release.
The exercise needs Chromium for playwright-core; locally it uses `~/.cache/ms-playwright`, and
`pnpm exec playwright-core install chromium` in this directory fetches it.

## Layout

- `content/` holds the pages, as Markdown with YAML front matter (`title`, `description`). A
  directory is a section, and its `index.md` is the section's landing page.
- `content/HeaderNavLinks.json` is the header nav, and `content/SiteMetadata.json` the site's name,
  description and links.
- `templates/` holds the page layout: `BasePage.html` with `Header`, `Sidebar`, `Content` and
  `Footer`, and one `nav/<Section>Nav.html` per section for its sidebar.
- `static/` is copied into the build as is: the stylesheet, the scripts for code blocks and the
  header dropdowns, and the demos' bundles (`static/demos/`, built, not checked in).
- `demos/` holds the live demos' sources, and `build.mjs` bundles them.
- `main.go` configures s3gen and the template functions pages can call; `demos.go` is `demo`.

## Adding a page

1. Write `content/<section>/<slug>.md` with a `title` and a `description`.
2. Link it from `content/<section>/index.md`.
3. Add it to `templates/nav/<Section>Nav.html`.
4. If the section has a header dropdown, add it to `content/HeaderNavLinks.json`.

A new section also needs its nav template included at the top of `templates/Sidebar.html` and a
`Contains $currentPath "/<section>/"` branch dispatching to it, plus an entry in the header nav.
`nav_test.go` checks each of these, so a missed edit fails `make test`.

Content goes through Go's text/template before Markdown, so a stray `{{` in a code sample blanks
the page (`template_test.go` catches it). In a Go sample, put a composite literal's inner brace on
its own line.

## Live demos

A demo is a small browser app in `demos/<name>/`: an `index.html` that loads `main.js`, and a
`main.ts` that `build.mjs` bundles with esbuild. A page embeds it with `{{ demo "<name>" }}`, or
`{{ demo "<name>" 320 }}` for a frame 320 px tall, on a line of its own. The build fails if the page
names a demo with no source.

Each demo runs in its own iframe, so it has its own document, globals and styles, and opens on its
own as a plain page. The frame is same-origin and shares the page's main thread, so it separates a
demo rather than sandboxing it. Heavy work belongs in a worker, as it would in an app.

A demo imports `demos/_lib/frame.ts`, which gives the frame the site's theme, and calls `ready()`
once it works or `failed(why)` if it doesn't. `run.mjs` waits up to 30 seconds for one of them on
every demo, and fails the run on an error or on silence. A demo can import goapplib's TS straight
from the repo (`../../../tsappkit/src/...`), the way the exercises do, so it shows the code on
`main` rather than the last npm release.

### Demos with Go in a worker

A demo with a `wasm/` directory (a `main` package with `//go:build js && wasm`) gets three more
files from `build.mjs`: its Go built as `app.wasm`, `wasm_exec.js` from the same Go toolchain, and
tsappkit's wasmhost worker as `worker.js`, bundled from `tsappkit/src/wasmhost/worker.ts`. All three
are versioned by content hash, and the demo reaches them through `assets` from `_lib/frame.ts`:
`startWorker({ ...assets, ns: "files" })`. The Go builds in this module, which requires goapplib
with `replace ../`, so a demo can import the exercises' services (`exercise/wasmhost/service`,
`exercise/workerstate/service`) and runs against the goapplib on `main`. A demo that imports the
exercises' generated Connect code gets `@bufbuild/*` and `@connectrpc/*` from this package, never
from the exercise's own `node_modules` (the one-copy plugin in `build.mjs`).

### Whole-app demos

A demo with a `wasm/` directory and an `sw.ts` runs one of the example apps in a frame, links,
forms and htmx included. `wasm/main.go` mounts the app's handler under its `PathPrefix`, and `sw.ts`
is one line, `import "../_goalapp/sw"`. `build.mjs` bundles it as `sw.js`, which keeps one URL
across builds, since the browser checks that URL for updates. It also copies htmx, and writes a
Tailwind build of goapplib's templates and the examples' templates as `tailwind.css`. The service
worker serves both in place of the CDN and `/static/css/tailwind.css`. `main.ts` calls
`startApp(ns, frame)` from `_goalapp/goalapp.ts`, opens a path with `app.open("games/")`, and
checks the app through the frame's document. `demos/games/` and `demos/listing/` are the two.

### Island demos

A demo with a `page/` directory is an island page, rendered by Go the way an app's server renders
one. `page/` is a Go `main` that calls `internal/islanddemo.Main` with a `page.Spec` and an embedded
template defining `page`. `build.mjs` bundles the demo with `--splitting` and a metafile, so each
`lazy` island is its own chunk, then runs `page/` to write `index.html` with the spec
(`PageSpecScript`) and the preload links (`IslandPreloads`, from `page.LoadEsbuildMetafile`).
Solid islands (`.tsx`) build with `esbuild-plugin-solid`, and `build.mjs` fails a demo that bundles
a second `solid-js` or tsappkit from npm.

A frame sizes itself to its content (`_lib/frame.ts`), so the height a page gives `demo` is only the
first guess.

## Examples

Go code a guide page shows as a whole app lives in `examples/<name>/`, a package in this module
that builds against the goapplib checkout (`replace ../`). The page includes the files with
`{{ includeFileText "examples/<name>/app.go" }}`, so a reader copies what CI built, and the
package's tests render it. `make test` runs `go vet ./...` too, which type-checks an example's
`main`, since a package with no tests isn't compiled by `go test`.

## The Go API reference

`content/reference/api.md` is generated: `{{ apiref "page" }}` (in `apiref.go`) reads that package
of this checkout with `go/doc` at build time and writes every exported declaration with its doc
comment, its build constraint if its file has one, and a guide link from `apiGuides`. A package is
documented once it's in `apiPackages`. `apiref_test.go` lists each package's exported names with
`go/ast`, separately from `go/doc`, and fails if one has no anchor on the page, so a new export
shows up without anyone editing the page, and the reference can't drift. Point `apiGuides` at a
guide anchor when a page starts teaching a symbol; the link test checks the anchor exists.

## The exercise

`run.mjs` serves `dist/` under `/goapplib/` the way Pages does, loads every page, fails on a page
error or a non-200, and runs every demo. Screenshots of each demo land in `dist-screenshots/`, and
CI keeps them as the `docsite-screenshots` artifact. It also checks for what mission #91 still
needs (the islands demos, the rest of the guide's pages, and retiring the old guides). Those checks
sit in `pending` with their ticket. A pending check that fails is reported without failing the run,
and one that passes fails it (`XPASS`), so the PR that makes it pass takes it off the list.
