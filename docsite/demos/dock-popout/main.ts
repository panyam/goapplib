// #294: the dock pops panels out into their own windows. Each panel kind goes out from its ⋯ menu,
// gets used there, and comes back. The table answers #294's done-when checks in whatever browser
// runs it. Under automation it runs on load, and fails the docsite run on any wrong answer.
// (#139 first tried popouts through dock.api; the dock lab page keeps what it found.)
import "dockview/dist/styles/dockview.css";
import "../_dock/style.css";
import { createDock, type Dock, type DockStorage, type PanelDef } from "../../../tsappkit-dock/src";
import { solidPopoutEvents } from "../../../tsappkit-solid/src";
import { KeyboardShortcutManager } from "../../../tsappkit/src";
import { failed, ready } from "../_lib/frame";
import { counts, host, hostFor, rebuildCanvas, release, results, setSolidCount, sleep, solidCount } from "../_dock/fixtures";

const popoutUrl = new URL("popout.html", location.href).pathname;
const panels: PanelDef[] = [
  { id: "canvas", title: "Canvas" },
  { id: "solid", title: "Solid", position: { direction: "right", referencePanel: "canvas" } },
  { id: "notes", title: "Notes", position: { direction: "right", referencePanel: "solid" } },
];
const ids = panels.map((p) => p.id);
const layout = panels.map(({ id, position }) => ({ id, position }));
const show = results(document.getElementById("results") as HTMLTableElement);
const container = document.getElementById("dock")!;
const wrong: string[] = [];
const answer = (key: string, q: string, ok: boolean, detail?: string) => {
  if (!ok) wrong.push(detail ? `${key} (${detail})` : key);
  show(key, q, detail ? `${ok ? "yes" : "no"} (${detail})` : ok);
};

// Every window the page opens, so the reload check can count what the restore opened.
const opened: (Window | null)[] = [];
const realOpen = window.open.bind(window);
window.open = ((...args: Parameters<typeof window.open>) => {
  const w = realOpen(...args);
  opened.push(w);
  return w;
}) as typeof window.open;

const memory = new Map<string, string>();
const storage: DockStorage = { getItem: (k) => memory.get(k) ?? null, setItem: (k, v) => void memory.set(k, v), removeItem: (k) => void memory.delete(k) };
let theme: "light" | "dark" = "dark";
const solid = solidPopoutEvents();
// One shortcut, heard in every popout window through listenTo (#301).
let nKeys = 0;
const keys = new KeyboardShortcutManager({ shortcuts: [{ key: "n", description: "Count a key", handler: () => void nKeys++ }] });
const stops = new Map<Document, () => void>();
const onDocument = (doc: Document, isOpen: boolean): void => {
  solid(doc, isOpen);
  if (isOpen) stops.set(doc, keys.listenTo(doc));
  else {
    stops.get(doc)?.();
    stops.delete(doc);
  }
};
const make = (): Dock =>
  createDock({
    container,
    panels,
    defaultLayout: layout,
    hostFor,
    release,
    storage,
    key: "dock-popout",
    theme: () => theme,
    popoutUrl,
    onDocument,
    // A canvas can't draw once the window it was in has closed, so it gets a new <canvas>.
    moved: (id, _el, _to, _from, { documentChanged }) => {
      if (documentChanged && id === "canvas") rebuildCanvas(id);
    },
  });
let dock = make();
dock.panelsMenu(document.getElementById("panels")!);

const windowOf = (id: string): Window | null => {
  const loc = dock.api.getPanel(id)?.group.api.location;
  return loc?.type === "popout" ? loc.getWindow() : null;
};
const until = async (ok: () => boolean) => {
  for (let i = 0; i < 60 && !ok(); i++) await sleep(50);
  return ok();
};
const pick = (d: Document, label: string) => [...d.querySelectorAll<HTMLButtonElement>(".dock-menu-item")].find((b) => b.getAttribute("aria-label") === label);

// The reader's way out: the ⋯ on the panel's group, then Pop out.
async function popOutFromMenu(id: string): Promise<Window | null> {
  dock.show(id);
  dock.api.getPanel(id)!.group.element.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
  pick(document, "Pop out")?.click();
  await until(() => !!windowOf(id) && host(id)!.ownerDocument === windowOf(id)!.document);
  return windowOf(id);
}

function drawable(cv: HTMLCanvasElement): boolean {
  const g = cv.getContext("2d");
  if (!g) return false;
  g.fillStyle = "#ff0000";
  g.fillRect(0, 0, 1, 1);
  return g.getImageData(0, 0, 1, 1).data[0] === 255;
}

const themeOf = (w: Window | null) => w?.document.querySelector(".dv-popout-window")?.className.match(/dockview-theme-\w+/)?.[0] ?? "none";

