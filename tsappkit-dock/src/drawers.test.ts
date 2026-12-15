import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DockviewDidDropEvent, type DockviewGroupPanel } from "dockview-core";
import { createDock, type Dock, type DockOptions } from "./dock.js";
import { LONG_PRESS_MS, PANEL_DRAG_TYPE } from "./drawerView.js";
import type { DockStorage, PanelDef, PanelSpec } from "./layout.js";

type Position = "top" | "bottom" | "left" | "right" | "center";
import { resizeObserved, sized } from "./testenv.js";

const KEY = "drawer-dock";
const REGISTRY: PanelDef[] = [
  { id: "files", title: "Files" },
  { id: "diff", title: "Diff" },
  { id: "log", title: "Log", defaultPlacement: { kind: "drawer", edge: "bottom" } },
];
const LAYOUT: PanelSpec[] = [{ id: "diff" }, { id: "files", position: { direction: "left", referencePanel: "diff" } }];

function fakeStorage(): DockStorage & { data: Record<string, string> } {
  const data: Record<string, string> = {};
  return {
    data,
    getItem: (k) => (k in data ? data[k] : null),
    setItem: (k, v) => {
      data[k] = v;
    },
    removeItem: (k) => {
      delete data[k];
    },
  };
}

let container: HTMLElement;
let hosts: Map<string, HTMLElement>;
let calls: string[];
const docks: Dock[] = [];

function make(over: Partial<DockOptions> = {}): Dock {
  const dock = createDock({
    container,
    panels: REGISTRY,
    defaultLayout: LAYOUT,
    resolve: (id) => (id.startsWith("page:") ? { id, title: id.slice(5) } : undefined),
    hostFor: (id) => {
      calls.push(`host ${id}`);
      let el = hosts.get(id);
      if (!el) {
        el = document.createElement("div");
        el.dataset.host = id;
        hosts.set(id, el);
      }
      return el;
    },
    release: (id, el) => {
      calls.push(`release ${id}`);
      expect(el).toBe(hosts.get(id));
    },
    theme: () => "light",
    ...over,
  });
  docks.push(dock);
  return dock;
}

const drawerEl = (edge: string) => container.querySelector<HTMLElement>(`.dock-drawer-${edge}`);
const scrimEl = (edge: string) => container.querySelector<HTMLElement>(`.dock-drawer-scrim-${edge}`);
const tabs = (edge: string) => [...(drawerEl(edge)?.querySelectorAll<HTMLButtonElement>(".dock-drawer-tab") ?? [])].map((b) => b.dataset.panel);
const settle = () => new Promise((r) => setTimeout(r, 0));

beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  sized(container);
  hosts = new Map();
  calls = [];
});

afterEach(() => {
  for (const d of docks.splice(0)) d.dispose();
  container.remove();
  document.querySelectorAll(".dock-menu").forEach((m) => m.remove());
});

describe("defaultPlacement", () => {
  it("starts a panel in its drawer, closed, and leaves the grid to the specs", () => {
    const dock = make();
    expect(dock.where("log")).toEqual({ kind: "drawer", edge: "bottom", drawer: "bottom" });
    expect(dock.where("diff")).toEqual({ kind: "grid" });
    expect(dock.api.getPanel("log")).toBeUndefined();
    expect(tabs("bottom")).toEqual(["log"]);
    expect(drawerEl("bottom")!.style.display).toBe("none");
  });

  it("starts a float panel floating", () => {
    const dock = make({ panels: [...REGISTRY, { id: "ask", title: "Ask", defaultPlacement: { kind: "float" } }] });
    expect(dock.where("ask")).toEqual({ kind: "float" });
  });
});

describe("place", () => {
  it("moves a grid panel into a drawer through release and hostFor, keeping its element", () => {
    const dock = make();
    const el = hosts.get("files")!;
    calls = [];
    expect(dock.place("files", { kind: "drawer", edge: "left" })).toBe(true);
    expect(calls).toEqual(["release files", "host files"]);
    expect(dock.where("files")).toEqual({ kind: "drawer", edge: "left", drawer: "left" });
    expect(dock.api.getPanel("files")).toBeUndefined();
    expect(drawerEl("left")!.contains(el)).toBe(true);
    expect(drawerEl("left")!.style.display).toBe("flex");
  });

  it("moves a drawer panel back to the grid at its position", () => {
    const dock = make();
    calls = [];
    dock.place("log", { kind: "grid" });
    expect(calls).toEqual(["release log", "host log"]);
    expect(dock.where("log")).toEqual({ kind: "grid" });
    expect(dock.api.getPanel("log")!.view.content.element).toBe(hosts.get("log"));
    expect(tabs("bottom")).toEqual([]);
  });

  it("floats a grid panel without releasing it, and docks it back", () => {
    const dock = make();
    calls = [];
    dock.place("files", { kind: "float" });
    expect(dock.where("files")).toEqual({ kind: "float" });
    expect(calls).toEqual([]);
    dock.place("files", { kind: "grid" });
    expect(dock.where("files")).toEqual({ kind: "grid" });
    expect(dock.api.getPanel("files")!.view.content.element).toBe(hosts.get("files"));
  });

  it("moves a panel from one drawer to another", () => {
    const dock = make();
    dock.place("log", { kind: "drawer", edge: "top" });
    expect(tabs("bottom")).toEqual([]);
    expect(tabs("top")).toEqual(["log"]);
    expect(drawerEl("top")!.contains(hosts.get("log")!)).toBe(true);
  });

  it("opens a closed panel where it's told, and refuses an unknown id", () => {
    const dock = make();
    dock.toggle("files");
    expect(dock.where("files")).toBeNull();
    dock.place("files", { kind: "drawer", edge: "right" });
    expect(dock.where("files")).toEqual({ kind: "drawer", edge: "right", drawer: "right" });
    expect(dock.place("nope", { kind: "grid" })).toBe(false);
  });
});

