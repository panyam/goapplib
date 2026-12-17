---
title: "Reference"
description: "The packages, their API docs, and what each version provides."
---

goapplib, its storage module, `@panyam/tsappkit`, `@panyam/tsappkit-solid` and `@panyam/tsappkit-dock` share one version, so `v0.6.8` in `go.mod`, for example, is the same release as `0.6.8` in `package.json`. Each version's [release notes](https://github.com/panyam/goapplib/releases) say what it added.

| Package | Install | API docs |
|---|---|---|
| goapplib (Go) | `go get github.com/panyam/goapplib` | [pkg.go.dev](https://pkg.go.dev/github.com/panyam/goapplib) |
| goapplib storage (Go) | `go get github.com/panyam/goapplib/storage` | [The storage module](storage-module/) |
| goapplib dsmigrate (Go) | `go get github.com/panyam/goapplib/dsmigrate` | [Online schema migrations](dsmigrate/) |
| goapplib telemetry (Go) | `go get github.com/panyam/goapplib/telemetry` | [Telemetry](telemetry/) |
| goapplib devstack (Go tool) | `go get -tool github.com/panyam/goapplib/devstack/cmd/devstack` | [Local stacks](devstack/) |
| `@panyam/tsappkit` | `pnpm add @panyam/tsappkit` | [npm](https://www.npmjs.com/package/@panyam/tsappkit) |
| `@panyam/tsappkit-solid` | `pnpm add @panyam/tsappkit-solid` | [npm](https://www.npmjs.com/package/@panyam/tsappkit-solid) |
| `@panyam/tsappkit-dock` | `pnpm add @panyam/tsappkit-dock dockview-core` | [npm](https://www.npmjs.com/package/@panyam/tsappkit-dock) |

The Go packages' API, generated from the source on `main` every time the site builds, is on [Go API](api/), and the user-profile service on [UsersService](users/). The storage module's design is on [Mounts](mounts/), [Connections](connections/) and [Blobs](blobs/). [Compressed answers](compression/) covers precompressed files, the cache for immutable Connect answers, and the compression stage that bounds the encoders' memory. [Build ids](build-id/) covers naming the build behind each answer. [Telemetry](telemetry/) covers sending an app's OpenTelemetry metrics and spans to a collector, directly or through a tap. [tsappkit/docs](docs-kit/) covers `@panyam/tsappkit/docs`, the pieces for an s3gen documentation site. The TypeScript packages' API is in their sources, which ship in each npm package as `src/`, and the [guide]({{.Site.PathPrefix}}/guide/) covers what they do.

[Local stacks](devstack/) covers `make lgtm` and `make dbs`. Every app on a machine shares one Grafana, one Postgres and one Redis, and each app loads its own dashboards, schemas and data into them.
