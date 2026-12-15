// #286: an edge holds several drawers, each with its own tabs. The right rail shows a chip per
// right drawer, built from dock.drawers("right") whenever drawersChanged says the list changed. A
// chip opens its drawer by id, lights up while it's open, and takes a drawer tab dropped on it.
// #288: a drawer tab also drops onto the grid, and a finger drags one by a long press.
// Under automation it runs the issues' checks and fails if any answer is wrong.
import "dockview/dist/styles/dockview.css";
import "../_dock/style.css";
import { createDock, LONG_PRESS_MS, type DockStorage, type PanelDef } from "../../../tsappkit-dock/src";
import { failed, ready } from "../_lib/frame";
import { hostFor as fixture, results, still } from "../_dock/fixtures";

const container = document.getElementById("dock")!;
const rail = document.getElementById("rail")!;
const answer = results(document.getElementById("results") as HTMLTableElement);

const panels: PanelDef[] = [
  { id: "canvas", title: "Canvas" },
  { id: "checks", title: "Checks", defaultPlacement: { kind: "drawer", edge: "right", drawer: "checks" } },
  { id: "review", title: "Review", defaultPlacement: { kind: "drawer", edge: "right", drawer: "review" } },
  { id: "rules", title: "Rules", position: { direction: "right", referencePanel: "canvas" } },
  { id: "lexicon", title: "Lexicon", position: { direction: "within", referencePanel: "rules" } },
  { id: "coverage", title: "Coverage", position: { direction: "within", referencePanel: "rules" } },
];

const texts = new Map<string, HTMLElement>();
const hostFor = (id: string): HTMLElement => {
  if (id === "canvas" || id === "checks") return fixture(id);
  let el = texts.get(id);
  if (!el) {
    el = document.createElement("div");
    el.className = "rail-panel";
    el.textContent = `${panels.find((p) => p.id === id)!.title}: the reader moved this panel here.`;
    texts.set(id, el);
  }
  return el;
};

// The demo saves to memory, so each load starts from the default layout. A test reloads by making
// a second dock over the same store.
const saved = new Map<string, string>();
const storage: DockStorage = { getItem: (k) => saved.get(k) ?? null, setItem: (k, v) => void saved.set(k, v), removeItem: (k) => void saved.delete(k) };

const offs: (() => void)[] = [];
function chips(): void {
  for (const off of offs.splice(0)) off();
  rail.replaceChildren(
    ...dock.drawers("right").map((d) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "chip";
      b.dataset.drawer = d.id;
      b.setAttribute("aria-pressed", String(d.open));
      b.innerHTML = `${d.title}<small>${d.panels.length} tab${d.panels.length > 1 ? "s" : ""}</small>`;
      b.addEventListener("click", () => dock.openDrawer(d.id));
      offs.push(dock.dropTarget(b, d.id));
      return b;
    }),
  );
}

const make = () =>
  createDock({
    container,
    panels,
    defaultLayout: [{ id: "canvas" }, { id: "rules", position: { direction: "right", referencePanel: "canvas" } }, { id: "lexicon", position: { direction: "within", referencePanel: "rules" } }, { id: "coverage", position: { direction: "within", referencePanel: "rules" } }],
    hostFor,
    theme: () => "dark",
    storage,
    key: "dock-rail",
    drawers: { right: { size: 300, min: 200 } },
    drawersChanged: () => chips(),
    drawerChanged: () => chips(),
  });
let dock = make();
chips();
document.getElementById("reset")!.addEventListener("click", () => dock.reset());

const chip = (id: string) => rail.querySelector<HTMLButtonElement>(`.chip[data-drawer="${id}"]`);
const chipIds = () => [...rail.querySelectorAll<HTMLElement>(".chip")].map((c) => c.dataset.drawer).join(",");
const drawerEl = (id: string) => container.querySelector<HTMLElement>(`.dock-drawer[data-drawer="${id}"]`);
const tabs = (id: string) => [...(drawerEl(id)?.querySelectorAll<HTMLElement>(".dock-drawer-tab") ?? [])].map((t) => t.dataset.panel).join(",");
const isOpen = (id: string) => drawerEl(id)?.dataset.open === "true";

async function menu(id: string, label: string): Promise<boolean> {
  // A group's ⋯ moves the group's active panel, so the panel comes to the front first.
  dock.show(id);
  dock.toggleDrawer("right", false);
  const where = dock.where(id);
  const anchor =
    where?.kind === "drawer"
      ? drawerEl(where.drawer)!.querySelector<HTMLElement>(`[data-panel="${id}"] .dock-drawer-tab-menu`)
      : dock.api.getPanel(id)!.group.element.querySelector<HTMLElement>(".dock-move-btn");
  anchor!.click();
  await still();
  // A drawer target shows once its edge is picked, and every label names its edge.
  const edge = /\b(left|right|top|bottom)\b/.exec(label)?.[1];
  if (edge) document.querySelector<HTMLButtonElement>(`.dock-menu-edges [data-edge="${edge}"]`)?.click();
  const item = [...document.querySelectorAll<HTMLButtonElement>(".dock-menu-item")].find((b) => b.getAttribute("aria-label") === label);
  item?.click();
  await still();
  return !!item;
}

function drag(panel: string, onto: HTMLElement): void {
  const dt = new DataTransfer();
  const tab = container.querySelector<HTMLElement>(`.dock-drawer-tab[data-panel="${panel}"]`)!;
  tab.dispatchEvent(new DragEvent("dragstart", { bubbles: true, dataTransfer: dt }));
  onto.dispatchEvent(new DragEvent("dragover", { bubbles: true, cancelable: true, dataTransfer: dt }));
  onto.dispatchEvent(new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: dt }));
  tab.dispatchEvent(new DragEvent("dragend", { bubbles: true, dataTransfer: dt }));
}

