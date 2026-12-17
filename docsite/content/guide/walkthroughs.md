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
  { id: "run", text: "Run the checks.", click: "#run", advanceOn: "checksRun" },
  { id: "pick", text: "Click F2 to see why it was flagged.", target: "#findings li",
    click: '#findings li[data-id="F2"]', advanceOn: { event: "findingSelected", equals: { id: "F2" } } },
], { url: "http://localhost:8080/" });
```

For each step, the walk does four things:

1. It shows the caption, with a spotlight on `target`, and prints `notes` in the terminal.
2. It waits for Enter in live mode, or for the caption's reading time in record mode and in live mode with `--auto`.
3. It runs `run`, and `run` acts as a reader would. When the action is one click, `click: "#run"` says it in fewer words.
4. It waits for the app event named by `advanceOn`.

Then it moves to the next step. `node walkthrough.mjs --live` opens a browser for a presenter. `--live --auto` moves on by itself at the caption's reading time, for a walk with nobody at the keyboard, and writes no files. `--record` saves a video, a screenshot per step, a shot of each click with its target outlined, and `guide.md`. `--check`, the default, runs headless and fast, and exits 1 on the first step that fails. `--from 3` starts at step 3, and `--until 5` stops before step 5.

The repo's example lives in `tsappkit-walk/example/`, and `make exercise-walk` runs it in CI.

## Three kinds of step

- **A page step** has a `target`, or a `click` that doubles as its target. The tour spotlights it. The step's own clicks go through `b.click`, and each one reaches the page wherever it lands: the walk opens a hole at the element just before the click and closes it after. A raw `b.page.mouse.click` doesn't go through `b`, so it stops at the overlay, unless the step sets `block: false`.
- **A driver-only step** has a `run` and no target. It acts where the tour can't point: a native file dialog through `b.pickFiles`, a second browser, a shell command. The whole page dims while it runs. A native file dialog never shows in a video, so `b.pickFiles("#file", path, { show: true })` draws a stand-in first. It lists the folder and the picked files, and the pointer clicks its Open button. The folder shows only its own name, so a recording leaks no path from the machine. `from: "Downloads"` sets another.
- **A caption-only step** has neither, and only talks.

## Steps are data, in two halves

Playwright can't pass a function into a page. So a step's page half is plain data: `id`, `title`, `text`, `target` as CSS selectors, `block`, and `advanceOn` as an event name with an optional payload test. This half goes into the page. There a scripted `Tour` turns each selector into a target, and it queries the page for that target every frame. The Node half, `notes`, `before`, `run`, `click`, `localOnly`, `remoteText` and `timeout`, never leaves Node. A function in the page half fails before the browser starts, naming the step and the field.

Two fields may be functions all the same, because the walk resolves them in Node. A `target` that's a function of the page returns Playwright locators, and the next section covers it. A `text` or `title` that's a function gets what `before` returned. The walk calls it after `before` and puts the result on the page:

```js
{ id: "intro",
  before: (b) => b.page.locator(".design").count(),
  text: (n) => (n ? "This server already holds designs." : "An empty server.") }
