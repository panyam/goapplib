import { mkdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { basename, dirname, join, resolve } from "node:path";
import { createInterface } from "node:readline/promises";
import { chromium, type Browser, type BrowserContext, type BrowserContextOptions, type LaunchOptions, type Locator, type Page } from "playwright-core";
import { guideMarkdown } from "./guide";
import { installPage, type Box, type PageSide, type ShowResult } from "./page";
import { readingTime, testPace, viewerPace, type Pace } from "./pace";
import { eventName, pageHalves, type Browse, type LocateTarget, type PageStep, type Step } from "./step";

/**
 * How a walk runs. `live` opens a browser and waits for Enter before each step acts. `record` moves
 * on by itself at a viewer's pace, and saves a video, a screenshot per step and a guide. `check`
 * runs headless at test pace, so CI fails on the first step that breaks.
 */
export type Mode = "live" | "record" | "check";

/** Where and how to run a walk. */
export interface WalkOptions {
  /** The page the walk opens first. */
  url: string;
  mode: Mode;
  /** The step to start at: its number as the terminal prints it, counting from 1, or its id. */
  from?: number | string;
  /**
   * The step to stop before, named as `from` names one, so a person can take that step by hand. The
   * walk runs up to it and ends there, or hands the browser over with `handOver`.
   */
  until?: number | string;
  /** Defaults to `testPace` in check mode and `viewerPace` otherwise. */
  pace?: Pace;
  /** Where screenshots, the video and the guide go. Defaults to `walk-out`. */
  out?: string;
  /**
   * The path of tsappkit's `tour.iife.js`. Defaults to the one in the installed `@panyam/tsappkit`,
   * which needs 0.8.39 or later.
   */
  tourScript?: string;
  /**
   * The name of the global that holds the app's event source, with `on(type, handler)` and
   * `off(type, handler)`. Defaults to `appBus`, so an app adds `window.appBus = bus`. A step with
   * `advanceOn` fails when the page has none.
   */
  bus?: string;
  /**
   * Whether this run is against a local server, so steps marked `localOnly` run. Defaults to
   * `isLocalUrl(url)`.
   */
  local?: boolean;
  /**
   * Passed to Playwright's `chromium.launch`. `headless` defaults to true in check mode only.
   * `channel: "chrome"` runs the installed Google Chrome rather than Playwright's Chromium.
   */
  launch?: LaunchOptions;
  /**
   * A browser profile directory to keep between walks, so a sign-in made once (by hand, or by an
   * earlier walk) is still there. The walk then opens the profile with Playwright's
   * `launchPersistentContext`. Two walks can't use one profile at once.
   */
  userDataDir?: string;
  /**
   * Passed to the browser context, after the walk's own viewport and video settings, so it wins. A
   * saved sign-in goes here as `storageState`.
   */
  context?: BrowserContextOptions;
  /**
   * Defaults to 1280 by 800. `null` lets the page follow the window, for a presenter who resizes it
   * on stage. A recording with `null` records at 1280 by 800.
   */
  viewport?: { width: number; height: number } | null;
  /**
   * Whether the walk saves a video. Record mode defaults to true, and live mode to false, so a live run
   * records only when asked, handed-over time included. It needs Playwright's ffmpeg.
   */
  video?: boolean;
  /**
   * In live mode, leaves the browser open when the walk stops, at `until` or after its last step. The
   * tour ends and a caption says the page is the person's, naming the step `until` stopped before. The
   * caption blocks no click. The walk returns once they close the page or the window. Check and record
   * mode ignore this.
   */
  handOver?: boolean;
  /**
   * Runs once the browser context is open, before the walk opens its first page, for what the app
   * needs on every page from the start: an init script, a route, a cookie. The walk's own init
   * scripts run first.
   */
  setup?: (context: BrowserContext) => void | Promise<void>;
  /** The guide's title, in record mode. Defaults to "Walkthrough". */
  title?: string;
  /**
   * The `block` of each step that doesn't set its own. Defaults to true: clicks outside the spotlight
   * stop at the overlay, apart from the walk's own `b.click`. `false` suits an app whose steps click
   * through locators the walk doesn't see.
   */
  block?: boolean;
  /**
   * How live mode moves to the next step. `"enter"`, the default, waits for the presenter to press
   * Enter. `"auto"` waits for the caption's reading time, as record mode does, so the walk runs with
   * nobody at the keyboard. A step that fails then shows that it needs a hand for its reading time,
   * and the walk skips it. Check and record mode ignore this.
   */
  advance?: "enter" | "auto";
  /**
   * How live mode asks the presenter something and reads the answer. Defaults to a readline prompt
   * on the terminal. A test passes answers from a list.
   */
  ask?: (question: string) => Promise<string>;
  /** Where the walk's lines go. Defaults to `console.log`. */
  log?: (line: string) => void;
}

/** What a finished walk did. */
export interface WalkResult {
  /**
   * Each step from the start, in order. A `localOnly` step skipped on a remote run has `skipped`. A
   * live step that failed and that the presenter skipped has `skipped` and `failed`, the cause. A
   * step that ran has the `text` and `title` it showed, after `before`.
   */
  steps: { id: string; ms: number; text?: string; title?: string; screenshot?: string; clicks?: string[]; skipped?: true; failed?: string }[];
  /** In record mode, the Markdown guide beside the screenshots. */
  guide?: string;
  video?: string;
}

/** A step that failed. `screenshot` shows the page when it did. */
export class WalkError extends Error {
  constructor(
    message: string,
    readonly step: string,
    readonly index: number,
    readonly screenshot?: string,
  ) {
    super(message);
    this.name = "WalkError";
  }
}

/**
 * Reads `--live`, `--record`, `--check`, `--auto`, `--from N` and `--until N` from a command line.
 * Check mode is the default, so a bare run in CI checks. `--auto` sets `advance: "auto"`, which live
 * mode reads.
 */
export function walkArgs(argv: readonly string[]): { mode: Mode; from?: number | string; until?: number | string; advance?: "auto" } {
  let mode: Mode = "check";
  let from: number | string | undefined;
  let until: number | string | undefined;
  let auto = false;
  const step = (flag: string, v: string | undefined) => {
    if (v === undefined) throw new Error(`${flag} needs a step number or id`);
    return /^\d+$/.test(v) ? Number(v) : v;
  };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--live" || a === "--record" || a === "--check") mode = a.slice(2) as Mode;
    else if (a === "--auto") auto = true;
    else if (a === "--from") from = step(a, argv[++i]);
    else if (a === "--until") until = step(a, argv[++i]);
  }
  return { mode, ...(from === undefined ? {} : { from }), ...(until === undefined ? {} : { until }), ...(auto ? { advance: "auto" as const } : {}) };
}