async function run(): Promise<void> {
  // ---- out, from each panel's ⋯ menu ----
  const wins = new Map<string, Window | null>();
  for (const id of ids) {
    const w = await popOutFromMenu(id);
    wins.set(id, w);
    answer(`${id}-out`, `${id}: Pop out in its ⋯ menu moves it into its own window`, dock.where(id)?.kind === "popout" && !!w && host(id)!.ownerDocument === w.document);
  }

  // ---- used there ----
  const n0 = solidCount();
  host("solid")!.querySelector<HTMLButtonElement>(".count")!.click();
  answer("solid-click", "Solid: a click in its window reaches its handler, with onDocument: solidPopoutEvents()", solidCount() === n0 + 1);
  const canvasWin = wins.get("canvas") as (Window & typeof globalThis) | null;
  const p0 = counts.get("canvas")!.pointer;
  host("canvas")!.querySelector("canvas")!.dispatchEvent(new canvasWin!.PointerEvent("pointerdown", { bubbles: true }));
  answer("canvas-click", "Canvas: its pointer listener fires in its window", counts.get("canvas")!.pointer === p0 + 1);
  let noteClicks = 0;
  const notes = host("notes")!.querySelector<HTMLTextAreaElement>(".notes")!;
  notes.addEventListener("click", () => noteClicks++);
  notes.click();
  notes.value = "typed in the popout";
  answer("notes-click", "Notes: a plain-DOM click listener fires in its window", noteClicks === 1);

  // ---- theme ----
  theme = "light";
  dock.applyTheme();
  answer("theme", "A theme switch reaches every open window", ids.every((id) => themeOf(windowOf(id)) === "dockview-theme-light"), ids.map((id) => themeOf(windowOf(id))).join(" "));
  theme = "dark";
  dock.applyTheme();

  // ---- the ⋯ in a window ----
  const notesDoc = windowOf("notes")!.document;
  notesDoc.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
  answer("menu-there", "The ⋯ menu of a popped-out panel opens in its window, with Dock first", pick(notesDoc, "Dock") === notesDoc.querySelector(".dock-menu-item") && !document.querySelector(".dock-menu"));
  notesDoc.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));

  // ---- shortcuts in a window ----
  const keyIn = (doc: Document, key: string) => doc.body.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
  const k0 = nKeys;
  keyIn(notesDoc, "n");
  answer("keys-there", "A shortcut fires in a popout window, through KeyboardShortcutManager.listenTo", nKeys === k0 + 1);
  keyIn(notesDoc, "?");
  const helpRow = notesDoc.querySelector<HTMLButtonElement>("#keyboard-help-overlay button.tsappkit-keys-row");
  helpRow?.click();
  answer("keys-help-there", "? opens the shortcut list in that window, and its row runs the shortcut", !!helpRow && nKeys === k0 + 2 && !document.getElementById("keyboard-help-overlay"));

  // ---- back ----
  const canvasDoc = windowOf("canvas")!.document;
  canvasDoc.querySelector<HTMLButtonElement>(".dock-move-btn")!.click();
  pick(canvasDoc, "Dock")!.click();
  await until(() => dock.where("canvas")?.kind === "grid");
  await sleep(100);
  answer("canvas-back", "Canvas: Dock in its window's ⋯ brings it home, and it draws there", dock.where("canvas")?.kind === "grid" && host("canvas")!.ownerDocument === document && drawable(host("canvas")!.querySelector("canvas")!));

  document.querySelector<HTMLButtonElement>("#panels .dock-panels-btn")!.click();
  const row = [...document.querySelectorAll<HTMLElement>("#panels .dock-panels-row")].find((r) => r.textContent!.includes("Canvas"));
  const look = getComputedStyle(row!.querySelector(".dock-panels-popout")!);
  answer(
    "panels-look",
    "The ⧉ has no button border or background, and the page's own colour for it wins",
    look.borderTopWidth === "0px" && look.backgroundColor === "rgba(0, 0, 0, 0)" && look.color === "rgb(56, 189, 248)",
    `${look.borderTopWidth} ${look.backgroundColor} ${look.color}`,
  );
  row?.querySelector<HTMLButtonElement>(".dock-panels-popout")!.click();
  await until(() => !!windowOf("canvas"));
  answer("panels-out", "The Panels menu's ⧉ pops Canvas out again", dock.where("canvas")?.kind === "popout");

  // ---- reload: a new dock over the same save ----
  const saved = (JSON.parse(memory.get("dock-popout") ?? "{}").layout?.popoutGroups ?? []).length;
  dock.dispose();
  await sleep(300);
  const opens0 = opened.length;
  dock = make();
  await sleep(1500);
  answer("reload-windows", `A reload with ${saved} saved windows opens none`, opened.length === opens0 && saved === 3, `${opened.length - opens0} opened, ${saved} saved`);
  answer("reload-docked", "and brings every panel back docked", ids.every((id) => dock.where(id)?.kind === "grid"), ids.map((id) => `${id}:${dock.where(id)?.kind}`).join(" "));
  const sizes = ids.map((id) => dock.api.getPanel(id)?.group.element.getBoundingClientRect().width ?? 0);
  answer("reload-size", "with a width for each group", sizes.every((w) => w > 50), sizes.map(Math.round).join(" "));
  answer("reload-notes", "Notes kept what was typed in its window", host("notes")!.querySelector<HTMLTextAreaElement>(".notes")!.value === "typed in the popout");
  const n1 = solidCount();
  host("solid")!.querySelector<HTMLButtonElement>(".count")!.click();
  answer("solid-home", "Solid's click works at home", solidCount() === n1 + 1);

  for (const w of opened) w?.close();
  setSolidCount(0);
  memory.clear();
  dock.reset();
}

let running = false;
const start = () => {
  if (running) return Promise.resolve();
  running = true;
  wrong.length = 0;
  return run().finally(() => (running = false));
};
document.getElementById("run")!.addEventListener("click", () => {
  start().catch((err: Error) => show("error", "The run stopped", err.message));
});
if (navigator.webdriver) {
  start().then(
    () => (wrong.length ? failed(`popout checks failed: ${wrong.join(", ")}`) : ready()),
    (err: Error) => failed(err.message),
  );
} else ready();