describe("drawers", () => {
  it("shows tabs for several panels and switches between them", () => {
    const dock = make();
    dock.place("files", { kind: "drawer", edge: "bottom" });
    expect(tabs("bottom")).toEqual(["log", "files"]);
    expect(hosts.get("files")!.style.display).toBe("");
    expect(hosts.get("log")!.style.display).toBe("none");
    drawerEl("bottom")!.querySelector<HTMLButtonElement>('[data-panel="log"]')!.click();
    expect(hosts.get("log")!.style.display).toBe("");
    expect(hosts.get("files")!.style.display).toBe("none");
  });

  it("show opens a panel's drawer and brings its tab to the front", () => {
    const dock = make();
    dock.place("files", { kind: "drawer", edge: "bottom" });
    dock.toggleDrawer("bottom", false);
    dock.show("log");
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    expect(hosts.get("log")!.style.display).toBe("");
  });

  it("closes on Escape and on a click on the scrim", () => {
    const dock = make();
    dock.show("log");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(drawerEl("bottom")!.style.display).toBe("none");
    dock.toggleDrawer("bottom");
    expect(scrimEl("bottom")!.style.display).toBe("block");
    scrimEl("bottom")!.click();
    expect(drawerEl("bottom")!.style.display).toBe("none");
  });

  it("toggleDrawer flips a drawer and won't open an empty one", () => {
    const dock = make();
    expect(dock.toggleDrawer("bottom")).toBe(true);
    expect(dock.toggleDrawer("bottom")).toBe(false);
    expect(dock.toggleDrawer("left")).toBe(false);
    dock.place("log", { kind: "grid" });
    expect(dock.toggleDrawer("bottom", true)).toBe(false);
  });

  it("closing a drawer's last panel closes the drawer and releases the panel", () => {
    const dock = make();
    dock.show("log");
    calls = [];
    dock.toggle("log");
    expect(calls).toEqual(["release log"]);
    expect(dock.where("log")).toBeNull();
    expect(drawerEl("bottom")).toBeNull();
    expect(scrimEl("bottom")).toBeNull();
  });

  it("sizes a drawer from a drag on its inner edge, clamped", () => {
    const dock = make({ drawers: { bottom: { min: 100, maxFrac: 0.5 } } });
    container.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 800, right: 1000, bottom: 800, x: 0, y: 0, toJSON() {} }) as DOMRect;
    dock.show("log");
    const handle = drawerEl("bottom")!.querySelector<HTMLElement>(".dock-drawer-handle")!;
    handle.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }) as PointerEvent);
    document.dispatchEvent(Object.assign(new MouseEvent("pointermove", { clientY: 500 }), {}) as PointerEvent);
    expect(drawerEl("bottom")!.style.height).toBe("300px");
    document.dispatchEvent(new MouseEvent("pointermove", { clientY: 10 }) as PointerEvent);
    expect(drawerEl("bottom")!.style.height).toBe("400px");
    document.dispatchEvent(new MouseEvent("pointerup") as PointerEvent);
  });
});

describe("saved drawers", () => {
  it("restores each drawer's panels and active tab, with every drawer closed", () => {
    const storage = fakeStorage();
    const first = make({ storage, key: KEY });
    first.show("log");
    first.place("files", { kind: "drawer", edge: "bottom" });
    first.place("page:guide", { kind: "drawer", edge: "right" });
    first.toggleDrawer("right", false);
    first.dispose();
    hosts = new Map();
    const second = make({ storage, key: KEY });
    expect(tabs("bottom")).toEqual(["log", "files"]);
    expect(hosts.get("files")!.style.display).toBe("");
    expect(hosts.get("log")!.style.display).toBe("none");
    expect(drawerEl("bottom")!.style.display).toBe("none");
    expect(scrimEl("bottom")!.style.display).toBe("none");
    expect(tabs("right")).toEqual(["page:guide"]);
    expect(drawerEl("right")!.style.display).toBe("none");
    expect(second.where("diff")).toEqual({ kind: "grid" });
    second.toggleDrawer("bottom", true);
    expect(hosts.get("files")!.style.display).toBe("");
  });

  it("reopens a drawer saved open when its config sets restoreOpen", () => {
    const storage = fakeStorage();
    const drawers = { bottom: { restoreOpen: true } };
    const first = make({ storage, key: KEY, drawers });
    first.show("log");
    first.place("page:guide", { kind: "drawer", edge: "right" });
    first.dispose();
    const second = make({ storage, key: KEY, drawers });
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    expect(drawerEl("right")!.style.display).toBe("none");
  });

  it("restores a saved drawer size", () => {
    const storage = fakeStorage();
    const first = make({ storage, key: KEY });
    first.show("log");
    container.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 800 }) as DOMRect;
    const handle = drawerEl("bottom")!.querySelector<HTMLElement>(".dock-drawer-handle")!;
    handle.dispatchEvent(new MouseEvent("pointerdown") as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointermove", { clientY: 450 }) as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointerup") as PointerEvent);
    first.dispose();
    const saved = JSON.parse(storage.data[KEY]);
    expect(saved.v).toBe(3);
    expect(saved.drawers).toMatchObject([{ id: "bottom", edge: "bottom", size: 350 }]);
    make({ storage, key: KEY });
    expect(drawerEl("bottom")!.style.height).toBe("350px");
  });

  it("loads a version 1 save as grid only, then puts drawer panels in their drawers", () => {
    const storage = fakeStorage();
    const first = make({ storage, key: KEY, panels: REGISTRY.slice(0, 2) });
    first.dispose();
    const v1 = JSON.parse(storage.data[KEY]);
    storage.data[KEY] = JSON.stringify({ v: 1, panels: v1.panels, layout: v1.layout });
    const dock = make({ storage, key: KEY });
    expect(dock.where("diff")).toEqual({ kind: "grid" });
    expect(dock.where("log")).toEqual({ kind: "drawer", edge: "bottom", drawer: "bottom" });
  });

  it("restores a resolved panel in the grid and drops one resolve no longer knows", () => {
    const storage = fakeStorage();
    const first = make({ storage, key: KEY });
    first.show("page:a");
    first.place("page:b", { kind: "drawer", edge: "left" });
    first.dispose();
    const dock = make({ storage, key: KEY, resolve: (id) => (id === "page:a" ? { id, title: "a" } : undefined) });
    expect(dock.where("page:a")).toEqual({ kind: "grid" });
    expect(dock.where("page:b")).toBeNull();
    expect(tabs("left")).toEqual([]);
  });

  it("reset empties the drawers and puts default drawer panels back", async () => {
    const storage = fakeStorage();
    const dock = make({ storage, key: KEY });
    dock.place("files", { kind: "drawer", edge: "left" });
    dock.place("log", { kind: "grid" });
    dock.show("page:x");
    calls = [];
    dock.reset();
    expect(dock.where("files")).toEqual({ kind: "grid" });
    expect(dock.where("log")).toEqual({ kind: "drawer", edge: "bottom", drawer: "bottom" });
    expect(dock.where("page:x")).toBeNull();
    expect(calls).toContain("release page:x");
    await settle();
    expect(JSON.parse(storage.data[KEY]).drawers).toEqual([{ id: "bottom", edge: "bottom", panels: ["log"], active: "log", size: 420, open: false }]);
  });
});

