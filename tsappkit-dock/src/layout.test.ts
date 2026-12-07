import { describe, it, expect } from "vitest";
import {
  loadLayout,
  panelsToPrune,
  panelsToReconcile,
  resolveTheme,
  saveLayout,
  type DockStorage,
  type PanelDef,
  type SavedDrawers,
} from "./layout.js";

const KEY = "test-dock";
const REGISTRY: PanelDef[] = [
  { id: "files", title: "Files" },
  { id: "diff", title: "Diff" },
  { id: "ask", title: "Ask" },
  { id: "reason", title: "Why" },
];
const IDS = REGISTRY.map((p) => p.id);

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

describe("saved layout", () => {
  it("round-trips a layout blob through the versioned wrapper", () => {
    const s = fakeStorage();
    saveLayout(s, KEY, REGISTRY, { grid: { root: 1 } });
    expect(loadLayout(s, KEY)).toEqual({ layout: { grid: { root: 1 } }, savedPanels: IDS, drawers: [] });
  });

  it("stamps the save with a version and the current registry", () => {
    const s = fakeStorage();
    saveLayout(s, KEY, REGISTRY, { any: "blob" });
    expect(JSON.parse(s.data[KEY])).toEqual({ v: 1, panels: IDS, layout: { any: "blob" } });
  });

  it("loads a bare pre-versioning blob with an empty registry", () => {
    const s = fakeStorage();
    s.data[KEY] = JSON.stringify({ grid: { root: 2 } });
    expect(loadLayout(s, KEY)).toEqual({ layout: { grid: { root: 2 } }, savedPanels: [], drawers: [] });
  });

  it("saves drawers as version 3, two on one edge, and loads them back in order", () => {
    const s = fakeStorage();
    const drawers: SavedDrawers = [
      { id: "checks", edge: "right", panels: ["ask"], active: "ask", size: 300, open: true },
      { id: "review", edge: "right", panels: ["files"], size: 360 },
    ];
    saveLayout(s, KEY, REGISTRY, { grid: 1 }, drawers);
    expect(JSON.parse(s.data[KEY])).toEqual({ v: 3, panels: IDS, layout: { grid: 1 }, drawers });
    expect(loadLayout(s, KEY)).toEqual({ layout: { grid: 1 }, savedPanels: IDS, drawers });
  });

  it("loads a version 2 save as one drawer per edge, each with its edge as its id", () => {
    const s = fakeStorage();
    const v2 = { right: { panels: ["files"], size: 360 }, bottom: { panels: ["ask"], active: "ask", size: 300, open: true } };
    s.data[KEY] = JSON.stringify({ v: 2, panels: IDS, layout: {}, drawers: v2 });
    expect(loadLayout(s, KEY)!.drawers).toEqual([
      { id: "right", edge: "right", panels: ["files"], size: 360 },
      { id: "bottom", edge: "bottom", panels: ["ask"], active: "ask", size: 300, open: true },
    ]);
  });

  it("drops malformed drawers and a repeated id from a version 3 save", () => {
    const s = fakeStorage();
    const drawers = [{ id: "a", edge: "left", panels: ["ask"] }, { id: "a", edge: "right", panels: ["files"] }, { id: "b", edge: "middle", panels: [] }, { edge: "top", panels: [] }, "junk"];
    s.data[KEY] = JSON.stringify({ v: 3, panels: IDS, layout: {}, drawers });
    expect(loadLayout(s, KEY)!.drawers).toEqual([{ id: "a", edge: "left", panels: ["ask"] }]);
  });

  it("loads a version 1 save, or a version 2 or 3 save with junk drawers, as grid only", () => {
    const s = fakeStorage();
    s.data[KEY] = JSON.stringify({ v: 1, panels: IDS, layout: {}, drawers: { left: { panels: ["ask"] } } });
    expect(loadLayout(s, KEY)!.drawers).toEqual([]);
    s.data[KEY] = JSON.stringify({ v: 2, panels: IDS, layout: {}, drawers: "nope" });
    expect(loadLayout(s, KEY)!.drawers).toEqual([]);
    s.data[KEY] = JSON.stringify({ v: 3, panels: IDS, layout: {}, drawers: { right: { panels: ["ask"] } } });
    expect(loadLayout(s, KEY)!.drawers).toEqual([]);
  });

  it("returns null when absent", () => {
    expect(loadLayout(fakeStorage(), KEY)).toBeNull();
  });

  it("returns null rather than throwing on a corrupt blob", () => {
    const s = fakeStorage();
    s.data[KEY] = "{not json";
    expect(loadLayout(s, KEY)).toBeNull();
  });

  it("ignores a storage that throws", () => {
    const broken: DockStorage = {
      getItem: () => {
        throw new Error("denied");
      },
      setItem: () => {
        throw new Error("quota");
      },
      removeItem: () => {},
    };
    expect(() => saveLayout(broken, KEY, REGISTRY, {})).not.toThrow();
    expect(loadLayout(broken, KEY)).toBeNull();
  });
});

describe("panelsToReconcile", () => {
  it("returns panels added to the registry since the save", () => {
    expect(panelsToReconcile(IDS.filter((p) => p !== "ask"), REGISTRY)).toEqual(["ask"]);
  });

  it("reconciles nothing when the saved registry matches", () => {
    expect(panelsToReconcile(IDS, REGISTRY)).toEqual([]);
  });

  it("treats a bare save (empty registry) as every panel new", () => {
    expect(panelsToReconcile([], REGISTRY)).toEqual(IDS);
  });

  it("leaves a new panel with defaultOpen: false for the Panels menu", () => {
    const registry = [...REGISTRY, { id: "log", title: "Log", defaultOpen: false }, { id: "map", title: "Map" }];
    expect(panelsToReconcile(IDS, registry)).toEqual(["map"]);
  });
});

describe("panelsToPrune", () => {
  it("returns open panels the registry no longer has", () => {
    expect(panelsToPrune(["files", "old", "diff", "gone"], REGISTRY)).toEqual(["old", "gone"]);
  });

  it("prunes nothing when every open panel is registered", () => {
    expect(panelsToPrune(["diff", "files"], REGISTRY)).toEqual([]);
  });
});

describe("resolveTheme", () => {
  it("honors a forced data-theme over the OS scheme", () => {
    expect(resolveTheme("dark", false)).toBe("dark");
    expect(resolveTheme("light", true)).toBe("light");
  });

  it("follows the OS scheme when unforced", () => {
    expect(resolveTheme(null, true)).toBe("dark");
    expect(resolveTheme(null, false)).toBe("light");
  });
});
