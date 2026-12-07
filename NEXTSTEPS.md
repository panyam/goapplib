# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- No active mission. goapplib's storage work for agni's `mission_linked_sources` (panyam/agni#1722) shipped in v0.7.26.
- main is at 0.8.4 and not tagged yet. It adds several drawers per edge, drawer drag-and-drop, and drawer slide animation to tsappkit-dock (#287, closing #286). After the v0.8.4 tag, file an upgrade ticket on agni for panyam/agni#2189. agni builds its rail chips from `dock.drawers("right")`, and the `dock-rail` docsite demo shows the pattern.
- v0.8.3 (2026-12-07). It adds `PrecompressedFileServer`, the `immutable` answer cache (#284), wasmhost seeds, `buildid` and `StampBuild`/`BuildWatch` (#285). agni adopts them in panyam/agni#2165 (static server and cache, mission_board_open) and panyam/agni#2166 (seeds and build id, mission_light_server), both after its v0.8.x bump in panyam/agni#2125.
- v0.8.2 (2026-12-06): the header, drawer and `ProfileActions` log out with a POST form (#276, closing #275). leetcoach upgrades in panyam/leetcoach#48, and thambura's vendored templates are noted on panyam/thambura#213. v0.8.1 moved oneauth to v0.3.29. v0.8.0 (2026-12-04): `wasmhost` links no `net/http` now, and `http.Handler` support moved to `wasmhost/httphost` (#274, closing #273). agni has to move its call sites when it bumps (panyam/agni#2125). sdl can switch its worker to `wasmhost.Handler` and `wasmhost.Fetch` (panyam/sdl#127). v0.7.52 added the header's `HeaderDrawerAuth` block, which unblocks panyam/sdl#96. Notation runs the content-services authz from v0.7.42 (panyam/notation#324). No other consumer uses the content services.
- Waiting on consumers to port onto tsappkit-dock 0.7.11: panyam/diffpp#172 and turnforge/lilbattle#203. lilbattle#203 also moves the mobile viewer off the deprecated `MobileBottomDrawer`, and needs lilbattle's dockview 1.17 upgraded to 4.13+ first. lilbattle#201 (the v0.7.3 upgrade) is still open. #146 waits on lilbattle's mobile port.
- Waiting: content services (#6–#9, #13–#15, #17), #18, #19, #28, #29, #43, #44, #49, #56, #64, #82, #83, #118, #146, #223 (parallel fetches and live tests for bucket views), #225 (lazy bucket views, which #242 did for GitHub through `FetchingLocalizer`), #278 (a CSRF token in the logout forms), #288 (dropping a drawer tab onto the grid, and dragging by touch).
- This run: closed out dock/drawers-286 (PR #287 merged). No branch threads are open.

## Across threads

- Closed missions (#33, #34, #60, #74, #91, #150) keep their exercises in CI as regression checks. `mission_server_nav` (#40, #38) was considered on 2026-10-06 and not started, since no consumer asked for it.
- goapplib requires oneauth v0.3.29, and storage requires oneauth/oauth2 v0.3.29. Every go.mod keeps `go 1.26.9` as importers' floor and builds on `toolchain go1.27.4`. thambura, diffpp and lilbattle get an upgrade ticket when they next bump goapplib.
- CodeQL alert 9 (`go/request-forgery` on the SNS certificate fetch) is dismissed as a false positive, as alert 7 was. The URL is checked against `sns.<region>.amazonaws.com` before any request.
