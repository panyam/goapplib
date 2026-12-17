---
title: "Guide"
description: "How to build with goapplib, one topic per page."
---

Start with [Getting started](getting-started/), which builds a one-page app whose code CI compiles and renders, then [Concepts](concepts/), which covers how a request flows through goapplib. [Views and mixins](views/) and [Routing](routing/) build a small app with a list, detail pages, a login check and a page group, all compiled and tested. [Templates and components](templates/) and [htmx](htmx/) cover a page's template, goapplib's components, and answering htmx with fragments.

[Components and the page lifecycle](components/) covers how tsappkit starts a page's components in phases, with a live demo.

[Island pages](islands/) covers a server-rendered page whose islands mount from a spec Go writes, each when its load strategy says, with live demos.

[Guided tours](tour/) covers tsappkit's `Tour`, where the reader does each step and the step advances when the app reports it, with a live demo. [Scripted walkthroughs](walkthroughs/) covers `@panyam/tsappkit-walk`, where a script does each step in a real browser with the tour on the page, live, recorded or checked in CI.

[Docks and drawers](dock/) covers `@panyam/tsappkit-dock`: panels in a dockview grid, floating, or in drawers on any edge, with a live demo whose panels are this site's pages. [Dock experiments](dock-lab/) tries pinned drawers and popout windows, live in your browser.

Two pages cover running an app's Go handlers in the browser, each with a live demo.

1. [Go handlers in a Web Worker](wasmhost/) covers wasmhost's pieces, mounting files, and the Connect transport.
2. [State, heavy jobs and long requests](wasmhost-state/) covers the cache, throwaway workers, lanes, streaming and aborts.

[Records, files and sign-ins](storage/) covers the storage module through a small notes app: records in the app's own store, files in mounts (a folder or a GitHub repo), and sign-ins to private repos in connections.
