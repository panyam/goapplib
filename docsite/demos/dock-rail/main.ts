// #286: an edge holds several drawers, each with its own tabs. The right rail shows a chip per
// right drawer, built from dock.drawers("right") whenever drawersChanged says the list changed. A
// chip opens its drawer by id, lights up while it's open, and takes a drawer tab dropped on it.
// Under automation it runs the issue's checks and fails if any answer is wrong.
import "dockview/dist/styles/dockview.css";
import "../_dock/style.css";
import { createDock, type DockStorage, type PanelDef } from "../../../tsappkit-dock/src";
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
  const item = [...document.querySelectorAll<HTMLButtonElement>(".dock-menu-item")].find((b) => b.textContent === label);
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

  // Leave the demo as a fresh load would, for the screenshot and for whoever opens it next.
  dock.reset();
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
