---
title: "Scripted walkthroughs"
description: "Walk a web app in a real browser from a script, with a Tour on the page: live for an audience, recorded as a video and a guide, or checked in CI."
---

Picture a demo for an audience. A presenter talks through an app, step by step, while someone else clicks. A month later the same demo wants to be a video, then a written guide with pictures, and the app has changed twice. `@panyam/tsappkit-walk` makes the demo a script. Playwright does each step in a real browser, and tsappkit's [`Tour`](../tour/) shows the step on the page while it happens. The same script runs live, records, or checks headless in CI that the demo still works.

```bash
npm install -D @panyam/tsappkit-walk @panyam/tsappkit playwright-core
```

## A walkthrough is a list of steps

```js
// walkthrough.mjs
import { walkFromArgs } from "@panyam/tsappkit-walk";

await walkFromArgs([
  { id: "intro", title: "Design checks", text: "This page checks a design's netlist and lists what it found.",
    notes: "We'll load a netlist, run the checks and look at one finding." },
  { id: "load", text: "Load the design's netlist.",
    run: (b) => b.pickFiles("#file", "netlist.txt"), advanceOn: "fileLoaded" },
  { id: "run", text: "Run the checks.", target: "#run",
    run: (b) => b.click("#run"), advanceOn: "checksRun" },
  { id: "pick", text: "Click F2 to see why it was flagged.", target: "#findings li",
    run: (b) => b.click('#findings li[data-id="F2"]'), advanceOn: "findingSelected" },
], { url: "http://localhost:8080/" });
```

For each step, the walk does four things:

1. It shows the caption, with a spotlight on `target`, and prints `notes` in the terminal.
2. It waits for Enter in live mode, or for the caption's reading time in record mode.
3. It runs `run`, which acts as a reader would.
4. It waits for the app event named by `advanceOn`.

Then it moves to the next step. `node walkthrough.mjs --live` opens a browser for a presenter. `--record` saves a video, a screenshot per step and `guide.md`. `--check`, the default, runs headless and fast, and exits 1 on the first step that fails. `--from 3` starts at step 3.

The repo's example lives in `tsappkit-walk/example/`, and `make exercise-walk` runs it in CI.

## Three kinds of step

- **A page step** has a `target`. The tour spotlights it, and `run` clicks inside it. The overlay blocks clicks everywhere else, so a step that clicks outside its target fails with "the tour's overlay covers #run". The audience sees where each click goes.
- **A driver-only step** has a `run` and no target. It acts where the tour can't point: a native file dialog through `b.pickFiles`, a second browser, a shell command. The whole page dims while it runs.
- **A caption-only step** has neither, and only talks.

## Steps are data, in two halves

Playwright can't pass a function into a page. So a step's page half is plain data: `id`, `title`, `text`, `target` as CSS selectors, and `advanceOn` as an event name. This half goes into the page. There a scripted `Tour` turns each selector into a target, and it queries the page for that target every frame. The Node half, `notes`, `before`, `run` and `timeout`, never leaves Node. A function in the page half fails before the browser starts, naming the step and the field.

`advanceOn` names an event and not its payload, since a payload test is a function too. When a step cares about the payload, its `run` checks it:

```js
run: async (b) => {
  await b.click('#findings li[data-id="F2"]');
  await b.until(() => b.page.evaluate(() => window.app.selected === "F2"), "F2 selected");
},
```

`b.until` waits for a promise, or for a function to return something truthy, and prints how long it took. A wait on the app replaces a fixed sleep, which is either too short on a slow day or wasted on a fast one.

## The app puts its events on the page

The walk hears the app through the tour, and the tour hears the app through an event source with `on` and `off`. The app puts that source on `window.appBus`:

```ts
const bus = new EventBus();
window.appBus = bus;
```

That's the one change an app makes. The app bundles no tsappkit for it, because the walk injects `tour.iife.js` into every page with `addInitScript`. A step with `advanceOn` on a page with no `window.appBus` fails and says so. `bus` in the options names a different global.

A navigation drops the overlay. The injected script runs again on the new page, and the walk shows the current step there.

## Pace

`Pace` sets every wait: how long a caption shows, the pause after a step, the delay between typed keys, and how many moves a click takes to reach its target. Check mode uses `testPace`, all zeros. Live and record mode use `viewerPace`. A video shows no system cursor, so live and record mode draw a pointer that follows the mouse, with a ring on each click.

## When a step fails

`walk` rejects with a `WalkError`, which names the step and keeps a screenshot of the page at that moment. In check mode `walkFromArgs` prints it and sets the exit code:

```
FAILED step 3 (run): no checksRun within 30.0s
    screenshot: walk-out/failed-3-run.png
```

The causes it names: a click the overlay blocks, an event that doesn't come within the step's `timeout`, a page with no event source, and anything `run` throws.
