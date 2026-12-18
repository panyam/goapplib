# @panyam/tsappkit-walk

Walk a web app in a real browser from a script. Playwright does each step's action, and tsappkit's `Tour` shows the step on the page: the page dims, the step's target gets a spotlight, and a caption explains it. One script gives a live walkthrough a presenter advances from the terminal, a recorded video with a Markdown guide, and a CI check that the walkthrough still works.

```bash
npm install -D @panyam/tsappkit-walk @panyam/tsappkit playwright-core
```

It runs in Node. It needs `playwright-core` with a Chromium, and `@panyam/tsappkit` 0.8.39 or later for `tour.iife.js`. The app needn't bundle tsappkit, because the walk injects the tour into each page. It shares one version with tsappkit and goapplib, so `@panyam/tsappkit-walk@0.8.46` goes with `@panyam/tsappkit@0.8.46` and goapplib `v0.8.46`.

## A walkthrough

```js
// walkthrough.mjs: node walkthrough.mjs --live [--auto] | --record | --check [--from N] [--until N]
import { walkFromArgs } from "@panyam/tsappkit-walk";

await walkFromArgs([
  { id: "intro", title: "Design checks", text: "This page checks a design and lists what it found." },
  { id: "load", text: "Load the netlist.", run: (b) => b.pickFiles("#file", "netlist.txt"), advanceOn: "fileLoaded" },
  { id: "run", text: "Run the checks.", click: "#run", advanceOn: "checksRun",
    notes: "The checks take a moment. The walk waits for the app's event." },
], { url: "http://localhost:8080/" });
```

Each step shows its caption and prints its `notes` in the terminal. Then it acts through `run` and waits for the app event named by `advanceOn`. Live mode waits for Enter before each step acts, and with `--auto` it waits for the caption's reading time instead. Record mode moves on after the caption's reading time and saves a video, a screenshot per step, a shot of each click with its target outlined, and `guide.md`. Check mode runs headless at test pace and exits 1 on the first step that fails, naming the step and the cause.

The app hears nothing from the walk. It reports what the reader did as events on an event source with `on` and `off`, and puts that source on `window.appBus`, so the tour can attach to it. tsappkit's `EventBus` has both methods.

The [Scripted walkthroughs](https://panyam.github.io/goapplib/guide/walkthroughs/) guide covers the step kinds, the event source and failures.

## What's in it

- **`walk(steps, options)`** runs the steps and resolves with what each took. `options.mode` is `"live"`, `"record"` or `"check"`, and `options.from` starts at a step's number or id. `until` stops before one, and `handOver: true` then leaves a live walk's browser open until the person closes it. `video: true` records a live walk, and `setup(context)` runs before the first page opens, for an app's own init scripts. `bus` names a global other than `appBus`, and `tourScript` gives the path of `tour.iife.js` when `@panyam/tsappkit` isn't installed. `launch` goes to Playwright's `chromium.launch`, and `context` to the browser context. `userDataDir` opens a kept profile, so a sign-in survives between walks, and `viewport: null` lets the page follow the window. `block: false` lets clicks through the overlay on every step. In check and record mode, a failed step rejects with a `WalkError` that names the step and keeps a screenshot. In live mode the walk asks the presenter to retry, skip or quit (`afterFailure`), and `ask` replaces that prompt. `advance: "auto"` moves live mode on after each caption's reading time, with nobody at the keyboard, and skips a step that fails.
- **`walkFromArgs(steps, options)`** reads the mode, `--auto`, `--from` and `--until` from the command line through `walkArgs`, runs `walk`, and sets the exit code.
- **A step** (`Step`) has the page's half and the Node half. The page's half is `id`, `title`, `text`, `target` (CSS selectors), `block` and `advanceOn`, all plain data, since Playwright can't pass a function into a page. `advanceOn` is an event name, or `{ event, equals }` to test its payload. `pageHalf` checks it. Three fields may be functions. The walk resolves them in Node. A `target` may be a function of the page that returns Playwright locators. `text` and `title` may be functions of what `before` returned. The Node half is `notes`, `before`, `run`, `click`, `localOnly`, `remoteText` and `timeout`. `click: "#run"` is a one-click `run`, and it spotlights what it clicks when there's no `target`. A step with no `target` dims the whole page, for an action outside it such as a file dialog. A step with no action only talks. A `localOnly` step runs only when `options.local` is true, and `isLocalUrl` sets its default. On a remote run it shows its `remoteText`, if it has one.
- **`Browse`**, the `b` in `run(b)`, has `page`, plus `click`, `clickAt(x, y)` and `type` at the walk's pace, `press`, `until(promise or predicate, label)`, `pickFiles` and `on(tab)`. `click` and `type` take CSS or a Playwright locator. A click moves the pointer to its target first, and record and live mode draw the pointer, since a video shows no system cursor. A click through `b` reaches the page outside the spotlight too. `pickFiles(selector, paths, { show: true })` draws a stand-in file dialog with the folder and the files, and the pointer clicks its Open button, so a video shows the pick. The folder shows only its own name unless `from` sets it. Every tab in the walk's context shows the live step, and `b.on(tab)` acts on another tab.
- **`Pace`** sets the waits: `testPace` for check mode and `viewerPace` otherwise. `readingTime` is how long a caption shows.
- **`guideMarkdown`** writes the guide from the steps, their click shots and their screenshots.

## License

Apache-2.0