describe("move menus", () => {
  const items = () => [...document.querySelectorAll<HTMLButtonElement>(".dock-menu .dock-menu-item")].map((b) => b.getAttribute("aria-label"));
  const labels = (sel: string) => [...document.querySelectorAll<HTMLButtonElement>(`.dock-menu ${sel} .dock-menu-item`)].map((b) => b.getAttribute("aria-label"));
  // The open menu: its first row, the edges it offers, the one picked, and the picked edge's targets.
  const menuState = () => ({
    places: labels(".dock-menu-places"),
    edges: [...document.querySelectorAll<HTMLElement>(".dock-menu .dock-menu-edges .dock-menu-item")].map((b) => b.dataset.edge),
    picked: document.querySelector<HTMLElement>('.dock-menu .dock-menu-edges [aria-checked="true"]')?.dataset.edge,
    targets: labels(".dock-menu-targets"),
  });
  const pickEdge = (edge: string) => document.querySelector<HTMLButtonElement>(`.dock-menu .dock-menu-edges [data-edge="${edge}"]`)!.click();
  const pick = (label: string) => [...document.querySelectorAll<HTMLButtonElement>(".dock-menu .dock-menu-item")].find((b) => b.getAttribute("aria-label") === label)!.click();

  it("a group's ⋯ button moves its active panel", () => {
    const dock = make();
    dock.show("files");
    const btn = dock.api.getPanel("files")!.group.element.querySelector<HTMLButtonElement>(".dock-move-btn")!;
    btn.click();
    expect(menuState(), "it opens on the first edge with a drawer").toEqual({
      places: ["Float", "Pop out", "Close"],
      edges: ["left", "right", "top", "bottom"],
      picked: "bottom",
      targets: ["New drawer on the bottom", "Move to Log (bottom)"],
    });
    pickEdge("right");
    expect(document.querySelector(".dock-menu"), "picking an edge keeps the menu open").not.toBeNull();
    expect(menuState().picked).toBe("right");
    expect(menuState().targets).toEqual(["Move to right drawer"]);
    pick("Move to right drawer");
    expect(dock.where("files")).toEqual({ kind: "drawer", edge: "right", drawer: "right" });
    expect(document.querySelector(".dock-menu")).toBeNull();

    dock.show("log");
    drawerEl("bottom")!.querySelector<HTMLElement>('[data-panel="log"] .dock-drawer-tab-menu')!.click();
    expect(menuState().picked, "the next menu opens on the edge picked last").toBe("right");
  });

  it("a drawer tab's ⋯ docks its panel, and leaves out the drawer it's in", () => {
    const dock = make();
    dock.show("log");
    drawerEl("bottom")!.querySelector<HTMLElement>('[data-panel="log"] .dock-drawer-tab-menu')!.click();
    expect(menuState(), "an edge with nothing to offer is left out").toEqual({
      places: ["Dock", "Float", "Pop out", "Close"],
      edges: ["left", "right", "top"],
      picked: "left",
      targets: ["Move to left drawer"],
    });
    pick("Dock");
    expect(dock.where("log")).toEqual({ kind: "grid" });
  });

  it("a drawer tab opens its move menu on Shift+F10 or the context-menu key, with focus on the first item", () => {
    const dock = make();
    dock.show("log");
    const tab = drawerEl("bottom")!.querySelector<HTMLButtonElement>('.dock-drawer-tab[data-panel="log"]')!;
    expect(tab.getAttribute("aria-haspopup")).toBe("menu");
    tab.focus();
    const key = (key: string, init: KeyboardEventInit = {}) => {
      const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
      tab.dispatchEvent(e);
      return e;
    };
    expect(key("m").defaultPrevented).toBe(false);
    expect(document.querySelector(".dock-menu")).toBeNull();
    expect(key("F10", { shiftKey: true }).defaultPrevented).toBe(true);
    expect(items()[0]).toBe("Dock");
    expect(document.activeElement?.getAttribute("aria-label")).toBe("Dock");
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(document.querySelector(".dock-menu")).toBeNull();
    key("ContextMenu");
    expect(items()[0]).toBe("Dock");
    pick("Dock");
    expect(dock.where("log")).toEqual({ kind: "grid" });
  });

  it("Escape with a drawer tab's menu open closes the menu, keeps the drawer open and focuses the tab", () => {
    const dock = make();
    dock.show("log");
    const tab = drawerEl("bottom")!.querySelector<HTMLButtonElement>('.dock-drawer-tab[data-panel="log"]')!;
    tab.dispatchEvent(new KeyboardEvent("keydown", { key: "F10", shiftKey: true, bubbles: true, cancelable: true }));
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(document.querySelector(".dock-menu")).toBeNull();
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    expect(document.activeElement).toBe(tab);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(drawerEl("bottom")!.style.display).toBe("none");
  });

  it("shifts the menu left to fit when its ⋯ is near the window's right edge", () => {
    const dock = make();
    dock.show("log");
    const more = drawerEl("bottom")!.querySelector<HTMLElement>('[data-panel="log"] .dock-drawer-tab-menu')!;
    more.getBoundingClientRect = () => ({ left: window.innerWidth - 20, right: window.innerWidth, top: 10, bottom: 30, width: 20, height: 20 }) as DOMRect;
    const rect = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      if (!this.classList.contains("dock-menu")) return rect.call(this);
      const left = parseInt(this.style.left, 10);
      return { left, right: left + 180, top: 32, bottom: 200, width: 180, height: 168 } as DOMRect;
    };
    try {
      more.click();
    } finally {
      HTMLElement.prototype.getBoundingClientRect = rect;
    }
    expect(document.querySelector<HTMLElement>(".dock-menu")!.style.left).toBe(`${window.innerWidth - 184}px`);
  });

  it("moveMenu: false leaves dockview's headers alone", () => {
    make({ moveMenu: false });
    expect(container.querySelector(".dock-move-btn")).toBeNull();
  });

  it("the Panels menu says where each panel is and lists open resolved panels", () => {
    const dock = make();
    dock.place("files", { kind: "drawer", edge: "left" });
    dock.show("page:guide");
    const host = document.createElement("div");
    document.body.appendChild(host);
    dock.panelsMenu(host);
    host.querySelector<HTMLButtonElement>(".dock-panels-btn")!.click();
    const labels = [...host.querySelectorAll(".dock-panels-item")].map((b) => b.textContent);
    expect(labels).toEqual(["✓ Files · left drawer", "✓ Diff", "✓ Log · bottom drawer", "✓ guide", "  Reset layout"]);
    host.remove();
  });
});