/** The index of the step `from` names, 0 when it's undefined. It throws on a step the walk doesn't have. */
export function startIndex(steps: readonly { id: string }[], from: number | string | undefined): number {
  if (from === undefined) return 0;
  const at = typeof from === "number" ? from - 1 : steps.findIndex((s) => s.id === from);
  if (at < 0 || at >= steps.length) throw new Error(`no step ${JSON.stringify(from)}: the walk has ${steps.length}, ${steps.map((s) => s.id).join(", ")}`);
  return at;
}

/**
 * The index the walk stops before: the step `until` names, or the end when it's undefined. It throws
 * on a step the walk doesn't have, and on one at or before `start`, since the walk would play nothing.
 */
export function endIndex(steps: readonly { id: string }[], until: number | string | undefined, start: number): number {
  if (until === undefined) return steps.length;
  const end = startIndex(steps, until);
  if (end <= start) {
    throw new Error(`--until ${JSON.stringify(until)} names step ${end + 1}, and the walk starts at step ${start + 1}, so it would play nothing`);
  }
  return end;
}

/**
 * Asks what to do about a live step that failed, until the answer is one it knows: r retries the
 * step from its `before`, s skips it (the presenter did it by hand), and q quits with the failure.
 */
export async function afterFailure(ask: (question: string) => Promise<string>): Promise<"retry" | "skip" | "quit"> {
  for (;;) {
    const a = (await ask("    r to retry, s to skip (you did it by hand), q to quit: ")).trim().toLowerCase();
    if (a === "r" || a === "retry") return "retry";
    if (a === "s" || a === "skip") return "skip";
    if (a === "q" || a === "quit") return "quit";
  }
}

