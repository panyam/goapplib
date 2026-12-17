import type { Locator, Page } from "playwright-core";
import type { Pace } from "./pace";

/** Plain data: what JSON can carry into the page. */
export type Json = string | number | boolean | null | Json[] | { [key: string]: Json };

/**
 * The app event that finishes a step: its name, or its name and payload fields it must equal. A
 * nested object in `equals` matches when its own fields match, so `{ at: { row: 1 } }` matches a
 * payload `{ id: "F2", at: { row: 1, col: 3 } }`.
 */
export type AdvanceOn = string | { event: string; equals?: { [key: string]: Json } };

/** The event name an `AdvanceOn` waits for. */
export const eventName = (a: AdvanceOn): string => (typeof a === "string" ? a : a.event);

/** The page's half of a step: what Tour shows. Every field is plain data, so it can cross into the page. */
export interface PageStep {
  /** Names the step in the terminal, in screenshots and in the guide. Unique within a walk. */
  id: string;
  /** Shown above the caption, and the step's heading in the guide. */
  title?: string;
  /** The caption on the page. */
  text: string;
  /**
   * A CSS selector, or several, for what Tour spotlights. Each selector can match several elements.
   * A step without one dims the whole page, as a step that acts outside the page does.
   */
  target?: string | readonly string[];
  /**
   * Set by `pageHalf` on a step whose target is a function of the page. Node resolves it to boxes
   * and sends them in, so the page side has no selector to run.
   */
  located?: true;
  /**
   * Whether clicks outside the spotlight stop at the tour's overlay. Defaults to the walk's `block`,
   * which defaults to true. `false` keeps the spotlight and lets every click through, for a step
   * whose action wanders, such as one that clicks without `b.click`.
   */
  block?: boolean;
  /**
   * The app event that finishes the step. The walk waits for it after `run`, through the page's
   * event source (see `WalkOptions.bus`). `equals` tests its payload. A test that plain data can't
   * express goes in `run`, with `b.until`.
   */
  advanceOn?: AdvanceOn;
}

/** What a step's `before` and `run` act through, at the walk's pace. */
export interface Browse {
  /** The tab the walk opened. Every open tab in its context shows the live step. */
  readonly page: Page;
  /**
   * The same actions on another tab, such as one a step opened: `b.on(docs).click("#back")`. Its
   * clicks get the pointer, the hole in the overlay and record mode's click shots, as on `page`.
   */
  on(page: Page): Browse;
  readonly pace: Pace;
  /**
   * Moves the pointer to the first element a CSS selector or a Playwright locator matches, and clicks
   * it, as a reader would. The click reaches the page whatever the step spotlights: the walk opens a
   * hole in the tour's overlay where it clicks, and closes it after. A locator finds an element by
   * role or text, such as `b.page.getByRole("button", { name: "Clear" })`.
   */
  click(target: string | Locator): Promise<void>;
  /**
   * Moves the pointer to a point in the page's viewport and clicks there, as `click` clicks an element.
   * It suits a canvas or a drawing, where the thing to click has no element of its own. The click
   * reaches the page whatever the step spotlights, and record mode shoots it with the point outlined.
   */
  clickAt(x: number, y: number): Promise<void>;
  /** Clicks the field, as `click` does, and types into it one key at a time. */
  type(target: string | Locator, text: string): Promise<void>;
  /** Presses a key, such as "Enter". */
  press(key: string): Promise<void>;
  /**
   * Waits for a promise, or for a function to return something truthy, and logs how long it took
   * under `label`. It throws after `timeout` ms (30 s by default), naming the label.
   */
  until(what: Promise<unknown> | (() => unknown), label: string, timeout?: number): Promise<void>;
  /**
   * Sets the files of a file input, in place of the native file dialog a browser driver can't reach.
   * With `show`, it first draws a stand-in dialog with the picked files, holds it for their reading
   * time, and clicks its Open button, so a video shows what was picked and from where.
   */
  pickFiles(selector: string, paths: string | readonly string[], options?: PickFilesOptions): Promise<void>;
}

/** How `pickFiles` shows the pick. */
export interface PickFilesOptions {
  /** Whether to draw a stand-in file dialog before setting the files. Defaults to false. */
  show?: boolean;
  /**
   * The folder the dialog shows. Defaults to the name of the first file's folder alone, so a video
   * shows no full path from the machine that recorded it.
   */
  from?: string;
}

/**
 * A step's target written as Playwright locators, for elements a CSS selector can't find, such as
 * `(page) => page.getByRole("menu")`. The walk resolves it to boxes in Node while the step is live,
 * about every 150 ms, and the tour spotlights the boxes.
 */
export type LocateTarget = (page: Page) => Locator | readonly Locator[];

/**
 * One step of a walk: the page's half, and what the driver does in Node. `F` is what `before`
 * returns, which `text` and `title` may be functions of.
 */