describe("grid placement (#142)", () => {
  const solo: PanelDef[] = [
    { id: "a", title: "A" },
    { id: "b", title: "B" },
    { id: "c", title: "C" },
  ];
  const twoUp: PanelSpec[] = [{ id: "a" }, { id: "b", position: { direction: "right", referencePanel: "a" } }];

  it("show opens a closed panel in the grid even when a float is the active group", () => {
    const dock = make({ panels: solo, defaultLayout: twoUp });
    dock.place("b", { kind: "float" });
    dock.api.getPanel("b")!.api.setActive();
    dock.show("c");
    expect(dock.where("c")).toEqual({ kind: "grid" });
    dock.toggle("a");
    dock.show("a");
    expect(dock.where("a")).toEqual({ kind: "grid" });
  });

  it("skips a position whose reference panel is floating", () => {
    const dock = make({ panels: [...solo.slice(0, 2), { id: "c", title: "C", position: { direction: "below", referencePanel: "b" } }], defaultLayout: twoUp });
    dock.place("b", { kind: "float" });
    dock.show("c");
    expect(dock.where("c")).toEqual({ kind: "grid" });
  });

  it("puts a panel at the grid's edge when the grid is empty", () => {
    const dock = make({ panels: solo, defaultLayout: [{ id: "a" }] });
    dock.place("a", { kind: "float" });
    dock.show("b");
    expect(dock.where("b")).toEqual({ kind: "grid" });
    expect(dock.where("a")).toEqual({ kind: "float" });
  });

  it("docks a drawer panel on the drawer's edge at the drawer's size", () => {
    const grid = (d: Dock) => {
      const j = d.api.toJSON() as unknown as { grid: { orientation: string; root: Node } };
      type Node = { type: string; data: Node[] | { views: string[] } };
      const walk = (n: Node): unknown => (n.type === "leaf" ? (n.data as { views: string[] }).views : (n.data as Node[]).map(walk));
      return { orientation: j.grid.orientation, tree: walk(j.grid.root) };
    };
    const sizes: unknown[] = [];
    const watchSizes = (d: Dock) => {
      const add = d.api.addPanel.bind(d.api);
      d.api.addPanel = ((o: Parameters<typeof add>[0]) => {
        const p = add(o);
        const set = p.api.setSize.bind(p.api);
        p.api.setSize = (s) => (sizes.push(s), set(s));
        return p;
      }) as typeof add;
    };

    const right = make({ drawers: { right: { size: 333 } } });
    watchSizes(right);
    right.place("log", { kind: "drawer", edge: "right" });
    right.place("log", { kind: "grid" });
    expect(grid(right)).toEqual({ orientation: "HORIZONTAL", tree: [["files"], ["diff"], ["log"]] });
    expect(sizes).toEqual([{ width: 333 }]);
    right.dispose();

    sizes.length = 0;
    const bottom = make({ drawers: { bottom: { size: 150 } } });
    watchSizes(bottom);
    bottom.place("log", { kind: "grid" });
    expect(grid(bottom)).toEqual({ orientation: "VERTICAL", tree: [[["files"], ["diff"]], ["log"]] });
    expect(sizes).toEqual([{ height: 150 }]);
  });
});

describe("phone sheets (#140)", () => {
  // jsdom lays nothing out, so the dock gets a 390×800 box to measure drawers against.
  const box = () =>
    vi.spyOn(container, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, width: 390, height: 800, right: 390, bottom: 800, x: 0, y: 0, toJSON: () => ({}) });
  const sheet = (over: Partial<DockOptions> = {}) => {
    box();
    const dock = make({ drawers: { bottom: { size: 0.5, min: 200 } }, ...over });
    dock.show("log");
    return dock;
  };
  const handle = () => drawerEl("bottom")!.querySelector<HTMLElement>(".dock-drawer-handle")!;
  const fire = (el: EventTarget, type: string, y: number, t: number, pointerType = "touch") => {
    const ev = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: 10, clientY: y });
    Object.defineProperty(ev, "pointerType", { value: pointerType });
    Object.defineProperty(ev, "timeStamp", { value: t });
    el.dispatchEvent(ev);
  };
  // A drag from the drawer's top edge at y=400, through each [y, t] stop, released at the last one.
  const drag = (from: EventTarget, stops: [number, number][], pointerType = "touch") => {
    fire(from, "pointerdown", 400, 0, pointerType);
    for (const [y, t] of stops) fire(document, "pointermove", y, t, pointerType);
    const [y, t] = stops[stops.length - 1];
    fire(document, "pointerup", y, t + 10, pointerType);
  };

  it("sizes a drawer from a share of the dock", () => {
    sheet();
    expect(drawerEl("bottom")!.style.height).toBe("400px");
  });

  it("closes when dragged past half its minimum, and keeps the size it had", () => {
    const dock = sheet();
    drag(handle(), [[600, 500], [720, 1000]]);
    expect(dock.toggleDrawer("bottom", true)).toBe(true);
    expect(drawerEl("bottom")!.style.height).toBe("400px");
    dock.toggleDrawer("bottom", false);
    drag(handle(), [[600, 500], [720, 1000]]);
    expect(drawerEl("bottom")!.style.display).toBe("none");
  });

  it("resizes and stays open when the drag ends above that", () => {
    sheet();
    drag(handle(), [[450, 500], [500, 1000]]);
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    expect(drawerEl("bottom")!.style.height).toBe("300px");
  });

  it("follows the finger below its minimum, and springs back when let go above half of it", () => {
    sheet();
    fire(handle(), "pointerdown", 400, 0);
    fire(document, "pointermove", 700, 500);
    expect(drawerEl("bottom")!.style.height).toBe("200px");
    expect(drawerEl("bottom")!.style.transform).toBe("translateY(100px)");
    fire(document, "pointermove", 650, 1000);
    fire(document, "pointerup", 650, 1010);
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    expect(drawerEl("bottom")!.style.transform).toBe("");
  });

  it("closes on a touch flick toward the edge, but not on a mouse one or an unknown pointer", () => {
    sheet();
    drag(handle(), [[450, 1000], [500, 1050]], "mouse");
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    drag(handle(), [[450, 1000], [500, 1050]], "");
    expect(drawerEl("bottom")!.style.display).toBe("flex");
    drag(handle(), [[450, 1000], [500, 1050]]);
    expect(drawerEl("bottom")!.style.display).toBe("none");
  });

  it("drags from a bottom drawer's tab strip, and a drag there doesn't also pick a tab", () => {
    const dock = sheet();
    dock.place("files", { kind: "drawer", edge: "bottom" });
    dock.show("log");
    const files = drawerEl("bottom")!.querySelector<HTMLElement>('.dock-drawer-tab[data-panel="files"]')!;
    drag(files, [[450, 500], [500, 1000]]);
    files.click();
    expect(drawerEl("bottom")!.style.height).toBe("300px");
    expect(files.getAttribute("aria-selected")).toBe("false");
    files.click();
    expect(files.getAttribute("aria-selected")).toBe("true");
    drag(files, [[600, 500], [720, 1000]]);
    expect(drawerEl("bottom")!.style.display).toBe("none");
  });

  it("hides the tab strip with tabs: false", () => {
    sheet({ drawers: { bottom: { size: 0.5, tabs: false } } });
    expect(drawerEl("bottom")!.querySelector<HTMLElement>(".dock-drawer-tabs")!.style.display).toBe("none");
  });

  it("reports a drawer opening, closing and changing tab through drawerChanged", () => {
    const seen: string[] = [];
    const dock = make({ drawerChanged: (edge, open, active) => seen.push(`${edge} ${open} ${active}`) });
    expect(seen).toEqual([]);
    dock.show("log");
    dock.place("files", { kind: "drawer", edge: "bottom" });
    dock.toggleDrawer("bottom", false);
    dock.place("files", { kind: "grid" });
    expect(seen).toEqual(["bottom true log", "bottom true files", "bottom false files", "bottom false log"]);
  });
});