/** Whether a URL is a file or a server on this machine: localhost, a .localhost name, or a loopback address. */
export function isLocalUrl(url: string): boolean {
  const u = new URL(url);
  if (u.protocol === "file:") return true;
  const host = u.hostname.replace(/^\[|\]$/g, "");
  return host === "localhost" || host.endsWith(".localhost") || host === "::1" || /^127\./.test(host);
}

const sleep = (ms: number) => new Promise((ok) => setTimeout(ok, ms));
const secs = (ms: number) => `${(ms / 1000).toFixed(1)}s`;

function defaultTourScript(): string {
  try {
    return createRequire(import.meta.url).resolve("@panyam/tsappkit/tour.iife.js");
  } catch {
    throw new Error("can't find @panyam/tsappkit/tour.iife.js: install @panyam/tsappkit 0.8.39 or later, or pass tourScript");
  }
}

// Outlines a box on the page, runs `shoot`, and removes the outline.
async function outlined(page: Page, box: Box, shoot: () => Promise<unknown>): Promise<void> {
  await page.evaluate((b) => {
    const ring = document.createElement("div");
    ring.className = "tsappkit-walk-clickshot";
    ring.style.cssText = `position:fixed;z-index:2147483646;pointer-events:none;box-sizing:border-box;border:3px solid #ef4444;border-radius:6px;left:${b.x - 5}px;top:${b.y - 5}px;width:${b.width + 10}px;height:${b.height + 10}px;`;
    document.documentElement.append(ring);
  }, box);
  try {
    await shoot();
  } finally {
    await page.evaluate(() => document.querySelectorAll(".tsappkit-walk-clickshot").forEach((e) => e.remove())).catch(() => {});
  }
}

// What a click names, for error messages: the selector, or Playwright's description of the locator.
const describe = (t: string | Locator) => (typeof t === "string" ? t : String(t));

// Waits two frames on the page, so the tour has measured holes changed since the last one.
const frames = (page: Page) => page.evaluate(() => new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => ok()))));

const reach = (page: Page, boxes: Box[]) =>
  page.evaluate((bs) => ((window as any).__tsappkitWalk as PageSide | undefined)?.reach(bs), boxes);

// Resolves a located target to boxes in Node about every 150 ms, and sends them to the page, until
// the returned function stops it. A navigation or a closed page skips a round.
function follow(page: Page, locate: LocateTarget): () => void {
  let stopped = false;
  const round = async () => {
    const found = locate(page);
    const list = Array.isArray(found) ? found : [found as Locator];
    const boxes: Box[] = [];
    for (const l of list) {
      for (const el of await l.all()) {
        const box = await el.boundingBox().catch(() => null);
        if (box) boxes.push(box);
      }
    }
    if (!stopped) await page.evaluate((bs) => ((window as any).__tsappkitWalk as PageSide | undefined)?.located(bs), boxes);
  };
  void (async () => {
    while (!stopped) {
      await round().catch(() => {});
      await sleep(150);
    }
  })();
  return () => {
    stopped = true;
  };
}

// pointBox is the side of the box clickAt opens its hole in, in CSS pixels.
const pointBox = 24;

