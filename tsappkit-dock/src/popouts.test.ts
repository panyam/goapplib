import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createDock, type Dock, type DockOptions } from "./dock.js";
import type { DockStorage, PanelDef } from "./layout.js";
import { sized } from "./testenv.js";

// jsdom can't open a window, so window.open hands dockview a same-origin iframe's window and fires
// its load event, which is all dockview waits for before it moves a group in.
let frames: HTMLIFrameElement[];
let opened: number;
let blocked: boolean;
const realOpen = window.open;

function fakeWindow(): Window | null {
  opened++;
  if (blocked) return null;
  const frame = document.createElement("iframe");
  document.body.appendChild(frame);
  frames.push(frame);
  const win = frame.contentWindow as Window & typeof globalThis;
  setTimeout(() => win.dispatchEvent(new win.Event("load")), 0);
  return win;
}

const PANELS: PanelDef[] = [
  { id: "canvas", title: "Canvas" },
  { id: "notes", title: "Notes" },
  { id: "pinned", title: "Pinned", popout: false },
  { id: "log", title: "Log", defaultPlacement: { kind: "drawer", edge: "bottom" } },
];

let container: HTMLElement;
let hosts: Map<string, HTMLElement>;
let docs: string[];
let moves: string[];
let theme: "light" | "dark";
const docks: Dock[] = [];

function make(over: Partial<DockOptions> = {}): Dock {
  const dock = createDock({
    container,
    panels: PANELS,
    defaultLayout: [{ id: "canvas" }, { id: "notes", position: { direction: "right", referencePanel: "canvas" } }, { id: "pinned", position: { direction: "within", referencePanel: "notes" } }],
    hostFor: (id) => {
      let el = hosts.get(id);
      if (!el) {
        el = document.createElement("div");
        el.dataset.host = id;
        hosts.set(id, el);
      }
      return el;
    },
    theme: () => theme,
    onDocument: (doc, isOpen) => docs.push(`${isOpen ? "open" : "close"} ${doc === document ? "page" : "popout"}`),
    moved: (id, _el, to, from, { documentChanged }) => moves.push(`${id} ${from?.kind}→${to?.kind}${documentChanged ? " new-doc" : ""}`),
    ...over,
  });
  docks.push(dock);
  return dock;
}

const settle = () => new Promise((r) => setTimeout(r, 0));
const items = (d: Document = document) => [...d.querySelectorAll<HTMLButtonElement>(".dock-menu .dock-menu-item")].map((b) => b.getAttribute("aria-label"));
const pick = (label: string, d: Document = document) => [...d.querySelectorAll<HTMLButtonElement>(".dock-menu .dock-menu-item")].find((b) => b.getAttribute("aria-label") === label)!.click();
const menuOf = (dock: Dock, id: string) => {
  dock.show(id);
  dock.api.getPanel(id)!.group.element.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
};
const popoutDoc = (dock: Dock, id: string) => {
  const loc = dock.api.getPanel(id)?.group.api.location;
  return loc?.type === "popout" ? loc.getWindow().document : null;
};

beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  sized(container);
  hosts = new Map();
  frames = [];
  opened = 0;
  blocked = false;
  docs = [];
  moves = [];
  theme = "dark";
  window.open = fakeWindow as typeof window.open;
});

afterEach(() => {
  for (const d of docks.splice(0)) d.dispose();
  for (const f of frames) f.remove();
  container.remove();
  document.querySelectorAll(".dock-menu").forEach((m) => m.remove());
  window.open = realOpen;
  document.querySelectorAll("style[data-tsappkit-dock]").forEach((st) => st.remove());
});