describe("saving before the first layout", () => {
  const savedGrid = (storage: { data: Record<string, string> }) => JSON.parse(storage.data[KEY]).layout.grid;

  it("saves the container's size at boot, not dockview's 100 by 100", () => {
    const storage = fakeStorage();
    make({ storage, key: KEY });
    expect(savedGrid(storage)).toMatchObject({ width: 1000, height: 800 });
  });

  it("holds every save while the container has no size, then saves once it has one", async () => {
    const storage = fakeStorage();
    sized(container, 0, 0);
    const dock = make({ storage, key: KEY });
    dock.show("log");
    await settle();
    expect(storage.data[KEY]).toBeUndefined();
    sized(container, 1200, 700);
    resizeObserved(container);
    expect(savedGrid(storage)).toMatchObject({ width: 1200, height: 700 });
    expect(JSON.parse(storage.data[KEY]).drawers[0]).toMatchObject({ id: "bottom", open: true });
  });

  it("doesn't save on dispose if the container never had a size", () => {
    const storage = fakeStorage();
    storage.data[KEY] = "untouched";
    sized(container, 0, 0);
    make({ storage, key: KEY }).dispose();
    expect(storage.data[KEY]).toBe("untouched");
  });
});

describe("several drawers on one edge (#286)", () => {
  const PANELS: PanelDef[] = [
    { id: "canvas", title: "Canvas" },
    { id: "checks", title: "Checks", defaultPlacement: { kind: "drawer", edge: "right", drawer: "checks" } },
    { id: "review", title: "Review", defaultPlacement: { kind: "drawer", edge: "right", drawer: "review" } },
    { id: "rules", title: "Rules" },
    { id: "lexicon", title: "Lexicon" },
  ];
  const rail = (over: Partial<DockOptions> = {}) => make({ panels: PANELS, defaultLayout: [{ id: "canvas" }], ...over });
  const byId = (id: string) => container.querySelector<HTMLElement>(`.dock-drawer[data-drawer="${id}"]`);
  const tabsOf = (id: string) => [...(byId(id)?.querySelectorAll<HTMLButtonElement>(".dock-drawer-tab") ?? [])].map((b) => b.dataset.panel);
  const isOpen = (id: string) => byId(id)?.style.display === "flex";
  const items = () => [...document.querySelectorAll<HTMLButtonElement>(".dock-menu .dock-menu-item")].map((b) => b.getAttribute("aria-label"));
  const labels = (sel: string) => [...document.querySelectorAll<HTMLButtonElement>(`.dock-menu ${sel} .dock-menu-item`)].map((b) => b.getAttribute("aria-label"));
  // The open menu: its first row, the edges it offers, the one picked, and the picked edge's targets.
  const menuState = () => ({
    places: labels(".dock-menu-places"),
    edges: [...document.querySelectorAll<HTMLElement>(".dock-menu .dock-menu-edges .dock-menu-item")].map((b) => b.dataset.edge),
    picked: document.querySelector<HTMLElement>('.dock-menu .dock-menu-edges [aria-checked="true"]')?.dataset.edge,
    targets: labels(".dock-menu-targets"),
  });
  const pickEdge = (edge: string) => document.querySelector<HTMLButtonElement>(`.dock-menu .dock-menu-edges [data-edge="${edge}"]`)!.click();
  const pick = (label: string) => [...document.querySelectorAll<HTMLButtonElement>(".dock-menu .dock-menu-item")].find((b) => b.getAttribute("aria-label") === label)!.click();

  // jsdom has neither DragEvent nor DataTransfer, so a drag is plain Events carrying a stub.
  const transfer = () => {
    const data = new Map<string, string>();
    return {
      get types() {
        return [...data.keys()];
      },
      setData: (t: string, v: string) => void data.set(t, v),
      getData: (t: string) => data.get(t) ?? "",
      effectAllowed: "",
      dropEffect: "",
    };
  };
  const fire = (el: Element, type: string, dt: ReturnType<typeof transfer>) => {
    const e = new Event(type, { bubbles: true, cancelable: true });
    Object.defineProperty(e, "dataTransfer", { value: dt });
    el.dispatchEvent(e);
    return e;
  };
  const dragTab = (panel: string, onto: Element) => {
    const dt = transfer();
    fire(container.querySelector(`.dock-drawer-tab[data-panel="${panel}"]`)!, "dragstart", dt);
    const over = fire(onto, "dragover", dt);
    fire(onto, "drop", dt);
    return over;
  };

  it("keeps two drawers on the right with their own tabs, and opening one closes the other", () => {
    const dock = rail();
    expect(tabsOf("checks")).toEqual(["checks"]);
    expect(tabsOf("review")).toEqual(["review"]);
    expect(dock.where("review")).toEqual({ kind: "drawer", edge: "right", drawer: "review" });
    dock.show("checks");
    expect([isOpen("checks"), isOpen("review")]).toEqual([true, false]);
    dock.show("review");
    expect([isOpen("checks"), isOpen("review")]).toEqual([false, true]);
    expect(dock.openDrawer("checks")).toBe(true);
    expect([isOpen("checks"), isOpen("review")]).toEqual([true, false]);
    expect(dock.toggleDrawer("right")).toBe(false);
    expect([isOpen("checks"), isOpen("review")]).toEqual([false, false]);
    expect(dock.openDrawer("nope")).toBe(false);
  });

  it("leaves a drawer on another edge open", () => {
    const dock = rail();
    dock.place("rules", { kind: "drawer", edge: "left" });
    dock.show("checks");
    expect([isOpen("left"), isOpen("checks")]).toEqual([true, true]);
  });

  it("lists each edge's drawers in order, with their title, tabs and state", () => {
    const dock = rail();
    dock.place("rules", { kind: "drawer", edge: "right", drawer: "checks" });
    dock.place("lexicon", { kind: "drawer", edge: "left" });
    dock.toggleDrawer("left", false);
    expect(dock.drawers("right")).toEqual([
      { id: "checks", edge: "right", title: "Checks", panels: ["checks", "rules"], active: "rules", open: true, size: 420 },
      { id: "review", edge: "right", title: "Review", panels: ["review"], active: "review", open: false, size: 420 },
    ]);
    expect(dock.drawers().map((d) => d.id)).toEqual(["left", "checks", "review"]);
  });

  it("makes a drawer for a new id, and removes it, reporting both, once its last panel leaves", () => {
    const added: string[] = [];
    const changes: string[] = [];
    const dock = rail({
      drawersChanged: (edge, ids) => added.push(`${edge}: ${ids.join(",")}`),
      drawerChanged: (edge, open, active, drawer) => changes.push(`${drawer}@${edge} ${open} ${active ?? "-"}`),
    });
    expect(dock.place("lexicon", { kind: "drawer", edge: "right", drawer: "words" })).toBe(true);
    expect(tabsOf("words")).toEqual(["lexicon"]);
    expect(added).toEqual(["right: checks,review,words"]);
    expect(changes).toEqual(["words@right true lexicon"]);
    calls = [];
    dock.place("lexicon", { kind: "grid" });
    expect(calls).toEqual(["release lexicon", "host lexicon"]);
    expect(byId("words")).toBeNull();
    expect(dock.drawers("right").map((d) => d.id)).toEqual(["checks", "review"]);
    expect(added).toEqual(["right: checks,review,words", "right: checks,review"]);
    expect(changes).toEqual(["words@right true lexicon", "words@right false -"]);
  });

  it("moves a panel between two drawers on one edge through release and hostFor", () => {
    const dock = rail();
    calls = [];
    dock.place("review", { kind: "drawer", edge: "right", drawer: "checks" });
    expect(calls).toEqual(["release review", "host review"]);
    expect(tabsOf("checks")).toEqual(["checks", "review"]);
    expect(byId("review")).toBeNull();
  });

  it("puts a placement with no drawer id into the edge's first drawer", () => {
    const dock = rail();
    dock.place("rules", { kind: "drawer", edge: "right" });
    expect(dock.where("rules")).toEqual({ kind: "drawer", edge: "right", drawer: "checks" });
  });

  it("refuses a drawer id that is on another edge", () => {
    const dock = rail();
    expect(dock.place("rules", { kind: "drawer", edge: "left", drawer: "checks" })).toBe(false);
    expect(dock.where("rules")).toBeNull();
  });

  it("names each drawer in the move menu, and moves into it or into a new one", () => {
    const dock = rail();
    dock.show("checks");
    byId("checks")!.querySelector<HTMLElement>('[data-panel="checks"] .dock-drawer-tab-menu')!.click();
    expect(menuState(), "it opens on the panel's own edge, without its drawer").toEqual({
      places: ["Dock", "Float", "Pop out", "Close"],
      edges: ["left", "right", "top", "bottom"],
      picked: "right",
      targets: ["Move to Review (right)"],
    });
    document.querySelector(".dock-menu")!.remove();

    dock.show("rules");
    dock.api.getPanel("rules")!.group.element.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
    expect(menuState()).toEqual({
      places: ["Float", "Pop out", "Close"],
      edges: ["left", "right", "top", "bottom"],
      picked: "right",
      targets: ["New drawer on the right", "Move to Checks (right)", "Move to Review (right)"],
    });
    const rows = [...document.querySelectorAll(".dock-menu > .dock-menu-row")].map((r) => [...r.querySelectorAll<HTMLButtonElement>(".dock-menu-item")]);
    expect(rows.length, "three rows").toBe(3);
    expect(rows.flat().length, "every button is in a row").toBe(items().length);
    for (const b of rows.flat()) expect(b.title, "every button's tooltip names its action").toBe(b.getAttribute("aria-label"));
    // The first two rows are icons alone. The third names each drawer, and New keeps the edge's icon.
    for (const b of [...rows[0], ...rows[1]]) {
      expect(b.textContent, b.title).toBe("");
      expect(b.querySelector("svg"), b.title).not.toBeNull();
    }
    expect(rows[1].map((b) => b.getAttribute("role"))).toEqual(["menuitemradio", "menuitemradio", "menuitemradio", "menuitemradio"]);
    expect(rows[2].map((b) => b.textContent)).toEqual(["New", "Checks", "Review"]);
    expect(rows[2][0].querySelector("svg")).not.toBeNull();
    expect(document.querySelector<HTMLElement>(".dock-menu")!.style.width, "rows keep their width near the window's edge").toBe("max-content");
    pick("Move to Checks (right)");
    expect(tabsOf("checks")).toEqual(["checks", "rules"]);
    expect(tabsOf("review")).toEqual(["review"]);

    dock.show("lexicon");
    dock.api.getPanel("lexicon")!.group.element.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
    pick("New drawer on the right");
    expect(dock.drawers("right").map((d) => [d.id, d.panels])).toEqual([
      ["checks", ["checks", "rules"]],
      ["review", ["review"]],
      ["right", ["lexicon"]],
    ]);
  });

  it("moves a tab dropped on another drawer's strip, or on a chip made a drop target", () => {
    const dock = rail();
    const over = dragTab("checks", byId("review")!.querySelector(".dock-drawer-tabs")!);
    expect(over.defaultPrevented).toBe(true);
    expect(tabsOf("review")).toEqual(["review", "checks"]);
    expect(byId("checks")).toBeNull();

    dock.place("rules", { kind: "drawer", edge: "left" });
    const chip = document.createElement("button");
    container.appendChild(chip);
    const off = dock.dropTarget(chip, "left");
    const dt = transfer();
    fire(container.querySelector('.dock-drawer-tab[data-panel="review"]')!, "dragstart", dt);
    fire(chip, "dragover", dt);
    expect(chip.classList.contains("dock-drop-over")).toBe(true);
    fire(chip, "drop", dt);
    expect(chip.classList.contains("dock-drop-over")).toBe(false);
    expect(dock.where("review")).toEqual({ kind: "drawer", edge: "left", drawer: "left" });

    off();
    dragTab("checks", chip);
    expect(dock.where("checks")).toEqual({ kind: "drawer", edge: "right", drawer: "review" });
  });

  it("ignores a drag that carries no panel, and a drop on a chip whose drawer is gone", () => {
    const dock = rail();
    const chip = document.createElement("button");
    container.appendChild(chip);
    dock.dropTarget(chip, "gone");
    expect(dragTab("checks", chip).defaultPrevented).toBe(false);
    expect(dock.where("checks")).toEqual({ kind: "drawer", edge: "right", drawer: "checks" });
    const strip = byId("review")!.querySelector(".dock-drawer-tabs")!;
    expect(fire(strip, "dragover", transfer()).defaultPrevented).toBe(false);
  });

  it("cancels a bottom drawer's strip resize when the press turns into a tab drag", () => {
    const dock = make();
    container.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 800, right: 1000, bottom: 800, x: 0, y: 0, toJSON() {} }) as DOMRect;
    dock.show("log");
    const tab = drawerEl("bottom")!.querySelector<HTMLElement>('.dock-drawer-tab[data-panel="log"]')!;
    tab.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientY: 380 }) as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointermove", { clientY: 500 }) as PointerEvent);
    expect(drawerEl("bottom")!.style.height).toBe("300px");
    fire(tab, "dragstart", transfer());
    expect(drawerEl("bottom")!.style.height).toBe("420px");
    document.dispatchEvent(new MouseEvent("pointermove", { clientY: 600 }) as PointerEvent);
    expect(drawerEl("bottom")!.style.height).toBe("420px");
  });

  it("starts an edge's next drawer at the size its last one had", () => {
    const dock = make();
    container.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 800, right: 1000, bottom: 800, x: 0, y: 0, toJSON() {} }) as DOMRect;
    dock.show("log");
    const handle = drawerEl("bottom")!.querySelector<HTMLElement>(".dock-drawer-handle")!;
    handle.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }) as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointermove", { clientY: 450 }) as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointerup") as PointerEvent);
    dock.place("log", { kind: "grid" });
    expect(drawerEl("bottom")).toBeNull();
    dock.place("log", { kind: "drawer", edge: "bottom" });
    expect(drawerEl("bottom")!.style.height).toBe("350px");
  });

  it("names the drawer in the Panels menu when its edge holds more than one", () => {
    const dock = rail();
    dock.place("rules", { kind: "drawer", edge: "left" });
    const host = document.createElement("div");
    document.body.appendChild(host);
    dock.panelsMenu(host);
    host.querySelector<HTMLButtonElement>(".dock-panels-btn")!.click();
    const labels = [...host.querySelectorAll(".dock-panels-item")].map((b) => b.textContent);
    expect(labels.slice(1, 4)).toEqual(["✓ Checks · right drawer (Checks)", "✓ Review · right drawer (Review)", "✓ Rules · left drawer"]);
    host.remove();
  });

  it("saves two drawers on one edge and restores them in order, closed", () => {
    const storage = fakeStorage();
    const first = rail({ storage, key: KEY });
    first.place("rules", { kind: "drawer", edge: "right", drawer: "checks" });
    first.place("lexicon", { kind: "drawer", edge: "right", drawer: "words" });
    first.dispose();
    hosts = new Map();
    const second = rail({ storage, key: KEY });
    expect(second.drawers("right").map((d) => [d.id, d.panels, d.active, d.open])).toEqual([
      ["checks", ["checks", "rules"], "rules", false],
      ["review", ["review"], "review", false],
      ["words", ["lexicon"], "lexicon", false],
    ]);
  });

  it("restores a version 2 save as one drawer per edge", () => {
    const storage = fakeStorage();
    const first = make({ storage, key: KEY });
    first.dispose();
    const saved = JSON.parse(storage.data[KEY]);
    storage.data[KEY] = JSON.stringify({ v: 2, panels: saved.panels, layout: saved.layout, drawers: { bottom: { panels: ["log", "page:a"], active: "page:a", size: 250 } } });
    const dock = make({ storage, key: KEY });
    expect(dock.drawers()).toEqual([{ id: "bottom", edge: "bottom", title: "Log", panels: ["log", "page:a"], active: "page:a", open: false, size: 250 }]);
    expect(dock.where("page:a")).toEqual({ kind: "drawer", edge: "bottom", drawer: "bottom" });
  });

  describe("drops onto the grid and touch drags (#288)", () => {
    // jsdom gives dockview's drop targets no size, so they never fire. These tests fire the events
    // dockview would raise for a drag it didn't start, as the dock-rail demo does for real.
    const dropOnDock = (dock: Dock, panel: string, position: Position, group?: DockviewGroupPanel, index?: number) => {
      const dt = transfer();
      dt.setData(PANEL_DRAG_TYPE, panel);
      const nativeEvent = new Event("drop") as DragEvent;
      Object.defineProperty(nativeEvent, "dataTransfer", { value: dt });
      const component = (dock.api as unknown as { component: Record<string, { fire(e: unknown): void }> }).component;
      let accepted = false;
      const over = { nativeEvent, position, group, target: "content", getData: () => undefined, accept: () => void (accepted = true) };
      (component._onUnhandledDragOver ?? component._onUnhandledDragOverEvent).fire(over);
      component._onDidDrop.fire(new DockviewDidDropEvent({ nativeEvent, position, group, index, api: dock.api, getData: () => undefined }));
      return accepted;
    };
    const groupOf = (dock: Dock, id: string) => dock.api.getPanel(id)!.group;

    it("accepts a drawer tab over the grid and splits the group on the side it's dropped", () => {
      const dock = rail();
      calls = [];
      expect(dropOnDock(dock, "checks", "right", groupOf(dock, "canvas"))).toBe(true);
      expect(dock.where("checks")).toEqual({ kind: "grid" });
      expect(byId("checks")).toBeNull();
      expect(calls).toEqual(["release checks", "host checks"]);
      expect(groupOf(dock, "checks")).not.toBe(groupOf(dock, "canvas"));
      expect(dock.api.activePanel?.id).toBe("checks");
    });

    it("tabs a tab dropped on a group's center into that group, at the index dockview names", () => {
      const dock = rail();
      dock.show("rules");
      dock.place("rules", { kind: "grid" });
      dropOnDock(dock, "review", "center", groupOf(dock, "canvas"), 0);
      expect(groupOf(dock, "review")).toBe(groupOf(dock, "canvas"));
      expect(groupOf(dock, "canvas").panels.map((p) => p.id)[0]).toBe("review");
    });

    it("joins a float when dropped on one", () => {
      const dock = rail();
      dock.place("rules", { kind: "float" });
      dropOnDock(dock, "review", "left", groupOf(dock, "rules"));
      expect(dock.where("review")).toEqual({ kind: "float" });
      expect(groupOf(dock, "review")).toBe(groupOf(dock, "rules"));
    });

    it("puts a tab dropped on the dock's own edge along that edge", () => {
      const dock = rail();
      dropOnDock(dock, "checks", "bottom");
      expect(dock.where("checks")).toEqual({ kind: "grid" });
      expect(dock.api.toJSON().grid.orientation).toBe("VERTICAL");
      expect(groupOf(dock, "checks")).toBe(dock.api.groups[dock.api.groups.length - 1]);
    });

    it("leaves dockview's own drags and other drags alone", () => {
      const dock = rail();
      const component = (dock.api as unknown as { component: Record<string, { fire(e: unknown): void }> }).component;
      let accepted = false;
      const nativeEvent = new Event("dragover") as DragEvent;
      Object.defineProperty(nativeEvent, "dataTransfer", { value: transfer() });
      (component._onUnhandledDragOver ?? component._onUnhandledDragOverEvent).fire({ nativeEvent, position: "center", accept: () => void (accepted = true) });
      expect(accepted).toBe(false);
      dropOnDock(dock, "canvas", "left", groupOf(dock, "canvas"));
      expect(dock.api.panels.map((p) => p.id)).toEqual(["canvas"]);
    });

    // jsdom has no PointerEvent or elementFromPoint. A pointer event is a MouseEvent given a
    // pointerType, and the hit test is stubbed per test.
    const pointer = (type: string, x: number, y: number, pointerType = "touch") => {
      const e = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y });
      Object.defineProperty(e, "pointerType", { value: pointerType });
      return e as PointerEvent;
    };
    const hitting = (el: Element | null) => {
      document.elementFromPoint = () => el;
    };
    const tabEl = (panel: string) => container.querySelector<HTMLElement>(`.dock-drawer-tab[data-panel="${panel}"]`)!;

    afterEach(() => {
      vi.useRealTimers();
      delete (document as { elementFromPoint?: unknown }).elementFromPoint;
    });

    it("drags a tab by a finger's long press onto a chip, lighting the chip while over it", () => {
      vi.useFakeTimers();
      const dock = rail();
      dock.show("checks");
      const chip = document.createElement("button");
      document.body.appendChild(chip);
      dock.dropTarget(chip, "review");
      hitting(null);
      tabEl("checks").dispatchEvent(pointer("pointerdown", 900, 20));
      vi.advanceTimersByTime(LONG_PRESS_MS);
      expect(tabEl("checks").classList.contains("dock-drawer-tab-dragging")).toBe(true);
      expect(document.querySelector(".dock-drawer-tab-ghost")?.textContent).toBe("Checks");
      hitting(chip.appendChild(document.createElement("span")));
      document.dispatchEvent(pointer("pointermove", 40, 300));
      expect(chip.classList.contains("dock-drop-over")).toBe(true);
      document.dispatchEvent(pointer("pointerup", 40, 300));
      expect(chip.classList.contains("dock-drop-over")).toBe(false);
      expect(document.querySelector(".dock-drawer-tab-ghost")).toBeNull();
      expect(dock.where("checks")).toEqual({ kind: "drawer", edge: "right", drawer: "review" });
      chip.remove();
    });

    it("drops a finger-dragged tab on another drawer's strip", () => {
      vi.useFakeTimers();
      const dock = rail();
      dock.show("checks");
      hitting(null);
      tabEl("checks").dispatchEvent(pointer("pointerdown", 900, 20));
      vi.advanceTimersByTime(LONG_PRESS_MS);
      hitting(byId("review")!.querySelector(".dock-drawer-tabs"));
      document.dispatchEvent(pointer("pointermove", 800, 20));
      document.dispatchEvent(pointer("pointerup", 800, 20));
      expect(tabsOf("review")).toEqual(["review", "checks"]);
    });

    it("does nothing when the finger moves before the press is long, lets go early, or drops on no target", () => {
      vi.useFakeTimers();
      const dock = rail();
      dock.show("checks");
      const chip = document.createElement("button");
      document.body.appendChild(chip);
      dock.dropTarget(chip, "review");
      hitting(chip);

      tabEl("checks").dispatchEvent(pointer("pointerdown", 900, 20));
      document.dispatchEvent(pointer("pointermove", 900, 60));
      vi.advanceTimersByTime(LONG_PRESS_MS);
      expect(tabEl("checks").classList.contains("dock-drawer-tab-dragging")).toBe(false);
      document.dispatchEvent(pointer("pointerup", 40, 300));

      tabEl("checks").dispatchEvent(pointer("pointerdown", 900, 20));
      document.dispatchEvent(pointer("pointerup", 900, 20));
      vi.advanceTimersByTime(LONG_PRESS_MS);
      expect(document.querySelector(".dock-drawer-tab-ghost")).toBeNull();

      tabEl("checks").dispatchEvent(pointer("pointerdown", 900, 20));
      vi.advanceTimersByTime(LONG_PRESS_MS);
      hitting(null);
      document.dispatchEvent(pointer("pointerup", 500, 500));
      expect(dock.where("checks")).toEqual({ kind: "drawer", edge: "right", drawer: "checks" });
      expect(tabEl("checks").classList.contains("dock-drawer-tab-dragging")).toBe(false);
      chip.remove();
    });

    it("leaves a mouse press to the browser's own drag", () => {
      vi.useFakeTimers();
      const dock = rail();
      dock.show("checks");
      tabEl("checks").dispatchEvent(pointer("pointerdown", 900, 20, "mouse"));
      vi.advanceTimersByTime(LONG_PRESS_MS);
      expect(document.querySelector(".dock-drawer-tab-ghost")).toBeNull();
      expect(tabEl("checks").draggable).toBe(true);
    });
  });
});

