# Releasing and publishing

goapplib, its nested Go modules, `@panyam/tsappkit`, `@panyam/tsappkit-solid` and `@panyam/tsappkit-dock` share the version in `VERSION`. A PR that bumps one bumps all of them, and the release tag is that version. `check-versions.sh` checks it in CI, and `publish.yml` runs it with the tag before publishing anything. It also fails when a nested module requires another of this repo's modules at a version other than `VERSION`.

`go-modules.sh` lists the nested Go modules: every `go.mod` below the root except `docsite/`. `storage` and `storage/backends/{gorm,gae}` are on it, and a new module joins it without any script edit. A new module also needs a line in a `.dagbump.yaml` unit, since `make tag-next` tags only those, and `check-versions.sh` fails until it has one (telemetry shipped untagged in v0.8.28).

## Cutting a release

1. `make tag-next` cuts the next patch on a clean, green main, and devci runs it after each green run on main. It runs dagbump (`.dagbump.yaml`), which bumps `VERSION` and the package.json versions, runs the `pre_tag` hooks (`pin-docs.sh`, `check-versions.sh`), commits "release: vX.Y.Z", tags `vX.Y.Z` and `<dir>/vX.Y.Z` for each module its unit lists, and pushes. It makes no GitHub release. Bumps are patches by default; ask before a minor. `release.sh` still works by hand, but it tags every module `go-modules.sh` lists, dsmigrate included, which has its own version line.
2. `pin-docs.sh` moves the docs' version pins: `go get ...@vX.Y.Z` in README.md and getting-started, templar's `ref:`, and the version example in each package README. A new pin in the docs needs a pattern there. Don't pin the package READMEs between releases. They're npm pages, so a README change at a version already on npm fails `npm-publish.sh`'s same-contents check.
3. `go run github.com/panyam/devloop/cmd/dagbump@v0.8.4 publish` publishes the newest tag as a GitHub release, and that runs `publish.yml` (npm) and `otelhub.yml` (the hub image and chart). Watch them with `gh run watch`. If one doesn't start, run `gh workflow run <file> --ref vX.Y.Z`.
4. File an upgrade ticket in each consumer that needs the release: `panyam/thambura`, `panyam/agni`, `panyam/diffpp`, `turnforge/lilbattle`.

## How publishing works

- `npm-publish.sh` builds, tests and publishes each package whose version isn't on npm yet, tsappkit first. A version already on npm with the same contents is skipped. One with different contents fails, so the first PR after a release that changes a package bumps all four. CI runs `DRY_RUN=1 npm-publish.sh` on every PR.
- npm accepting the publish counts as success. The script waits 2 minutes for `npm view` and otherwise warns; npm can take up to half an hour (v0.6.8's tsappkit-solid took 29 minutes). Don't re-run a publish npm accepted, since it refuses the same version.
- Auth is npm trusted publishing, so there's no token. A failed run can be retried from the Actions tab. Each package names `panyam/goapplib` and `publish.yml` as its publisher, set with `npx npm@latest trust github <package> --repo panyam/goapplib --file publish.yml --allow-publish` (login and OTP). A new package can't get trust before it exists, so its first version fails with `E404 Not Found - PUT` and is published by hand (`npm publish --access public --otp=<code>`), then given the trust. tsappkit-dock went through this at 0.7.8.
- `check-readmes.mjs` (CI) fails when a package README, its npm page, doesn't name an entry point in `exports` or links a docsite page, heading or repo file that doesn't exist.
- A published release also runs `otelhub.yml`, which runs `otelhub-publish.sh publish vX.Y.Z`: the image `ghcr.io/panyam/goapplib-otelhub` for amd64 and arm64, and the chart `oci://ghcr.io/panyam/charts/telemetry-hub` (#341). The chart in the checkout is 0.0.0 with the image tag `unreleased`, and packaging stamps both. Both packages came out public on the first publish (v0.8.29), since the workflow pushes them from this public repo; an anonymous pull of each returns 200. CI's test group runs `otelhub-publish.sh check`.
- The repo is Apache-2.0 since v0.6.9, and each npm package carries its own `LICENSE`.
