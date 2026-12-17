import type { PageStep } from "./step";

/** What the driver tells the page side when it installs. */
export interface PageOptions {
  /** The name of the global that holds the app's event source, such as "appBus". */
  bus: string;
  /** Whether to draw a pointer that follows the mouse, with a ripple on each click. */
  pointer: boolean;
}

/** What `show` returns: whether the page had an event source, or why the tour couldn't start. */
export type ShowResult = { bus: boolean } | { error: string };

/** A rectangle in viewport coordinates, as Playwright's `boundingBox` returns. */
export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** The page side's API, at `window.__tsappkitWalk`. */
export interface PageSide {
  show(steps: readonly PageStep[], at: number): ShowResult;
  /**
   * Holes the driver needs for the click it's about to make, added to every step's own until the
   * next call. `reach([])` clears them, and so does `show`.
   */
  reach(boxes: readonly Box[]): void;
  /** The boxes Node found for the live step's located target. `show` clears them. */
  located(boxes: readonly Box[]): void;
  /**
   * Draws a stand-in file dialog with `names` picked in the folder `from`, above the tour's overlay,
   * since a native dialog never shows in a video. Its Open button has the class
   * `tsappkit-walk-files-open`, for the pointer to click. A second call replaces the first.
   */
  files(names: readonly string[], from: string): void;
  /** Removes the dialog `files` drew. `show` removes it too. */
  closeFiles(): void;
  end(): void;
}

/**
 * The page side of a walk. Playwright passes this function to `addInitScript`, so it runs on every
 * page before the app's own scripts, and again after each navigation. It can't use anything outside
 * its own body: Playwright sends it to the page as source text.
 *
 * It sets `window.__tsappkitWalk` and builds a scripted Tour from the page halves of the steps. A
 * match on a step's `advanceOn` calls `window.__tsappkitWalkAdvanced(id, index)`, and a tour the
 * reader ends calls `window.__tsappkitWalkEnded(reason, id)`. The driver exposes both from Node.
 *
 * `win` is the page's window. Tests pass a stand-in.
 */