describe("popOut (#294)", () => {
  it("moves a grid panel into its own window, and reports the move and the new document", async () => {
    const dock = make();
    expect(await dock.popOut("notes")).toBe(true);
    expect(dock.where("notes")).toEqual({ kind: "popout" });
    const doc = popoutDoc(dock, "notes")!;
    expect(hosts.get("notes")!.ownerDocument).toBe(doc);
    expect(moves).toContain("notes grid→popout new-doc");
    expect(docs).toEqual(["open popout"]);
  });

  it("takes a panel out of a drawer, or a closed one, through the grid", async () => {
    const dock = make();
    expect(await dock.popOut("log")).toBe(true);
    expect(dock.where("log")).toEqual({ kind: "popout" });
    expect(dock.drawers()).toEqual([]);
    dock.toggle("canvas");
    expect(await dock.popOut("canvas")).toBe(true);
    expect(dock.where("canvas")).toEqual({ kind: "popout" });
  });

  it("refuses an unknown id, a panel that opts out, and a dock with popouts off", async () => {
    expect(await make().popOut("nope")).toBe(false);
    expect(await make().popOut("pinned")).toBe(false);
    expect(await make({ popouts: false }).popOut("notes")).toBe(false);
    expect(opened).toBe(0);
  });

  it("resolves false and leaves the panel in the grid when the window is blocked", async () => {
    const dock = make();
    blocked = true;
    expect(await dock.popOut("notes")).toBe(false);
    expect(dock.where("notes")).toEqual({ kind: "grid" });
    expect(docs).toEqual([]);
  });

  it("opens the window at popoutUrl", async () => {
    const urls: string[] = [];
    window.open = ((url: string) => {
      urls.push(String(url));
      return fakeWindow();
    }) as typeof window.open;
    await make({ popoutUrl: "/app/popout" }).popOut("notes");
    await make().popOut("canvas");
    expect(urls).toEqual(["/app/popout", "/popout.html"]);
  });

  it("docks back with place, closing the document", async () => {
    const dock = make();
    await dock.popOut("notes");
    moves = [];
    dock.place("notes", { kind: "grid" });
    await settle();
    expect(dock.where("notes")).toEqual({ kind: "grid" });
    expect(hosts.get("notes")!.ownerDocument).toBe(document);
    expect(moves).toEqual(["notes popout→grid new-doc"]);
    expect(docs).toEqual(["open popout", "close popout"]);
  });

  it("closes each open popout's document on dispose", async () => {
    const dock = make();
    await dock.popOut("notes");
    dock.dispose();
    expect(docs).toEqual(["open popout", "close popout"]);
  });
});

describe("Pop out in the menus (#294)", () => {
  it("offers Pop out after Float in a group's ⋯ menu and a drawer tab's", async () => {
    const dock = make();
    menuOf(dock, "notes");
    expect(items().slice(0, 2)).toEqual(["Float", "Pop out"]);
    pick("Pop out");
    await settle();
    await settle();
    expect(dock.where("notes")).toEqual({ kind: "popout" });

    dock.show("log");
    container.querySelector<HTMLElement>('.dock-drawer-tab[data-panel="log"] .dock-drawer-tab-menu')!.click();
    expect(items().slice(0, 3)).toEqual(["Dock", "Float", "Pop out"]);
  });

  it("leaves Pop out off for a panel that opts out, and for a dock with popouts off", () => {
    const dock = make();
    menuOf(dock, "pinned");
    expect(items()).not.toContain("Pop out");
    const off = make({ popouts: false });
    off.show("log");
    container.querySelectorAll<HTMLElement>('.dock-drawer-tab[data-panel="log"] .dock-drawer-tab-menu')[1].click();
    expect(items()).not.toContain("Pop out");
  });

  it("opens a popout group's ⋯ menu in the popout's document, without Pop out, and docks from it", async () => {
    const dock = make();
    await dock.popOut("notes");
    const doc = popoutDoc(dock, "notes")!;
    doc.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
    expect(document.querySelector(".dock-menu")).toBeNull();
    expect(items(doc)).not.toContain("Pop out");
    expect(items(doc)[0]).toBe("Dock");
    doc.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(doc.querySelector(".dock-menu")).toBeNull();
    doc.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
    pick("Dock", doc);
    await settle();
    expect(dock.where("notes")).toEqual({ kind: "grid" });
  });

  it("gives each Panels row a pop out button, which reads Dock while the panel is out", async () => {
    const dock = make();
    const host = document.createElement("div");
    document.body.appendChild(host);
    dock.panelsMenu(host);
    const open = () => host.querySelector<HTMLButtonElement>(".dock-panels-btn")!.click();
    const button = (id: string) => [...host.querySelectorAll<HTMLElement>(".dock-panels-row")].find((r) => r.querySelector(".dock-panels-item")!.textContent!.includes(id))?.querySelector<HTMLButtonElement>(".dock-panels-popout");
    open();
    expect(button("Notes")!.textContent).toBe("⧉");
    expect(button("Notes")!.title).toBe("Pop out");
    expect(button("Pinned")).toBeNull();
    button("Notes")!.click();
    await settle();
    await settle();
    expect(dock.where("notes")).toEqual({ kind: "popout" });
    open();
    expect(button("Notes")!.textContent).toBe("Dock");
    button("Notes")!.click();
    await settle();
    expect(dock.where("notes")).toEqual({ kind: "grid" });
    host.remove();
  });
});

