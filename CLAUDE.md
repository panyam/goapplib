# goapplib

A Go web-app framework (server-rendered pages, mixins, htmx, templates through templar) with four TS packages: `tsappkit`, `tsappkit-solid`, `tsappkit-dock` and `tsappkit-walk`. SUMMARY.md has the overview, and the docs site (https://panyam.github.io/goapplib/, built from `docsite/`) has the guides. Where each line of work stopped is in NEXTSTEPS.md.

## Where things are

Each of these directories has a CLAUDE.md with its own gotchas, loaded when a session works there:

- `exercise/`: the browser exercises (`make exercise-wasmhost`, `-islands`, `-worker-state`, `-tour`) and their `pending`/XPASS convention, plus `make exercise-storage`, which has no browser.
- `docsite/`: the site, its demos, and `make exercise-docsite`.
- `wasmhost/`: Go handlers in a Web Worker, and which piece fits which problem.
- `tsappkit/`, `tsappkit-solid/`, `tsappkit-dock/`, `tsappkit-walk/`: the npm packages.
- `templates/`: the fields `BasePage.html` expects, and live template actions in comments.
- `scripts/`: releasing and npm publishing.
- `storage/`: the storage module (mounts, connections, blobs), its nested backend modules, and its fakes.
- `telemetry/`: OpenTelemetry for any app (tap, relay, hub, its image and chart).
- `devstack/`: the local stacks every app on a machine shares (`make lgtm`, `make dbs`).

## Commands

- `make setup` (or `make hooks`) installs local-ci's pre-push hook. `make test` runs the Go tests, the wasmhost tests as wasm under Node (`make wasm-test`, needs `node`), and each TS package's tests.
- CI lives in `scripts/ci.sh`. `make ci` runs every group, and each `test.yml` job sets up tools and runs one `make ci-<group>`. A new CI command goes in `ci.sh`, never in YAML: `scripts/local-ci check-workflows` fails otherwise (panyam/ci-actions local-ci).
- `make go-test` runs the Go tests of the root and of every nested module (`scripts/go-modules.sh`). The pre-push hook runs it through `make prepush`.
- `make exercise-<name>` runs one browser exercise in headless Chromium; CI runs all of them on every PR.
- `make vulncheck` scans the root and each published module with a pinned govulncheck. A weekly workflow runs it and files a P1 issue on a finding. Each go.mod keeps `go 1.26.9` as the floor for importers and builds on `toolchain go1.27.5`.
- `~/.claude/skills/retriage/queue.sh` shows what's next.

## Versions and releases

- goapplib, its nested Go modules (`storage` and its backends, `telemetry`) and the four TS packages share the version in `VERSION`. `dsmigrate` has its own version line in `.dagbump.yaml`: oneauth requires it, and goapplib requires oneauth, so one shared unit would make a cycle. `make tag-next` bumps all of them at release (`scripts/CLAUDE.md`), and CI checks they agree (`scripts/check-versions.sh`). A PR bumps `VERSION` only when CI's `npm-dry-run` asks: the first PR after a release that changes a TS package bumps every version line, as 65e3aa7 did. A release tags each module its `.dagbump.yaml` unit lists as `<dir>/vX.Y.Z` beside `vX.Y.Z`, so a new module needs a line there (#347).
- A dependency two modules share moves in all of them at once, since an app importing both gets the higher version (oneauth, for one).
- Run `go get dep@vX` only in modules whose go.mod already lists dep, then `go mod tidy` in each. In a module without it, `go get` raises unrelated indirects (s3 got x/tools and testify in #229).
- Bumps are patches by default, even for new API. Ask before a minor.
- `dsmigrate` upgrades Datastore entities on read and by backfill; `make test-datastore` runs its emulator tests (docsite page `reference/dsmigrate`).
- When a capability lands, tag a release. A `v*` tag publishes the TS packages. `scripts/CLAUDE.md` has the steps and the publishing traps.
- Consumers bump to the tag: `panyam/thambura`, `panyam/agni`, `panyam/diffpp`, `turnforge/lilbattle`. File an upgrade ticket in each one a release helps.

## Issues and missions

The conventions are in `~/.claude/skills/retriage/CONVENTIONS.md`.

- A new issue gets a priority (`P0`–`P3`), plus either a `mission_<slug>` label with a blocked-by link from its mission, or `waiting` with its trigger in the body. Never both P and `waiting`.
- Consumers' problems pick the next work (decided 2026-10-06). A lift from an app is `waiting` until a second app needs it, and the body names that app.
- Each mission is worked in its own worktree. `MISSION=mission_<slug> ~/.claude/skills/retriage/queue.sh` filters the queue.

## Repo-wide gotchas

- **pnpm 12.** Each TS package needs `allowBuilds: {esbuild: true}` in its own `pnpm-workspace.yaml`, or `pnpm install --frozen-lockfile` fails on esbuild. A consumer installing a release only hours old gets a `minimumReleaseAgeExclude` entry; that's expected.
- **esbuild is overridden to `^0.28.1`** in each package's `pnpm-workspace.yaml`, since tsup 8.5 still asks for `^0.27`, which has an advisory. Delete the override once tsup moves to 0.28.
- **`go build` fails in a worktree** with `error obtaining VCS status: exit status 128`, since this clone is a bare repo with worktrees. Pass `-buildvcs=false`.
- **`buf generate` in `protos/` rewrites every file in `gen/`**, since the local plugins have drifted from the ones that made it. Keep only the files a new proto adds and restore the rest (#298).
- **PR images** go on the orphan `pr-assets` branch under the PR number and are linked by commit (`https://github.com/panyam/goapplib/raw/<sha>/63/x.png`), so `main` carries no binaries.
- **One PR closing two issues needs "Closes" before each** ("Closes #111, closes #95"). Check `gh pr view N --json closingIssuesReferences` after opening. If it's empty, save the body again with `gh pr edit --body-file` (#235 needed that).
- **A PR with merge conflicts runs no `pull_request` workflows**, while CodeQL still reports green. If `test` is missing from a PR's checks, check `mergeable` first.
- **A PR stacked on another branch runs only `build`, and its "Closes" doesn't link**, because `test.yml` runs on PRs into `main`. After the base PR merges and GitHub retargets it to `main`, save the body again so "Closes" links, and merge `main` in if it conflicts.