export function installPage(opts: PageOptions, win: Window = window): void {
  const w = win as any;
  let tour: any = null;
  let detach: (() => void) | null = null;
  let ours = false;
  let reach: Box[] = [];
  let located: Box[] = [];
  let dialog: any = null;
  const closeFiles = () => {
    dialog?.remove();
    dialog = null;
  };
  const copy = (boxes: readonly Box[]) => boxes.map((b) => ({ x: b.x, y: b.y, width: b.width, height: b.height }));

  const stop = () => {
    detach?.();
    detach = null;
    ours = true;
    tour?.end("done");
    ours = false;
    tour = null;
  };

  const side: PageSide = {
    show(steps, at) {
      stop();
      closeFiles();
      reach = [];
      located = [];
      const Tour = w.tsappkit?.Tour;
      if (typeof Tour !== "function") return { error: "window.tsappkit.Tour is missing, so tour.iife.js didn't load" };
      const doc = w.document;
      // Every field of `want` equals the same field of `got`, and a nested object matches on its own fields.
      const has = (want: any, got: any): boolean => {
        if (want === null || typeof want !== "object") return want === got;
        if (got === null || typeof got !== "object") return false;
        if (Array.isArray(want)) return Array.isArray(got) && want.length === got.length && want.every((v, i) => has(v, got[i]));
        return Object.keys(want).every((k) => has(want[k], got[k]));
      };
      const defs = steps.map((s) => {
        const sels = s.target === undefined ? null : ([] as string[]).concat(s.target);
        return {
          id: s.id,
          title: s.title,
          text: s.text,
          target: () => [...(sels ? sels.flatMap((sel) => Array.from(doc.querySelectorAll(sel))) : []), ...(s.located ? located : []), ...reach],
          block: s.block,
          advanceOn:
            s.advanceOn === undefined
              ? undefined
              : typeof s.advanceOn === "string"
                ? { event: s.advanceOn }
                : { event: s.advanceOn.event, where: s.advanceOn.equals ? (d: unknown) => has(s.advanceOn && typeof s.advanceOn === "object" ? s.advanceOn.equals : undefined, d) : undefined },
        };
      });
      tour = new Tour(defs, {
        scripted: true,
        onAdvance: (s: PageStep, i: number) => w.__tsappkitWalkAdvanced?.(s.id, i),
        onEnd: (reason: string, s: PageStep) => {
          if (!ours) w.__tsappkitWalkEnded?.(reason, s.id);
        },
      });
      const source = w[opts.bus];
      if (source && typeof source.on === "function" && typeof source.off === "function") detach = tour.attach(source);
      tour.start(at);
      return { bus: detach !== null };
    },
    reach(boxes) {
      reach = copy(boxes);
    },
    located(boxes) {
      located = copy(boxes);
    },
    files(names, from) {
      closeFiles();
      const doc = w.document;
      const esc = (t: string) => t.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]!);
      dialog = doc.createElement("div");
      dialog.className = "tsappkit-walk-files";
      // One below the pointer's z-index, so the pointer stays on top.
      dialog.style.cssText =
        "position:fixed;z-index:2147483646;left:50%;top:50%;transform:translate(-50%,-50%);width:420px;" +
        "font:14px/1.4 system-ui,sans-serif;color:#111;background:#f8f8f8;border:1px solid #bbb;border-radius:10px;" +
        "box-shadow:0 12px 40px rgba(0,0,0,.35);overflow:hidden;";
      const row = "padding:6px 14px;";
      dialog.innerHTML =
        `<div style="${row}background:#e8e8e8;font-weight:600;">Open</div>` +
        `<div class="tsappkit-walk-files-from" style="${row}color:#444;border-bottom:1px solid #ddd;">&#128193; ${esc(from)}</div>` +
        `<ul style="list-style:none;margin:0;padding:6px 0;">` +
        names.map((n) => `<li class="tsappkit-walk-files-name" style="${row}background:#2563eb;color:#fff;">${esc(n)}</li>`).join("") +
        `</ul>` +
        `<div style="${row}text-align:right;border-top:1px solid #ddd;">` +
        `<span style="display:inline-block;padding:4px 14px;margin-left:8px;border:1px solid #bbb;border-radius:6px;background:#fff;">Cancel</span>` +
        `<span class="tsappkit-walk-files-open" style="display:inline-block;padding:4px 14px;margin-left:8px;border-radius:6px;background:#2563eb;color:#fff;">Open</span>` +
        `</div>`;
      doc.documentElement.append(dialog);
      // The caption stays readable: the dialog goes below the tour's panel, or above it when the
      // panel sits too low for that.
      const panel = doc.querySelector?.(".tsappkit-tour-panel")?.getBoundingClientRect();
      const height = dialog.getBoundingClientRect?.().height;
      if (panel && height) {
        const gap = 16;
        const top = panel.bottom + gap + height <= w.innerHeight ? panel.bottom + gap : Math.max(gap, panel.top - gap - height);
        dialog.style.top = `${top}px`;
        dialog.style.transform = "translateX(-50%)";
      }
    },
    closeFiles,
    end: stop,
  };
  w.__tsappkitWalk = side;

  if (!opts.pointer) return;
  // A video shows no system cursor, so a dot follows the mouse and a ring spreads out from each click.
  // Both sit above the tour's overlay and take no input.
  const draw = () => {
    const doc = w.document;
    const dot = doc.createElement("div");
    dot.className = "tsappkit-walk-pointer";
    const base = "position:fixed;z-index:2147483647;pointer-events:none;border-radius:50%;";
    dot.style.cssText = base + "display:none;width:18px;height:18px;margin:-9px 0 0 -9px;background:rgba(239,68,68,.85);box-shadow:0 0 0 2px #fff;";
    doc.documentElement.append(dot);
    w.addEventListener("mousemove", (e: MouseEvent) => {
      dot.style.display = "block";
      dot.style.left = `${e.clientX}px`;
      dot.style.top = `${e.clientY}px`;
    }, true);
    w.addEventListener("mousedown", (e: MouseEvent) => {
      const ring = doc.createElement("div");
      ring.className = "tsappkit-walk-ripple";
      ring.style.cssText = base + `left:${e.clientX}px;top:${e.clientY}px;width:36px;height:36px;margin:-18px 0 0 -18px;border:3px solid rgba(239,68,68,.9);`;
      doc.documentElement.append(ring);
      const anim = ring.animate([{ transform: "scale(.4)", opacity: 1 }, { transform: "scale(1.6)", opacity: 0 }], { duration: 450, easing: "ease-out" });
      anim.onfinish = () => ring.remove();
    }, true);
  };
  if (w.document.documentElement) draw();
  else w.document.addEventListener("DOMContentLoaded", draw);
}
