# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- No active mission. goapplib's storage work for agni's `mission_linked_sources` (panyam/agni#1722) shipped in v0.7.26.
- v0.8.8 is the latest tag (2026-12-08). `ProfilePage.html` loads on its own (#292, closing #277), the logout forms call an empty `LogoutCsrfField` an app fills with its CSRF token (#292, closing #278), and tsappkit-dock takes drawer tabs dropped onto the grid and dragged by touch (#293, closing #288). It requires templar v0.1.6 (panyam/templar#15). thambura and excaliframe vendor `ProfilePage.html` and haven't moved to templar v0.1.6.
- v0.8.5 to v0.8.7: a host can read what the `immutable` cache holds (#289), goapplib moved to oneauth v0.3.30, and `KeyboardShortcutManager` honours modifiers and styles its own help (#291). v0.8.4 added several drawers per edge to tsappkit-dock (#287); agni bumps in panyam/agni#2192, which unblocks panyam/agni#2189.
- v0.8.3 (2026-12-07). It adds `PrecompressedFileServer`, the `immutable` answer cache (#284), wasmhost seeds, `buildid` and `StampBuild`/`BuildWatch` (#285). agni adopts them in panyam/agni#2165 (static server and cache, mission_board_open) and panyam/agni#2166 (seeds and build id, mission_light_server), both after its v0.8.x bump in panyam/agni#2125.
- v0.8.0 to v0.8.2: `wasmhost` links no `net/http`, and `http.Handler` support moved to `wasmhost/httphost` (#274). agni moves its call sites in panyam/agni#2125, and sdl can switch its worker (panyam/sdl#127). Logout is a POST form (#276). leetcoach upgrades in panyam/leetcoach#48, and thambura's vendored templates are noted on panyam/thambura#213.
- Waiting on consumers to port onto tsappkit-dock 0.7.11: panyam/diffpp#172 and turnforge/lilbattle#203. lilbattle#203 also moves the mobile viewer off the deprecated `MobileBottomDrawer`, and needs lilbattle's dockview 1.17 upgraded to 4.13+ first. lilbattle#201 (the v0.7.3 upgrade) is still open. #146 waits on lilbattle's mobile port.
- Waiting: content services (#6–#9, #13–#15, #17), #18, #19, #28, #29, #43, #44, #49, #56, #64, #82, #83, #118, #146, #223 (parallel fetches and live tests for bucket views), #225 (lazy bucket views, which #242 did for GitHub through `FetchingLocalizer`).
- This run: merged #292 and #293, released v0.8.8 and templar v0.1.6. No branch threads are open. Ignored the stale copy on `origin/dock/drawers-286` (PR #287 merged).

## Across threads

- Closed missions (#33, #34, #60, #74, #91, #150) keep their exercises in CI as regression checks. `mission_server_nav` (#40, #38) was considered on 2026-10-06 and not started, since no consumer asked for it.
- goapplib requires oneauth v0.3.29, and storage requires oneauth/oauth2 v0.3.29. Every go.mod keeps `go 1.26.9` as importers' floor and builds on `toolchain go1.27.4`. thambura, diffpp and lilbattle get an upgrade ticket when they next bump goapplib.
- CodeQL alert 9 (`go/request-forgery` on the SNS certificate fetch) is dismissed as a false positive, as alert 7 was. The URL is checked against `sns.<region>.amazonaws.com` before any request.
