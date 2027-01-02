# goapplib Makefile
#
# Usage:
#   make setup    - Configure git hooks and local dev environment
#   make test     - Run all tests
#   make ci       - Run all of CI, as GitHub runs it (scripts/ci.sh)
#   make help     - Show available targets

.PHONY: setup hooks prepush ci ci-test ci-exercise-wasmhost ci-exercise-islands ci-exercise-worker-state ci-exercise-tour ci-exercise-walk ci-azurite ci-exercise-storage ci-exercise-devstack ci-exercise-hub-kind ci-windows test go-test vulncheck test-datastore wasm-test exercise-wasmhost exercise-wasmhost-gen exercise-islands exercise-worker-state exercise-docsite exercise-tour exercise-walk exercise-storage exercise-devstack exercise-hub-kind help

GOROOT_WASM := $(shell go env GOROOT)/lib/wasm
EXERCISE := exercise/wasmhost
ISLANDS := exercise/islands
WORKERSTATE := exercise/workerstate
TOUR := exercise/tour
# One build id for the worker-state wasm and the seed built for it, as an app's Makefile would stamp both.
WORKERSTATE_ID := workerstate-$(shell date +%s)

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

setup: hooks ## Configure git hooks and local dev environment

# local-ci's pre-push hook (scripts/local-ci). It runs make prepush, or make ci when the repo's
# CI_MODE is local. An older setup pointed core.hooksPath at .githooks, so that's unset first.
hooks: ## Install local-ci's pre-push hook in this clone
	@[ "$$(git config --get core.hooksPath)" != .githooks ] || git config --unset core.hooksPath
	scripts/local-ci install-hook

prepush: go-test ## What the pre-push hook runs while CI runs on GitHub

# Each job in .github/workflows/test.yml runs one ci-<group>; make ci runs them all (scripts/ci.sh).
ci: ## Run all of CI
	scripts/ci.sh all
ci-test ci-exercise-wasmhost ci-exercise-islands ci-exercise-worker-state ci-exercise-tour ci-exercise-walk ci-azurite ci-exercise-storage ci-exercise-devstack ci-exercise-hub-kind ci-windows:
	scripts/ci.sh $(@:ci-%=%)

test: go-test ## Run all tests
	$(MAKE) wasm-test
	cd tsappkit && pnpm install --frozen-lockfile && pnpm test
	cd tsappkit-solid && pnpm install --frozen-lockfile && pnpm test
	cd tsappkit-dock && pnpm install --frozen-lockfile && pnpm test
	cd tsappkit-walk && pnpm install --frozen-lockfile && pnpm test

go-test: ## Run the Go tests in the root module and each nested module (scripts/go-modules.sh)
	go test ./...
	for m in $$(scripts/go-modules.sh); do (cd $$m && go vet ./... && go test ./...) || exit 1; done

# The pinned scanner, run in the root module and each published nested module. The weekly
# vulncheck workflow runs this (panyam/ci-actions#11). docsite isn't published, so it isn't scanned.
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.10.0

vulncheck: ## Scan the root module and each published nested module for known vulnerabilities
	$(GOVULNCHECK) ./...
	for m in $$(scripts/go-modules.sh); do (cd $$m && $(GOVULNCHECK) ./...) || exit 1; done

test-datastore: ## Run the Datastore backend tests against a local emulator (CI skips them)
	scripts/test-datastore.sh

# The azblob driver's tests skip without an Azurite to run against. This target starts one in
# Docker, runs them, and stops it. --skipApiVersionCheck lets a newer SDK talk to it.
AZURITE_PORT ?= 10000
AZURITE_NAME ?= goapplib-azurite-$(AZURITE_PORT)
test-azurite: ## Run the azblob driver's tests against Azurite in Docker
	docker rm -f $(AZURITE_NAME) >/dev/null 2>&1 || true
	docker run -d --rm --name $(AZURITE_NAME) -p $(AZURITE_PORT):10000 mcr.microsoft.com/azure-storage/azurite \
		azurite-blob --blobHost 0.0.0.0 --skipApiVersionCheck --loose >/dev/null
	until curl -s -o /dev/null http://127.0.0.1:$(AZURITE_PORT)/; do sleep 1; done
	cd storage/drivers/azblob && AZURITE_BLOB_URL='http://127.0.0.1:$(AZURITE_PORT)/{account}' go test -count=1 ./...; \
		status=$$?; docker rm -f $(AZURITE_NAME) >/dev/null; exit $$status

# The timeout matters: a wasmhost export that blocks the event loop hangs rather than failing. The
# test binary runs under an empty environment because wasm_exec_node.js copies the environment into
# the wasm's memory and refuses one over its limit ("total length of command line and environment
# variables exceeds limit"), which a busy shell's passes.
wasm-test: ## Run the wasmhost tests as wasm under Node
	env -i PATH="$(GOROOT_WASM):$$PATH" HOME="$$(mktemp -d)" GOCACHE="$$(go env GOCACHE)" GOMODCACHE="$$(go env GOMODCACHE)" \
		GOOS=js GOARCH=wasm go test -timeout 60s ./wasmhost/...

