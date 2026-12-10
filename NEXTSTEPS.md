# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- 2026-12-10: CI runs in `CI_MODE=local` on local-ci v0.5.0 (PR #331): local-ci-serve on this Mac runs `make ci` for pushes and new heads of main, and a fork's PR still runs on GitHub. Dashboard: http://localci:7317, pipeline: http://localci:7317/pipeline.
- No active mission. #312 (`blobs` SignedBy) is the ready P2. #322 has no priority yet; release.sh tagged dsmigrate again on v0.8.23.
- v0.8.23 is the latest tag (2026-12-09). CI's `windows` job runs the storage tests on Windows, and its first run fixed `Dir.Put`'s concurrent-rename race and the folder `fs.FS`'s backslash names (#325, closing #324). agni upgrades in panyam/agni#2321, under its mission panyam/agni#2275.
- Consumer tickets still open from earlier releases: panyam/agni#2166 (seeds and build id), panyam/leetcoach#48, and panyam/thambura#213 (vendored templates; thambura and excaliframe still vendor `ProfilePage.html`, and their next copy needs `path` in their FuncMap). panyam/templar#14 (re-rendering a loaded template) is open there.
- Waiting on consumers to port onto tsappkit-dock 0.7.11: panyam/diffpp#172 and turnforge/lilbattle#203. lilbattle#203 also needs lilbattle's dockview 1.17 upgraded to 4.13+ first. lilbattle#201 (the v0.7.3 upgrade) is still open. #146 waits on lilbattle's mobile port.
- Waiting: content services (#6–#9, #13–#15, #17), #18, #19, #28, #29, #43, #44, #49, #56, #64, #82, #83, #118, #146, #223, #225, #267, #283, #310.
- This run: merged #325 and released v0.8.23. Dropped the v0.8.0–v0.8.14 release lines whose consumer tickets closed. No branch threads are open.

## Across threads

- Closed missions (#33, #34, #60, #74, #91, #150) keep their exercises in CI as regression checks. `mission_server_nav` (#40, #38) was considered on 2026-10-06 and not started, since no consumer asked for it.
- goapplib and storage require oneauth v0.4.1. Every go.mod keeps `go 1.26.9` as importers' floor and builds on `toolchain go1.27.4`. thambura, diffpp and lilbattle get an upgrade ticket when they next bump goapplib.
- CodeQL alert 9 (`go/request-forgery` on the SNS certificate fetch) is dismissed as a false positive, as alert 7 was. The URL is checked against `sns.<region>.amazonaws.com` before any request.