```

The guide and the walk's result keep the caption as it was shown.

`advanceOn` tests a payload with plain data, since a `where` function can't reach the page. `{ event: "findingSelected", equals: { id: "F2" } }` matches when the payload's `id` is `"F2"`, whatever else it carries, and a nested object in `equals` matches on its own fields. A click on F1 then fails the step with `no findingSelected {"id":"F2"} within 30.0s`. When data can't express the test, `run` does it:

```js
run: async (b) => {
  await b.click('#findings li[data-id="F2"]');
  await b.until(() => b.page.evaluate(() => window.app.selected.startsWith("F")), "a finding selected");
},
```

`b.until` waits for a promise, or for a function to return something truthy, and prints how long it took. A wait on the app replaces a fixed sleep. A fixed sleep is too short on a slow day and wasted on a fast one.

## Elements with no selector

Many buttons in a real app have no id or data attribute, and a test finds them by role or text. `b.click` and `b.type` take a Playwright locator as well as CSS:

```js
run: (b) => b.click(b.page.getByRole("button", { name: "Clear" })),
```

A `target` takes a function of the page that returns locators. While the step is live, the walk finds their boxes about every 150 ms and the tour spotlights the boxes:

```js
target: (page) => page.getByRole("menu"),
```

Some things to click have no element at all, such as a part drawn on a canvas. `b.clickAt(x, y)` clicks a point in the viewport, at the walk's pace, and the click reaches the page outside the spotlight as `b.click`'s does. Record mode shoots it with a small box outlined round the point:

```js
run: async (b) => {
  const box = await b.page.locator("canvas").boundingBox();
  await b.clickAt(box.x + 120, box.y + 80);
},
```

## The app puts its events on the page

The walk hears the app through the tour, and the tour hears the app through an event source with `on` and `off`. The app puts that source on `window.appBus`:

```ts
const bus = new EventBus();
window.appBus = bus;
```

That's the one change an app makes. The app bundles no tsappkit for it, because the walk injects `tour.iife.js` into every page with `addInitScript`. A step with `advanceOn` on a page with no `window.appBus` fails and says so. `bus` in the options names a different global.

A navigation drops the overlay. The injected script runs again on the new page, and the walk shows the current step there. The walk injects into every tab of its browser context, so a tab a step opens shows the step too. `b.on(tab)` gives the same actions on that tab:

```js
run: async (b) => {
  const [docs] = await Promise.all([b.page.context().waitForEvent("page"), b.click("a.docs")]);
  await b.on(docs).click(docs.getByRole("button", { name: "Mark as read" }));
},
```

## A sign-in kept between walks

An app behind single sign-on wants a browser that's already signed in. `userDataDir` is a profile directory, and the walk opens it with Playwright's `launchPersistentContext`. A sign-in made there once, by hand or by an earlier walk, is still there next time. `context` goes to the browser context, so `context: { storageState: "auth.json" }` loads a saved sign-in instead. `launch: { channel: "chrome" }` runs the installed Google Chrome, and `viewport: null` lets the page follow the window when the presenter resizes it.

## Steps for the presenter's machine

Some steps only work against a server on the presenter's own machine, such as one that opens a local file in an editor. `localOnly: true` marks one. `local` in the options says whether this run is local, and it defaults to true for a `file:` URL, `localhost`, a `.localhost` name and a loopback address. The walk skips a `localOnly` step on any other run and logs it, and the guide leaves it out. With `remoteText`, the remote run shows that caption in the step's place, such as "Try this on your own laptop".

## Handing the browser over

Say a reviewer wants the walk to set the app up, and then take step 4 themselves. `until: 4`, or `--until 4`, stops the walk before step 4. With `handOver: true` a live walk leaves the browser open there, or after its last step without `until`. The tour ends, and one caption says the page is the reviewer's. It gives the step they stopped before. The caption blocks no click. The walk returns once they close the page or the window.

```js
await walk(steps, { url, mode: "live", until: 4, handOver: true, video: true });
```

`video: true` records a live walk too, and the video runs on through the handed-over time. Live mode records nothing by default.

## Before the first page

The walk opens its first page before any step runs, so a step's `before` comes too late for an init script that page needs. `setup(context)` gets the browser context before the first page opens, after the walk's own init scripts:

```js
setup: (context) => context.addInitScript(() => localStorage.setItem("theme", "dark")),
```

A route or a cookie goes there too.

## Pace

`Pace` sets every wait: how long a caption shows, the pause after a step, the delay between typed keys, and how many moves a click takes to reach its target. Check mode uses `testPace`, all zeros. Live and record mode use `viewerPace`. A video shows no system cursor, so live and record mode draw a pointer that follows the mouse, with a ring on each click.

## When a step fails

`walk` rejects with a `WalkError`. It names the step and keeps a screenshot of the page at that moment. In check mode `walkFromArgs` prints it and sets the exit code:

```
FAILED step 3 (run): no checksRun within 30.0s
    screenshot: walk-out/failed-3-run.png
```

The causes it names: a click the overlay blocks, an event that doesn't come within the step's `timeout`, a page with no event source, and anything `run` throws.

In live mode the walk goes on. The caption changes to "Step 3 needs a hand", with the cause, and clicks reach the whole page, so the presenter can do the step by hand. The terminal asks:

```
    step 3 needs a hand: no checksRun within 30.0s
    r to retry, s to skip (you did it by hand), q to quit:
```

`r` runs the step again from its `before`. `s` moves on, and the result marks the step `skipped`, with the cause in `failed`. `q` rejects with the `WalkError`. With `--auto` nobody answers, so the caption says the step needs a hand for its reading time, and the walk skips the step as `s` would. Record mode stops on the first failure, as check mode does, since a recording with a failure in it isn't worth keeping. `ask` in the options replaces the terminal prompt, for a test.
