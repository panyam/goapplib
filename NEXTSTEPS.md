# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- No active mission. Nothing ready is above P3. #299 (signed-URL redirect) waits for an app that serves straight from a bucket, and its body records what each cloud needs to sign. The team runs on Azure, and Azure can sign with the credentials `azblobblobs` already holds.
- v0.8.13 is the latest tag (2026-12-09): `App.PathPrefix`, `app.Path` and the `path` template function, with goapplib's templates writing their URLs through it, plus `SetupTemplatesFS` and `templates.FS` (#306, closing #147). EntityListing's search and sort controls now send `q` and `sort`. The views and htmx guides run the games and listing examples live, as wasm behind a service worker. The site underlines links in running text, and `run.mjs` runs axe's `color-contrast` and `link-in-text-block` on every page and demo frame (#305, closing #302). thambura and excaliframe vendor `ProfilePage.html`, and their next copy needs `path` in their FuncMap. Since that tag, main has #309 (closing #307): the games demo logs in and creates a game, the routing and templates guides embed their apps, and goapplib requires templar v0.1.7, so `cleanFS` is gone. A release would carry the templar bump to consumers.
- v0.8.12 (2026-12-09): `BlobRef` in `protos/goapplib/v1/blobs.proto` and tsappkit's `fetchBlob` (#304, closing #298). `release.sh` now pushes `protos/` to `buf.build/goal/goapplib`, and v0.8.12 is its first labelled commit. panyam/agni#2242 has a comment with the buf dep for `BlobRef`.
- v0.8.11 (2026-12-09): `KeyboardShortcutManager.listenTo(doc)` hears keys in a popout window, with `?` and the indicator drawn there (#303, closing #301). A drawer tab opens its ⋯ menu on Shift+F10 or the context-menu key, and Escape with a menu open closes only the menu (#258). panyam/agni#2175 has a comment with the `onDocument` snippet. #258's axe findings moved to #302 (P3).
- v0.8.10 (2026-12-08): `blobs.Handler` serves a blob by hash without holding it, with encoded copies, an `Allow` hook and signed tokens, and `blobs.MemoryCache` (#300, closing #297). `Store` gained `Stat`, `PutEncoded` and `OpenEncoded`, which breaks stores outside the repo. agni upgrades in panyam/agni#2242 (its `laterBlobs` must forward the new methods), under its mission panyam/agni#2191.
- v0.8.9 (2026-12-08): Pop out for any dock panel, `onDocument`, docked restore, tsappkit-solid's `solidPopoutEvents()` and goapplib's `PopoutPage()` (#295 and #296, closing #294). panyam/agni#2175 builds on it after #2242.
- v0.8.8 (2026-12-08): `ProfilePage.html` loads on its own and the logout forms take a CSRF field (#292), and drawer tabs drop onto the grid and drag by touch (#293). It requires templar v0.1.6 (panyam/templar#15). thambura and excaliframe vendor `ProfilePage.html` and haven't moved to templar v0.1.6. panyam/templar#14 (re-rendering a loaded template) is open there.
- v0.8.3 to v0.8.7: `PrecompressedFileServer` and the `immutable` cache (#284, #289), wasmhost seeds and the build id (#285), `KeyboardShortcutManager` (#291) and several drawers per edge (#287). agni adopts them in panyam/agni#2165 and panyam/agni#2166, after its v0.8.x bump in panyam/agni#2125.
- v0.8.0 to v0.8.2: `wasmhost` links no `net/http` (#274), and logout is a POST form (#276). leetcoach upgrades in panyam/leetcoach#48, sdl can switch its worker (panyam/sdl#127), and thambura's vendored templates are noted on panyam/thambura#213.
- Waiting on consumers to port onto tsappkit-dock 0.7.11: panyam/diffpp#172 and turnforge/lilbattle#203. lilbattle#203 also needs lilbattle's dockview 1.17 upgraded to 4.13+ first. lilbattle#201 (the v0.7.3 upgrade) is still open. #146 waits on lilbattle's mobile port.
- Waiting: content services (#6–#9, #13–#15, #17), #18, #19, #28, #29, #43, #44, #49, #56, #64, #82, #83, #118, #146, #223, #225, #299.
- This run: merged #305 and #306 and released v0.8.13. GitHub answered `release.sh`'s first push with a 500, so the tags, the BSR push and the release were finished by hand. No branch threads are open.

## Across threads

- Closed missions (#33, #34, #60, #74, #91, #150) keep their exercises in CI as regression checks. `mission_server_nav` (#40, #38) was considered on 2026-10-06 and not started, since no consumer asked for it.
- goapplib requires oneauth v0.3.29, and storage requires oneauth/oauth2 v0.3.29. Every go.mod keeps `go 1.26.9` as importers' floor and builds on `toolchain go1.27.4`. thambura, diffpp and lilbattle get an upgrade ticket when they next bump goapplib.
- CodeQL alert 9 (`go/request-forgery` on the SNS certificate fetch) is dismissed as a false positive, as alert 7 was. The URL is checked against `sns.<region>.amazonaws.com` before any request.