export interface Step<F = any> extends Omit<PageStep, "target" | "located" | "text" | "title"> {
  /**
   * The caption on the page. A function of what `before` returned picks the caption from what the
   * page holds: `text: (n) => (n ? "This server already holds designs." : "An empty server.")`.
   */
  text: string | ((found: Awaited<F>) => string);
  /** Shown above the caption, and the step's heading in the guide. A function, as for `text`. */
  title?: string | ((found: Awaited<F>) => string);
  /**
   * What the tour spotlights: a CSS selector, a list of them, or a function of the page that returns
   * Playwright locators (see `LocateTarget`). Clicks the step makes with `b.click` reach the page
   * whatever this is. A step without one dims the whole page.
   */
  target?: string | readonly string[] | LocateTarget;
  /** The presenter's talking points, printed in the terminal and written in the guide. */
  notes?: string;
  /**
   * Runs before the caption goes up, such as to set up what the caption is about. What it returns
   * goes to `text` and `title` when they are functions.
   */
  before?: (b: Browse) => F | Promise<F>;
  /** The step's action. A step without one, or without `click`, only shows its caption. */
  run?: (b: Browse) => unknown | Promise<unknown>;
  /**
   * A selector for a step whose action is one click: `click: "#run"` runs `b.click("#run")`. Without
   * a `target`, the step spotlights what it clicks. A step gives `click` or `run`, not both.
   */
  click?: string;
  /**
   * Marks a step that only works against a server on the presenter's own machine, such as one that
   * opens a local file. A walk whose `local` is false skips it, and the guide leaves it out.
   */
  localOnly?: boolean;
  /**
   * For a `localOnly` step, the caption a remote run shows in its place, such as "Try this on your
   * own laptop". The step's `before` and `run` don't run, and the guide leaves it out.
   */
  remoteText?: string;
  /** How long to wait for `advanceOn` after `run`, in ms. 30 s by default. */
  timeout?: number;
}

/**
 * The page's half of a step, checked: a function in it can't reach the page, so one throws here,
 * naming the step and the field. A step with `click` and no `target` gets its click as the target.
 * A `text` or `title` that is a function comes out as "" and absent: the walk calls it after
 * `before` and shows what it returns.
 */
export function pageHalf(step: Step): PageStep {
  const where = `step ${JSON.stringify(step.id)}`;
  if (typeof step.id !== "string" || !step.id) throw new Error(`a step needs a string id, got ${JSON.stringify(step.id)}`);
  const caption = (v: unknown) => typeof v === "string" || typeof v === "function";
  if (!caption(step.text)) throw new Error(`${where}: text must be a string or a function of what before returned`);
  if (step.title !== undefined && !caption(step.title)) throw new Error(`${where}: title must be a string or a function of what before returned`);
  if (step.remoteText !== undefined && (typeof step.remoteText !== "string" || !step.localOnly)) throw new Error(`${where}: remoteText needs localOnly, and must be a string`);
  const adv = step.advanceOn as unknown;
  if (adv !== undefined && typeof adv !== "string") {
    const a = adv as { event?: unknown; equals?: unknown; [k: string]: unknown };
    const extra = Object.keys(a).filter((k) => k !== "event" && k !== "equals");
    if (typeof a !== "object" || a === null || typeof a.event !== "string" || extra.length) {
      throw new Error(`${where}: advanceOn must be an event name or { event, equals }, and a payload test that isn't data goes in run with b.until`);
    }
    if (a.equals !== undefined && (typeof a.equals !== "object" || a.equals === null || Array.isArray(a.equals) || !isJson(a.equals))) {
      throw new Error(`${where}: advanceOn.equals must be plain data: strings, numbers, booleans, null, arrays and objects`);
    }
  }
  if (step.click !== undefined && typeof step.click !== "string") throw new Error(`${where}: click must be a CSS selector`);
  if (step.click !== undefined && step.run !== undefined) throw new Error(`${where}: give click or run, not both`);
  const target = step.target ?? step.click;
  if (target !== undefined && typeof target !== "string" && typeof target !== "function" && !(Array.isArray(target) && target.every((t) => typeof t === "string"))) {
    throw new Error(`${where}: target must be a CSS selector, a list of them, or a function of the page`);
  }
  if (step.block !== undefined && typeof step.block !== "boolean") throw new Error(`${where}: block must be true or false`);
  // A caption that's a function of before's result is filled in by the walk once before has run.
  const half: PageStep = { id: step.id, text: typeof step.text === "string" ? step.text : "" };
  if (typeof step.title === "string") half.title = step.title;
  if (typeof target === "function") half.located = true;
  else if (target !== undefined) half.target = typeof target === "string" ? target : [...(target as readonly string[])];
  if (step.block !== undefined) half.block = step.block;
  if (step.advanceOn !== undefined) {
    half.advanceOn = typeof step.advanceOn === "string" ? step.advanceOn : JSON.parse(JSON.stringify(step.advanceOn));
  }
  return half;
}

function isJson(v: unknown): boolean {
  if (v === null || typeof v === "string" || typeof v === "boolean") return true;
  if (typeof v === "number") return Number.isFinite(v);
  if (Array.isArray(v)) return v.every(isJson);
  if (typeof v === "object" && Object.getPrototypeOf(v) === Object.prototype) return Object.values(v as object).every(isJson);
  return false;
}

/** Checks every step and that their ids are unique, and returns their page halves in order. */
export function pageHalves(steps: readonly Step[]): PageStep[] {
  const halves = steps.map(pageHalf);
  const seen = new Set<string>();
  for (const h of halves) {
    if (seen.has(h.id)) throw new Error(`two steps have the id ${JSON.stringify(h.id)}`);
    seen.add(h.id);
  }
  return halves;
}