exercise-wasmhost: ## Mission #33 exercise: a toy Connect service as wasm in a Web Worker, in headless Chromium
	cd $(EXERCISE) && pnpm install --frozen-lockfile
	mkdir -p $(EXERCISE)/dist
	GOOS=js GOARCH=wasm go build -buildvcs=false -o $(EXERCISE)/dist/files.wasm ./$(EXERCISE)/wasm
	cp -f "$(GOROOT_WASM)/wasm_exec.js" $(EXERCISE)/web/index.html $(EXERCISE)/dist/
	cd $(EXERCISE) && pnpm exec esbuild web/main.ts --bundle --format=esm --outfile=dist/main.js --log-level=warning
	cd $(EXERCISE) && pnpm exec esbuild ../../tsappkit/src/wasmhost/worker.ts --bundle --format=iife --outfile=dist/worker.js --log-level=warning
	cd $(EXERCISE) && node run.mjs

exercise-wasmhost-gen: ## Regenerate the exercise's Go and TS code from its proto
	cd $(EXERCISE) && pnpm install --frozen-lockfile
	cd $(EXERCISE)/proto && buf generate

exercise-islands: ## Mission #60 exercise: a page whose islands load and mount by strategy, in headless Chromium
	cd $(ISLANDS) && pnpm install --frozen-lockfile
	mkdir -p $(ISLANDS)/dist
	go build -buildvcs=false -o $(ISLANDS)/dist/server ./$(ISLANDS)
	cd $(ISLANDS) && node build.mjs
	cd $(ISLANDS) && node run.mjs

exercise-docsite: ## Mission #91 exercise: build the docsite, check its links, and run every page and live demo in headless Chromium
	$(MAKE) -C docsite exercise

# Go only, with no browser: docsite/examples/notes against a fake GitHub, restarted over the same
# folders. With GITHUB_TOKEN and STORAGE_EXERCISE_REPO=owner/repo set, it also reads that private repo.
exercise-storage: ## Mission #150 exercise: the notes example app over a folder mount and a GitHub mount, with a token connection
	cd docsite && GOFLAGS=-buildvcs=false go test -count=1 -v ./examples/notes/exercise/

# Shell only, with docker: each devstack stack's script and .mk against real containers, on
# containers, volumes and ports of their own (#340, #375).
exercise-devstack: ## The shared local stacks: lgtm and dbs up, down and status, and an app's make lgtm
	exercise/devstack/lgtm/run.sh
	exercise/devstack/dbs/run.sh

# Go, with docker, kind, kubectl and helm: the telemetry-hub chart in a kind cluster of its own, with
# two app pods pushing to the hub and one tap relayed from a port-forward (#345).
exercise-hub-kind: ## The telemetry-hub chart in kind: two pods push, one port-forwarded tap shows both
	cd telemetry && TELEMETRY_KIND=1 GOFLAGS=-buildvcs=false go test -count=1 -timeout 15m -run TestTheHubChartInKind -v ./charts/

exercise-worker-state: ## Mission #74 exercise: a stateful service in a Web Worker, its memory, a reload, long jobs and an abort, in headless Chromium
	cd $(WORKERSTATE) && pnpm install --frozen-lockfile
	mkdir -p $(WORKERSTATE)/dist
	GOOS=js GOARCH=wasm go build -buildvcs=false -ldflags "-X github.com/panyam/goapplib/buildid.stamped=$(WORKERSTATE_ID)" -o $(WORKERSTATE)/dist/state.wasm ./$(WORKERSTATE)/wasm
	go run -buildvcs=false -ldflags "-X github.com/panyam/goapplib/buildid.stamped=$(WORKERSTATE_ID)" ./$(WORKERSTATE)/seed $(WORKERSTATE)/dist
	cp -f "$(GOROOT_WASM)/wasm_exec.js" $(WORKERSTATE)/web/index.html $(WORKERSTATE)/dist/
	cd $(WORKERSTATE) && pnpm exec esbuild web/main.ts --bundle --format=esm --outfile=dist/main.js --log-level=warning
	cd $(WORKERSTATE) && pnpm exec esbuild ../../tsappkit/src/wasmhost/worker.ts --bundle --format=iife --outfile=dist/worker.js --log-level=warning
	cd $(WORKERSTATE) && node run.mjs

exercise-tour: ## Issue #128's browser spec: a tsappkit Tour's holes, panel and off-path exit over a fixture app, plus a scripted tour from dist/tour.iife.js (#363), in headless Chromium
	cd $(TOUR) && pnpm install --frozen-lockfile
	mkdir -p $(TOUR)/dist
	cp $(TOUR)/web/index.html $(TOUR)/web/scripted.html $(TOUR)/dist/
	cd tsappkit && pnpm install --frozen-lockfile && pnpm build
	cp tsappkit/dist/tour.iife.js $(TOUR)/dist/
	cd $(TOUR) && pnpm exec esbuild web/main.ts --bundle --format=iife --outfile=dist/main.js --log-level=warning
	cd $(TOUR) && node run.mjs

exercise-walk: ## Issue #362's exercise: tsappkit-walk's example in check and record mode, and its failures named, in headless Chromium
	cd tsappkit && pnpm install --frozen-lockfile && pnpm build
	cd tsappkit-walk && pnpm install --frozen-lockfile && pnpm build
	node exercise/walk/run.mjs

# devci runs this after a green run on main, in a worktree detached at that commit. It tags
# the next patch version without a GitHub release; `dagbump publish` makes the release later.
# The flags are in dagbump's README, "Staged releases".
tag-next:
	go run github.com/panyam/devloop/cmd/dagbump@v0.9.14 release --next-patch --no-github-release --allow-lagging --branch $(LOCAL_CI_BRANCH)