// A mouse drag of a drawer tab to (x, y) over `onto`, as the browser sends it. dockview picks the
// side of a group from where the pointer is, so the drag carries coordinates.
function dragTo(panel: string, onto: HTMLElement, x: number, y: number): void {
  const dt = new DataTransfer();
  const tab = container.querySelector<HTMLElement>(`.dock-drawer-tab[data-panel="${panel}"]`)!;
  const at = { bubbles: true, cancelable: true, dataTransfer: dt, clientX: x, clientY: y };
  tab.dispatchEvent(new DragEvent("dragstart", at));
  onto.dispatchEvent(new DragEvent("dragenter", at));
  onto.dispatchEvent(new DragEvent("dragover", at));
  onto.dispatchEvent(new DragEvent("drop", at));
  tab.dispatchEvent(new DragEvent("dragend", at));
}

const finger = (type: string, x: number, y: number) =>
  new PointerEvent(type, { bubbles: true, cancelable: true, pointerType: "touch", isPrimary: true, clientX: x, clientY: y });
const centre = (el: Element) => {
  const r = el.getBoundingClientRect();
  return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
};

async function run(): Promise<string[]> {
  const got: string[] = [];
  const check = (key: string, q: string, ok: boolean, detail?: string) => {
    if (!ok) got.push(detail ? `${key} (${detail})` : key);
    answer(key, q, detail ? `${ok ? "yes" : "no"} (${detail})` : ok);
  };

  check("chips", "Checks and Review start as two chips", chipIds() === "checks,review", chipIds());
  chip("checks")!.click();
  check("slide", "The drawer slides in from the right edge", drawerEl("checks")!.getAnimations().length === 1);
  await still();
  check("open", "The Checks chip opens its own drawer, with one tab", isOpen("checks") && !isOpen("review") && tabs("checks") === "checks");
  chip("review")!.click();
  await still();
  check("one-open", "The Review chip opens Review and closes Checks", isOpen("review") && !isOpen("checks"));
  dock.openDrawer("review", false);
  check("slide-out", "Closing leaves the drawer on screen while it slides out", drawerEl("review")!.style.display === "flex" && !isOpen("review"));
  await still();
  check("closed", "Then it's gone", drawerEl("review")!.style.display === "none");

  check("menu-into", "The ⋯ menu moves Rules into the Checks drawer", await menu("rules", "Move to Checks (right)"));
  check("menu-tabs", "Rules is a tab beside Checks, and Review is unchanged", tabs("checks") === "checks,rules" && tabs("review") === "review", `${tabs("checks")} / ${tabs("review")}`);

  check("menu-new", "The ⋯ menu moves Lexicon to a new drawer on the right", await menu("lexicon", "New drawer on the right"));
  check("third", "That adds a third chip", chipIds() === "checks,review,right", chipIds());

  drag("checks", chip("review")!);
  await still();
  check("drop", "A Checks tab dragged onto the Review chip moves there", tabs("review") === "review,checks" && tabs("checks") === "rules", `${tabs("review")} / ${tabs("checks")}`);

  await menu("lexicon", "Dock");
  check("emptied", "Docking Lexicon removes its emptied chip", chipIds() === "checks,review" && dock.where("lexicon")?.kind === "grid", chipIds());

  dock.dispose();
  dock = make();
  chips();
  check("reload", "A reload restores the chips and their tabs", chipIds() === "checks,review" && tabs("checks") === "rules" && tabs("review") === "review,checks", `${chipIds()}: ${tabs("checks")} / ${tabs("review")}`);

  const canvas = dock.api.getPanel("canvas")!.group;
  const target = canvas.element.querySelector<HTMLElement>(".dv-content-container")!;
  const box = target.getBoundingClientRect();
  dragTo("review", target, box.right - 8, box.top + box.height / 2);
  await still();
  const review = dock.api.getPanel("review");
  check(
    "grid-drop",
    "A Review tab dropped on the right side of Canvas opens beside it in the grid",
    dock.where("review")?.kind === "grid" && !!review && review.group !== canvas && review.group.element.getBoundingClientRect().left >= box.left + box.width / 4,
    `${dock.where("review")?.kind}, drawer ${tabs("review")}`,
  );

  const tab = container.querySelector<HTMLElement>('.dock-drawer-tab[data-panel="rules"]')!;
  const from = centre(tab);
  const to = centre(chip("review")!);
  tab.dispatchEvent(finger("pointerdown", from.x, from.y));
  await new Promise((r) => setTimeout(r, LONG_PRESS_MS + 50));
  document.dispatchEvent(finger("pointermove", to.x, to.y));
  const lit = chip("review")!.classList.contains("dock-drop-over") && !!document.querySelector(".dock-drawer-tab-ghost");
  document.dispatchEvent(finger("pointerup", to.x, to.y));
  await still();
  check("touch-lit", "A finger's long press on a tab drags it, and the chip under it lights up", lit);
  check("touch-drop", "Letting go moves Rules into the Review chip's drawer, and its emptied chip goes", tabs("review") === "checks,rules" && chipIds() === "review", `${chipIds()}: ${tabs("review")}`);

  // Leave the demo as a fresh load would, for the screenshot and for whoever opens it next.
  dock.reset();
  await still();
  return got;
}

if (navigator.webdriver) {
  run().then(
    (wrong) => (wrong.length ? failed(`rail checks failed: ${wrong.join(", ")}`) : ready()),
    (err: Error) => failed(err.message),
  );
} else {
  ready();
}