// beforeClick runs with the page and the target's box once the pointer is on it, just before the click.
function browse(page: Page, pace: Pace, log: (line: string) => void, beforeClick?: (page: Page, box: Box) => Promise<void>): Browse {
  const b: Browse = {
    page,
    pace,
    on(other) {
      return browse(other, pace, log, beforeClick);
    },
    async click(target) {
      const el = (typeof target === "string" ? page.locator(target) : target).first();
      await el.scrollIntoViewIfNeeded({ timeout: 10_000 });
      const box = await el.boundingBox();
      if (box) await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: Math.max(1, pace.moveSteps) });
      if (box && beforeClick) await beforeClick(page, box);
      // The driver's own click always reaches the page: a hole opens where it clicks, and closes after.
      if (box) {
        await reach(page, [box]);
        await frames(page);
      }
      try {
        await el.click({ timeout: 10_000 });
      } catch (e) {
        // Playwright puts the cause deep in its call log, under a first line that says only "Timeout".
        const log = e instanceof Error ? e.message : "";
        if (/tsappkit-tour[\s\S]*intercepts pointer events/.test(log)) {
          throw new Error(`the tour's overlay covers ${describe(target)}, so the click can't reach it`);
        }
        throw e;
      } finally {
        if (box) await reach(page, []).catch(() => {});
      }
    },
    async clickAt(x, y) {
      await page.mouse.move(x, y, { steps: Math.max(1, pace.moveSteps) });
      // The hole and the click shot's outline need a box, so the point gets a small one round it.
      const box = { x: x - pointBox / 2, y: y - pointBox / 2, width: pointBox, height: pointBox };
      if (beforeClick) await beforeClick(page, box);
      await reach(page, [box]);
      await frames(page);
      try {
        await page.mouse.click(x, y);
      } finally {
        await reach(page, []).catch(() => {});
      }
    },
    async type(target, text) {
      await b.click(target);
      await page.keyboard.type(text, { delay: pace.typeDelay });
    },
    async press(key) {
      await page.keyboard.press(key);
    },
    async until(what, label, timeout = 30_000) {
      const t0 = Date.now();
      const ticker = setInterval(() => log(`    waiting for ${label}, ${secs(Date.now() - t0)}`), 5000);
      let timer: ReturnType<typeof setTimeout> | undefined;
      const late = new Promise<never>((_, fail) => {
        timer = setTimeout(() => fail(new Error(`${label}: not after ${secs(timeout)}`)), timeout);
      });
      const poll = async () => {
        while (!(await (what as () => unknown)())) {
          if (Date.now() - t0 > timeout) return;
          await sleep(100);
        }
      };
      try {
        await Promise.race([typeof what === "function" ? poll() : what, late]);
      } finally {
        clearInterval(ticker);
        clearTimeout(timer);
      }
      log(`    ${label} after ${secs(Date.now() - t0)}`);
    },
    async pickFiles(selector, paths, opts) {
      const list = typeof paths === "string" ? [paths] : [...paths];
      if (opts?.show) {
        const names = list.map((p) => basename(p));
        const from = opts.from ?? (list.length ? basename(dirname(resolve(list[0]))) : "");
        await page.evaluate(({ names, from }) => ((window as any).__tsappkitWalk as PageSide).files(names, from), { names, from });
        await sleep(readingTime(pace, [from, ...names].join(" ")));
        // The pointer clicks the dialog's Open button. The dialog sits above the overlay, so the
        // click lands on it and nothing else.
        const box = await page.locator(".tsappkit-walk-files-open").boundingBox();
        if (box) {
          await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: Math.max(1, pace.moveSteps) });
          await page.mouse.down();
          await page.mouse.up();
        }
        await page.evaluate(() => ((window as any).__tsappkitWalk as PageSide).closeFiles());
      }
      await page.setInputFiles(selector, list);
    },
  };
  return b;
}

/**
 * Runs the steps in order, in a browser, with a scripted Tour showing each one. For each step it
 * runs `before`, shows the caption, waits for Enter in live mode or for the reading time in record
 * mode, runs `run`, and waits for `advanceOn`. A navigation drops the tour, so the walk shows the
 * step again on each page load. In check and record mode, the first step that throws, or whose event
 * doesn't come within its `timeout`, rejects the walk with a `WalkError` and a screenshot. In live
 * mode the caption says the step needs a hand, clicks reach the whole page, and the terminal asks
 * whether to retry the step, skip it or quit (see `afterFailure`). With `advance: "auto"`, live mode
 * waits for the reading time instead of Enter, and skips a step that fails.
 */