describe("drawer animation", () => {
  type Fake = { el: Element; frames: Keyframe[]; options: KeyframeAnimationOptions; finish: () => void; cancel: () => void; cancelled: boolean };
  let runs: Fake[];
  const proto = HTMLElement.prototype as unknown as { animate?: unknown };

  // jsdom has no Web Animations API, so a stub records each animation and finishes it on demand.
  beforeEach(() => {
    runs = [];
    proto.animate = function (this: Element, frames: Keyframe[], options: KeyframeAnimationOptions) {
      let done!: () => void;
      const finished = new Promise<void>((r) => (done = r));
      const run: Fake & { onfinish: (() => void) | null; finished: Promise<void> } = {
        el: this,
        frames,
        options,
        cancelled: false,
        onfinish: null,
        finished,
        finish: () => {
          run.onfinish?.();
          done();
        },
        cancel: () => {
          run.cancelled = true;
        },
      };
      runs.push(run);
      return run;
    };
  });
  afterEach(() => {
    delete proto.animate;
    vi.unstubAllGlobals();
  });

  const transforms = (r: Fake) => r.frames.map((f) => f.transform ?? `opacity ${f.opacity}`);

  it("slides a drawer in from its edge and out again, fading its scrim", () => {
    const dock = make();
    dock.show("log");
    const root = drawerEl("bottom")!;
    expect(runs.map((r) => [r.el === root ? "drawer" : "scrim", ...transforms(r)])).toEqual([
      ["drawer", "translateY(100%)", "none"],
      ["scrim", "opacity 0", "opacity 1"],
    ]);
    expect(root.dataset.open).toBe("true");
    runs.splice(0).forEach((r) => r.finish());

    dock.toggleDrawer("bottom", false);
    expect(root.dataset.open).toBe("false");
    expect(root.style.display).toBe("flex");
    expect(transforms(runs[0])).toEqual(["none", "translateY(100%)"]);
    runs[0].finish();
    expect(root.style.display).toBe("none");
    expect(scrimEl("bottom")!.style.display).toBe("none");
  });

  it("cancels a slide that another open or close interrupts", () => {
    const dock = make();
    dock.show("log");
    const opening = runs.splice(0);
    dock.toggleDrawer("bottom", false);
    expect(opening.every((r) => r.cancelled)).toBe(true);
    dock.toggleDrawer("bottom", true);
    runs[0].finish();
    expect(drawerEl("bottom")!.style.display).toBe("flex");
  });

  it("doesn't animate with animate: false, or when the reader asks for reduced motion", () => {
    const off = make({ drawers: { bottom: { animate: false } } });
    off.show("log");
    off.toggleDrawer("bottom", false);
    expect(runs).toEqual([]);
    expect(drawerEl("bottom")!.style.display).toBe("none");
    off.dispose();

    vi.stubGlobal("matchMedia", (q: string) => ({ matches: q.includes("reduced-motion"), addEventListener() {}, removeEventListener() {} }));
    const reduced = make();
    reduced.show("log");
    expect(runs).toEqual([]);
  });

  it("starts a drag's close from where the drag left the drawer, and reopens at the size before it", () => {
    const dock = make({ drawers: { bottom: { min: 200 } } });
    container.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 800, right: 1000, bottom: 800, x: 0, y: 0, toJSON() {} }) as DOMRect;
    dock.show("log");
    runs.splice(0).forEach((r) => r.finish());
    const handle = drawerEl("bottom")!.querySelector<HTMLElement>(".dock-drawer-handle")!;
    handle.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }) as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointermove", { clientY: 750 }) as PointerEvent);
    document.dispatchEvent(new MouseEvent("pointerup") as PointerEvent);
    expect(transforms(runs[0])).toEqual(["translateY(150px)", "translateY(100%)"]);
    runs.splice(0).forEach((r) => r.finish());
    dock.show("log");
    expect(drawerEl("bottom")!.style.height).toBe("420px");
  });

  it("keeps a drawer emptied while open in the page until it has slid out, under no id", async () => {
    const dock = make();
    dock.show("log");
    runs.splice(0).forEach((r) => r.finish());
    const root = drawerEl("bottom")!;
    dock.place("log", { kind: "grid" });
    expect(root.isConnected).toBe(true);
    expect(root.dataset.drawer).toBeUndefined();
    expect(dock.drawers()).toEqual([]);
    runs[0].finish();
    await settle();
    expect(root.isConnected).toBe(false);
  });
});