describe("the Panels menu's pop out button style", () => {
  const rules = () => [...document.querySelectorAll("style")].map((st) => st.textContent ?? "").join("");

  it("adds zero-specificity defaults once per document, so an app's own rules win", () => {
    const dock = make();
    const a = document.createElement("div");
    const b = document.createElement("div");
    document.body.append(a, b);
    dock.panelsMenu(a);
    dock.panelsMenu(b);
    expect(rules().match(/:where\(\.dock-panels-popout\)/g)).toHaveLength(1);
    expect(rules()).toContain("background: none");
    a.remove();
    b.remove();
  });
});

describe("theme in popouts (#294)", () => {
  it("applies a theme switch to every open popout", async () => {
    const dock = make();
    await dock.popOut("notes");
    const win = popoutDoc(dock, "notes")!.querySelector(".dv-popout-window")!;
    expect(win.classList.contains("dockview-theme-dark")).toBe(true);
    theme = "light";
    dock.applyTheme();
    expect(win.classList.contains("dockview-theme-light")).toBe(true);
    expect(win.classList.contains("dockview-theme-dark")).toBe(false);
  });
});

describe("restorePopouts (#294)", () => {
  const storage = (): DockStorage => {
    const m = new Map<string, string>();
    return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v), removeItem: (k) => void m.delete(k) };
  };

  const savedWithPopouts = async (store: DockStorage) => {
    const first = make({ storage: store, key: "k" });
    await first.popOut("notes");
    await first.popOut("canvas");
    await settle();
    first.dispose();
    for (const f of frames.splice(0)) f.remove();
    opened = 0;
    docs = [];
  };

  it("brings a saved popout back docked by default, opening no window", async () => {
    const store = storage();
    await savedWithPopouts(store);
    const dock = make({ storage: store, key: "k" });
    await settle();
    await settle();
    expect(opened).toBe(0);
    expect([dock.where("canvas"), dock.where("notes")]).toEqual([{ kind: "grid" }, { kind: "grid" }]);
    expect(dock.api.getPanel("notes")!.group).toBe(dock.api.getPanel("pinned")!.group);
    expect(dock.api.groups.every((g) => g.api.isVisible)).toBe(true);
    expect(docs).toEqual([]);
  });

  it("reopens the windows with restorePopouts reopen", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout"], shouldAdvanceTime: true });
    try {
      const store = storage();
      await savedWithPopouts(store);
      const dock = make({ storage: store, key: "k", restorePopouts: "reopen" });
      await vi.advanceTimersByTimeAsync(500);
      expect(opened).toBe(2);
      expect(dock.where("notes")).toEqual({ kind: "popout" });
    } finally {
      vi.useRealTimers();
    }
  });
});
