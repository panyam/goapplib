import { describe, expect, it, vi } from "vitest";
import { installPage, type PageSide } from "./page";

// A stand-in for tsappkit's Tour that records what the page side asked of it.
class FakeTour {
  static made: FakeTour[] = [];
  at = -1;
  ended: string | null = null;
  attachedTo: unknown = null;
  detached = false;
  constructor(public steps: any[], public opts: any) {
    FakeTour.made.push(this);
  }
  start(at: number) {
    this.at = at;
  }
  attach(source: unknown) {
    this.attachedTo = source;
    return () => (this.detached = true);
  }
  end(reason: string) {
    this.ended = reason;
    this.opts.onEnd?.(reason, this.steps[this.at]);
  }
}

const els: Record<string, string[]> = { "#open": ["open-button"], "#menu li": ["li1", "li2"] };
const fakeWindow = (extra: object = {}) => {
  FakeTour.made = [];
  const w: any = {
    document: { documentElement: {}, querySelectorAll: (sel: string) => els[sel] ?? [] },
    tsappkit: { Tour: FakeTour },
    __tsappkitWalkAdvanced: vi.fn(),
    __tsappkitWalkEnded: vi.fn(),
    ...extra,
  };
  installPage({ bus: "appBus", pointer: false }, w);
  return { w, side: w.__tsappkitWalk as PageSide };
};
const steps = [
  { id: "intro", text: "Hello." },
  { id: "open", text: "Open it.", target: ["#open", "#menu li"], advanceOn: "reportOpened" },
];

describe("installPage", () => {
  it("builds a scripted tour whose targets are the selectors' elements now", () => {
    const { side } = fakeWindow({ appBus: { on() {}, off() {} } });
    expect(side.show(steps, 1)).toEqual({ bus: true });
    const t = FakeTour.made[0];
    expect(t.opts.scripted).toBe(true);
    expect(t.at).toBe(1);
    expect(t.steps[0].target()).toEqual([]);
    expect(t.steps[1].target()).toEqual(["open-button", "li1", "li2"]);
    expect(t.steps[1].advanceOn).toEqual({ event: "reportOpened" });
  });

  it("adds the rectangles the driver is about to click to every step's holes, until it clears them", () => {
    const { side } = fakeWindow();
    side.show(steps, 0);
    const box = { x: 10, y: 20, width: 30, height: 40 };
    side.reach([box]);
    const [intro, open] = FakeTour.made[0].steps;
    expect(intro.target()).toEqual([box]);
    expect(open.target()).toEqual(["open-button", "li1", "li2", box]);
    side.reach([]);
    expect(intro.target()).toEqual([]);
    side.reach([box]);
    side.show(steps, 1);
    expect(FakeTour.made[1].steps[0].target()).toEqual([]);
  });

  it("adds the boxes Node found for a located target to the live step's holes", () => {
    const { side } = fakeWindow();
    const located = [{ id: "menu", text: "", located: true as const }, { id: "after", text: "" }];
    side.show(located, 0);
    const box = { x: 1, y: 2, width: 3, height: 4 };
    side.located([box]);
    const [menu, after] = FakeTour.made[0].steps;
    expect(menu.target()).toEqual([box]);
    expect(after.target()).toEqual([]);
  });

  it("passes block to the tour", () => {
    const { side } = fakeWindow();
    side.show([{ id: "a", text: "", block: false }, { id: "b", text: "" }], 0);
    expect(FakeTour.made[0].steps.map((s: any) => s.block)).toEqual([false, undefined]);
  });

  it("matches an equals against the payload's fields, nested ones too", () => {
    const { side } = fakeWindow();
    side.show([{ id: "pick", text: "", advanceOn: { event: "picked", equals: { id: "F2", at: { row: 1 } } } }], 0);
    const where = FakeTour.made[0].steps[0].advanceOn.where;
    expect(FakeTour.made[0].steps[0].advanceOn.event).toBe("picked");
    expect(where({ id: "F2", at: { row: 1, col: 3 }, extra: true })).toBe(true);
    expect(where({ id: "F1", at: { row: 1 } })).toBe(false);
    expect(where({ id: "F2", at: { row: 2 } })).toBe(false);
    expect(where(undefined)).toBe(false);
  });

  it("tells Node when a step's event matches", () => {
    const { w, side } = fakeWindow();
    side.show(steps, 1);
    FakeTour.made[0].opts.onAdvance(steps[1], 1);
    expect(w.__tsappkitWalkAdvanced).toHaveBeenCalledWith("open", 1);
  });

  it("attaches to the app's event source when the page has one", () => {
    const bus = { on() {}, off() {} };
    expect(fakeWindow().side.show(steps, 0)).toEqual({ bus: false });
    const { side } = fakeWindow({ appBus: bus });
    side.show(steps, 0);
    expect(FakeTour.made[0].attachedTo).toBe(bus);
  });

  it("ends the last tour and detaches it before showing again, without reporting that end", () => {
    const { w, side } = fakeWindow({ appBus: { on() {}, off() {} } });
    side.show(steps, 0);
    side.show(steps, 1);
    expect(FakeTour.made[0].ended).toBe("done");
    expect(FakeTour.made[0].detached).toBe(true);
    expect(w.__tsappkitWalkEnded).not.toHaveBeenCalled();
  });

  it("reports a tour the reader ended, such as off path", () => {
    const { w, side } = fakeWindow();
    side.show(steps, 1);
    FakeTour.made[0].end("offPath");
    expect(w.__tsappkitWalkEnded).toHaveBeenCalledWith("offPath", "open");
  });

  it("says so when tour.iife.js didn't load", () => {
    const { side } = fakeWindow({ tsappkit: undefined });
    expect(side.show(steps, 0)).toEqual({ error: expect.stringContaining("tour.iife.js") });
  });

  it("draws a file dialog with the picked names and the folder, and show removes it", () => {
    const appended: any[] = [];
    const made = () => ({ removed: false, style: {}, innerHTML: "", remove() { this.removed = true; } });
    const { side } = fakeWindow({
      document: { documentElement: { append: (el: any) => appended.push(el) }, querySelectorAll: () => [], createElement: made },
    });
    side.files(["a<b>.txt", "c.txt"], "Downloads");
    const d = appended[0];
    expect(d.className).toBe("tsappkit-walk-files");
    expect(d.innerHTML).toContain("&#128193; Downloads</div>");
    expect(d.innerHTML).toContain(">a&lt;b&gt;.txt</li>");
    expect(d.innerHTML).toContain(">c.txt</li>");
    expect(d.innerHTML).toContain('class="tsappkit-walk-files-open"');
    side.files(["d.txt"], "x");
    expect(d.removed).toBe(true);
    side.show(steps, 0);
    expect(appended[1].removed).toBe(true);
  });
});