export async function walk(steps: readonly Step[], options: WalkOptions): Promise<WalkResult> {
  const halves = pageHalves(steps).map((h) => (h.block === undefined && options.block !== undefined ? { ...h, block: options.block } : h));
  let at = startIndex(steps, options.from);
  const end = endIndex(steps, options.until, at);
  const { mode } = options;
  const pace = options.pace ?? (mode === "check" ? testPace : viewerPace);
  const out = options.out ?? "walk-out";
  const bus = options.bus ?? "appBus";
  const log = options.log ?? ((line: string) => console.log(line));
  const viewport = options.viewport === undefined ? { width: 1280, height: 800 } : options.viewport;
  const tourScript = options.tourScript ?? defaultTourScript();
  const video = mode === "record" ? options.video !== false : mode === "live" && options.video === true;
  const local = options.local ?? isLocalUrl(options.url);
  mkdirSync(out, { recursive: true });

  const contextOptions: BrowserContextOptions = {
    viewport,
    recordVideo: video ? { dir: join(out, ".video"), size: viewport ?? { width: 1280, height: 800 } } : undefined,
    ...options.context,
  };
  const launch: LaunchOptions = { headless: mode === "check", ...options.launch };
  let browser: Browser | null = null;
  let context: BrowserContext;
  if (options.userDataDir) context = await chromium.launchPersistentContext(options.userDataDir, { ...launch, ...contextOptions });
  else {
    browser = await chromium.launch(launch);
    context = await browser.newContext(contextOptions);
  }
  // A persistent context opens with a page of its own.
  const page = context.pages()[0] ?? (await context.newPage());
  // Auto-advance live mode asks nothing, so it opens no prompt on the terminal.
  const auto = mode === "live" && options.advance === "auto";
  const rl = mode === "live" && !auto && !options.ask ? createInterface({ input: process.stdin, output: process.stdout }) : null;
  const ask = mode === "live" && !auto ? (options.ask ?? ((q: string) => rl!.question(q))) : null;
  const result: WalkResult = { steps: [] };

  let waiting: { at: number; done: () => void } | null = null;
  // Set on the context, so a tab a step opens gets the tour and reports to Node as the first does.
  await context.exposeFunction("__tsappkitWalkAdvanced", (_id: string, i: number) => {
    if (waiting && waiting.at === i) waiting.done();
  });
  await context.exposeFunction("__tsappkitWalkEnded", (reason: string, id: string) => log(`    the tour on ${id} ended on the page (${reason}); the next step shows it again`));
  await context.addInitScript({ path: tourScript });
  await context.addInitScript(installPage, { bus, pointer: mode !== "check" });
  await options.setup?.(context);

  const showOn = (p: Page, h: readonly PageStep[]) =>
    p.evaluate(({ h, i }) => ((window as any).__tsappkitWalk as PageSide).show(h as PageStep[], i), { h: h as unknown, i: at }) as Promise<ShowResult>;
  // Every open tab shows the step, so the caption is on whichever one the presenter has in front.
  // The first tab's answer says whether the tour started and whether it found the event source.
  let shownWith: readonly PageStep[] = halves;
  const show = async (h: readonly PageStep[] = halves) => {
    shownWith = h;
    const others = context.pages().filter((p) => p !== page);
    await Promise.all(others.map((p) => showOn(p, h).catch(() => {})));
    return showOn(page, h);
  };
  // Once the walk hands the browser over, a page load shows nothing: the person is exploring.
  let handedOver = false;
  const onLoad = (p: Page) => p.on("load", () => void (handedOver ? undefined : showOn(p, shownWith).catch(() => {})));
  onLoad(page);
  context.on("page", onLoad);

  const pad = String(steps.length).length;
  const shot = (prefix: string, s: Step, i: number) => join(out, `${prefix}${String(i + 1).padStart(pad, "0")}-${s.id}.png`);
  try {
    await page.goto(options.url);
    for (; at < end; at++) {
      const step = steps[at];
      if (step.localOnly && !local) {
        if (step.remoteText === undefined) {
          log(`\n[${at + 1}/${steps.length}] skipped ${step.id}: it runs against a local server only`);
        } else {
          // A remote run shows the step's remoteText in its place, with nothing to spotlight or wait for.
          halves[at] = { id: step.id, text: step.remoteText, ...(halves[at].title === undefined ? {} : { title: halves[at].title }) };
          await show().catch(() => {});
          log(`\n[${at + 1}/${steps.length}] ${step.remoteText}\n    (${step.id} runs against a local server only)`);
          if (ask) await ask("    Enter to go on ");
          else await sleep(readingTime(pace, step.remoteText));
        }
        result.steps.push({ id: step.id, ms: 0, skipped: true });
        continue;
      }
      for (;;) {
        const clicks: string[] = [];
        // Record mode shoots each click with its target outlined, for a guide that shows where to click.
        const clickShot = async (p: Page, box: Box) => {
          const path = shot("", step, at).replace(/\.png$/, `-click${clicks.length + 1}.png`);
          await outlined(p, box, () => p.screenshot({ path }));
          clicks.push(path);
        };
        const b = browse(page, pace, log, mode === "record" ? clickShot : undefined);
        let unfollow = () => {};
        try {
          const found = await step.before?.(b);
          const text = typeof step.text === "function" ? step.text(found) : step.text;
          const title = typeof step.title === "function" ? step.title(found) : step.title;
          if (typeof text !== "string" || (title !== undefined && typeof title !== "string")) throw new Error("text and title must come out as strings");
          halves[at] = { ...halves[at], text, ...(title === undefined ? {} : { title }) };
          const shown = await show();
          if ("error" in shown) throw new Error(shown.error);
          if (typeof step.target === "function") unfollow = follow(page, step.target);
          if (step.advanceOn && !shown.bus) throw new Error(`it waits for ${eventName(step.advanceOn)}, but the page has no window.${bus} to hear it on`);
          log(`\n[${at + 1}/${steps.length}] ${title ? `${title}: ` : ""}${text}`);
          if (step.notes) log(step.notes.split("\n").map((l) => `    ${l}`).join("\n"));
          if (ask) await ask("    Enter to go on ");
          else await sleep(readingTime(pace, text));

          const t0 = Date.now();
          let advanced: Promise<void> | null = null;
          let timer: ReturnType<typeof setTimeout> | undefined;
          if (step.advanceOn) {
            const a = step.advanceOn;
            const event = typeof a === "string" || !a.equals ? eventName(a) : `${a.event} ${JSON.stringify(a.equals)}`;
            const timeout = step.timeout ?? 30_000;
            advanced = new Promise<void>((done, fail) => {
              waiting = { at, done };
              timer = setTimeout(() => fail(new Error(`no ${event} within ${secs(timeout)}`)), timeout);
            });
            advanced.catch(() => {});
          }
          try {
            if (step.run) await step.run(b);
            else if (step.click) await b.click(step.click);
            await advanced;
          } finally {
            waiting = null;
            clearTimeout(timer);
          }
          unfollow();
          const ms = Date.now() - t0;
          log(`    done in ${ms} ms`);
          if (pace.settle) await sleep(pace.settle);
          const record = { id: step.id, ms, text } as WalkResult["steps"][number];
          if (title !== undefined) record.title = title;
          if (clicks.length) record.clicks = clicks;
          if (mode === "record") {
            record.screenshot = shot("", step, at);
            await page.screenshot({ path: record.screenshot });
          }
          result.steps.push(record);
          break;
        } catch (e) {
          unfollow();
          const path = shot("failed-", step, at);
          await page.screenshot({ path }).catch(() => {});
          const why = e instanceof Error ? e.message.split("\n")[0] : String(e);
          const failed = new WalkError(`step ${at + 1} (${step.id}): ${why}`, step.id, at, path);
          if (!ask && !auto) throw failed;
          // Live: say so on the page and in the terminal, let the presenter click through, and ask.
          // Auto-advance leaves the message up for its reading time, then skips the step.
          log(`    step ${at + 1} needs a hand: ${why}\n    screenshot: ${path}`);
          const help = `Step ${at + 1} needs a hand: ${why}`;
          const trouble = halves.map((h, i) => (i === at ? { ...h, text: help, block: false } : h));
          await show(trouble).catch(() => {});
          if (auto) await sleep(readingTime(pace, help));
          const choice = ask ? await afterFailure(ask) : "skip";
          if (choice === "quit") throw failed;
          if (choice === "skip") {
            result.steps.push({ id: step.id, ms: 0, skipped: true, failed: why });
            break;
          }
        }
      }
    }
    if (mode === "live" && options.handOver) {
      handedOver = true;
      const next = at < steps.length ? steps[at] : undefined;
      const said = next && typeof next.text === "string" ? `: ${next.text}${/[.!?]$/.test(next.text) ? "" : "."}` : ".";
      const text = next
        ? `The walk stopped before step ${at + 1}${said} The page is yours: take that step, and close the window when you're done.`
        : "That was the whole walk. The page is yours: close the window when you're done.";
      const half: PageStep = { id: "hand-over", text, block: false };
      await Promise.all(context.pages().map((p) => p.evaluate((h) => ((window as any).__tsappkitWalk as PageSide).show([h as PageStep], 0), half as unknown).catch(() => {})));
      log(`\n${text}`);
      await new Promise<void>((done) => {
        page.once("close", () => done());
        context.once("close", () => done());
        browser?.once("disconnected", () => done());
      });
    } else {
      await page.evaluate(() => ((window as any).__tsappkitWalk as PageSide).end()).catch(() => {});
    }
    if (mode === "record") {
      const entries = result.steps
        .filter((r) => !r.skipped)
        .map((r) => ({
          step: { text: r.text ?? "", title: r.title, notes: steps.find((s) => s.id === r.id)!.notes },
          clicks: r.clicks?.map((c) => basename(c)),
          image: r.screenshot && basename(r.screenshot),
        }));
      result.guide = join(out, "guide.md");
      writeFileSync(result.guide, guideMarkdown(options.title ?? "Walkthrough", entries));
    }
  } finally {
    rl?.close();
    await context.close();
    const recorded = video ? await page.video()?.path().catch(() => undefined) : undefined;
    if (recorded) {
      result.video = join(out, "walk.webm");
      renameSync(recorded, result.video);
    }
    if (video) rmSync(join(out, ".video"), { recursive: true, force: true });
    await browser?.close();
  }
  return result;
}

/**
 * Runs a walk from a script's command line (see `walkArgs`), prints where its files went, and sets
 * `process.exitCode` to 1 when a step fails. A walkthrough script ends with one call to it.
 */
export async function walkFromArgs(steps: readonly Step[], options: Omit<WalkOptions, "mode" | "from" | "until">, argv: readonly string[] = process.argv.slice(2)): Promise<WalkResult | undefined> {
  const log = options.log ?? ((line: string) => console.log(line));
  try {
    const result = await walk(steps, { ...options, ...walkArgs(argv) });
    log(`\n${result.steps.filter((s) => !s.skipped).length} step(s) done.${result.guide ? ` Guide: ${result.guide}` : ""}${result.video ? ` Video: ${result.video}` : ""}`);
    return result;
  } catch (e) {
    log(`\nFAILED ${e instanceof Error ? e.message : String(e)}`);
    if (e instanceof WalkError && e.screenshot) log(`    screenshot: ${e.screenshot}`);
    process.exitCode = 1;
    return undefined;
  }
}
