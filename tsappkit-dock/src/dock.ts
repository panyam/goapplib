import { DockviewComponent, themeDark, themeLight } from "dockview-core";
import type {
  CreateComponentOptions,
  DockviewApi,
  DockviewGroupPanel,
  GroupPanelPartInitParameters,
  IContentRenderer,
  IHeaderActionsRenderer,
  ITabRenderer,
} from "dockview-core";
import { DRAWER_DEFAULT, DRAWER_EDGES, type DrawerEdge } from "./drawer.js";
import { DrawerView, PANEL_DRAG_TYPE, type DrawerConfig } from "./drawerView.js";
import {
  dockPopouts,
  documentTheme,
  loadLayout,
  panelsToReconcile,
  saveLayout,
  type DockStorage,
  type PanelDef,
  type PanelPosition,
  type PanelSpec,
  type Placement,
  type SavedDrawers,
} from "./layout.js";

/**
 * Where a panel is: the grid, a float, a drawer, or a dockview popout window. A drawer location
 * always names its drawer's id. Popouts come from `dock.api`, since the dock doesn't place panels
 * there itself (see the dock experiments page for why).
 */
export type PanelLocation = { kind: "grid" } | { kind: "float" } | { kind: "drawer"; edge: DrawerEdge; drawer: string } | { kind: "popout" };

/** One drawer, as `Dock.drawers` lists it. */
export interface DrawerInfo {
  /** The id a `Placement` names it by. */
  id: string;
  edge: DrawerEdge;
  /** Its first panel's title. The move menu names the drawer by it. */
  title: string;
  /** Its panels in tab order. A drawer always has at least one, since emptying it removes it. */
  panels: string[];
  active?: string;
  open: boolean;
  /** Its size as configured, saved or dragged: px, or a share of the drawer host when up to 1. */
  size: number;
}

/** What `moved` gets besides the panel and its old and new place. */
export interface MoveInfo {
  /**
   * True when the panel's element is in a different document from the last time the dock saw it,
   * which happens on the way into a popout window and on the way back. A canvas can't draw again
   * once the window it was in has closed, so rebuild canvases (and WebGL contexts) when this is
   * true. Moves within one document leave canvases working.
   */
  documentChanged: boolean;
}

/** What `createDock` needs. */
export interface DockOptions {
  /** The element dockview renders into. It needs a size, as dockview fills it. */
  container: HTMLElement;
  /** The panel registry, in a stable order. These are the panels the Panels menu lists. */
  panels: readonly PanelDef[];
  /**
   * Describes a panel the registry doesn't list, such as one per document the reader opens.
   * Return undefined for an id that isn't one. A resolvable panel opens with `show(id)`, can be
   * placed anywhere, and is kept when a saved layout names it. The Panels menu lists it while it's
   * open.
   */
  resolve?: (id: string) => PanelDef | undefined;
  /**
   * The arrangement used when nothing is saved, after a rejected save, and on `reset`. Either
   * `addPanel` specs as data, or a function that builds it on the api, for an app that sizes
   * groups after adding them. Registry panels whose `defaultPlacement` is a drawer or a float go
   * there afterwards, whichever form this takes.
   */
  defaultLayout: readonly PanelSpec[] | ((api: DockviewApi) => void);
  /**
   * Returns the element a panel shows. The dock calls it each time the panel arrives somewhere: in
   * the grid, in a float, or in a drawer. Return the same element every time if its content should
   * survive a move, a close and a reopen. It's only called with ids the registry or `resolve` knows.
   */
  hostFor: (id: string) => HTMLElement;
  /**
   * Called when a panel leaves where it was, with the element `hostFor` gave it, already detached.
   * Closing a panel calls it, and so does moving it between the grid and a drawer, before `hostFor`
   * is called for the new place. Moving it between the grid and a float doesn't, since dockview
   * keeps the element. Clearing the layout, as `reset` does, calls it for every open panel.
   */
  release?: (id: string, el: HTMLElement) => void;
  /**
   * Called after a panel ends up somewhere new, with its element already in place. `to` and
   * `from` are where it is and where it was, and null means closed. It covers every way a panel
   * moves: `place`, `show`, `toggle`, Reset layout, the reader dragging a tab into a float, a popout
   * made through `dock.api`, and a popout window closing. It isn't called for the layout the dock
   * starts with. See `MoveInfo.documentChanged` for the one move that breaks a canvas.
   */
  moved?: (id: string, el: HTMLElement, to: PanelLocation | null, from: PanelLocation | null, info: MoveInfo) => void;
  /**
   * Called when a drawer opens, closes, or shows a different tab, with whether it's open, its
   * active panel afterwards, and its id. A phone page uses it to highlight the button for the
   * panel on show. It covers the reader's taps, drags and Escape as well as `show`, `place`,
   * `toggleDrawer`, `openDrawer` and Reset layout, and isn't called for the drawers the dock starts
   * with. An open drawer that is removed reports closed, with no active panel.
   */
  drawerChanged?: (edge: DrawerEdge, open: boolean, active: string | undefined, drawer: string) => void;
  /**
   * Called when a drawer is added to or removed from an edge, with that edge's drawer ids in order
   * afterwards. An app that shows a chip per drawer rebuilds that edge's chips from
   * `dock.drawers(edge)`. It isn't called for the drawers the dock starts with.
   */
  drawersChanged?: (edge: DrawerEdge, drawers: string[]) => void;
  /** Where the layout is saved, usually `localStorage`. Null or absent: nothing is saved. */
  storage?: DockStorage | null;
  /** The storage key. Required with `storage`. */
  key?: string;
  /**
   * Returns the dock's theme. It is read at creation, when `<html data-theme>` or `<html class>`
   * changes, when the OS colour scheme changes, and on `applyTheme()`. Default: `documentTheme()`.
   * A page that marks dark mode with `<html class="dark">` passes a callback that reads the class,
   * and the dock follows it with no observer of its own.
   */
  theme?: () => "light" | "dark";
  /**
   * Each edge's drawer size and bounds, shared by every drawer on that edge. An edge left out gets
   * the defaults from drawer.ts.
   */
  drawers?: Partial<Record<DrawerEdge, DrawerConfig>>;
  /**
   * The element drawers are laid over, and the box their sizes are measured against. Default
   * `container`. The dock makes it `position: relative` if it's static.
   */
  drawerHost?: HTMLElement;
  /**
   * Whether each dockview group gets a ⋯ button that moves its active panel: to Dock, Float, each
   * drawer by its title, or a new drawer on any edge. Default true. Drawer tabs always have one.
   */
  moveMenu?: boolean;
  /**
   * Builds the tab for a panel, as dockview's `createTabComponent` does. Return undefined to use
   * the dock's tab. dockview puts the returned element inside its `role="tab"` element, so a
   * control in it is nested in the tab, which axe reports as `nested-interactive`.
   *
   * The dock's tab shows the title and a close icon. The icon has no role and can't be focused,
   * so it's for the mouse; dockview 8 closes the focused tab on Delete or Backspace (#254).
   */
  tab?: (options: CreateComponentOptions) => ITabRenderer | undefined;
  /**
   * Whether the reader can pop panels out into their own windows: Pop out in each ⋯ menu and a
   * button on each Panels menu row, and `popOut`. Default true. `PanelDef.popout: false` turns it
   * off for one panel.
   */
  popouts?: boolean;
  /**
   * The same-origin page a popout window opens at, before dockview moves the panel into it. It
   * must load as HTML, and an empty page is enough. Default `/popout.html`. A goapplib server
   * serves one with `goapplib.PopoutPage()`. dockview copies the page's stylesheets into it.
   */
  popoutUrl?: string;
  /**
   * What a saved layout's popout windows do on the next load. `dock` (the default) brings each
   * popped-out panel back into the grid group it left, and opens no window. `reopen` lets
   * dockview open them again, which calls `window.open` with no click, and a popup blocker may
   * refuse it.
   */
  restorePopouts?: "dock" | "reopen";
  /**
   * Called with a popout window's document once a panel is in it (`opened` true), and again when
   * the window goes (`opened` false), whether the reader docked the panel, closed the window, or the
   * dock was disposed. Listeners on the page's document don't hear events in a popout, so an app
   * adds its key listeners here, and copies `<style>` elements it adds after dockview copied the
   * page's. tsappkit-solid's `solidPopoutEvents()` returns one for Solid's clicks.
   */
  onDocument?: (doc: Document, opened: boolean) => void;
}

/** A dock made by `createDock`. */
export interface Dock {
  /** The dockview api, for anything the dock doesn't wrap. */
  readonly api: DockviewApi;
  /**
   * Brings a panel to the front wherever it is, opening its drawer if it's in one. A closed panel
   * opens at its `defaultPlacement`. It returns false, and does nothing, for an id that neither the
   * registry nor `resolve` knows.
   */
  show(id: string): boolean;
  /**
   * Moves a panel to `target` and brings it to the front. A closed panel opens there. False for an
   * unknown id.
   */
  place(id: string, target: Placement): boolean;
  /**
   * Moves a panel into its own browser window. A panel in a drawer, or a closed one, goes into the
   * grid first. Resolves true once the panel is in the window, and false, opening nothing, for an
   * unknown id or one popouts are off for. When the browser blocks the window it resolves false
   * and the panel stays in the grid. A panel already popped out comes to the front. `place` with
   * `{kind: "grid"}` docks it again.
   */
  popOut(id: string): Promise<boolean>;
  /** Where a panel is now, or null when it's closed. A panel in a dockview popout reports `popout`. */
  where(id: string): PanelLocation | null;
  /** Opens a closed panel or closes an open one. False for an unknown id. */
  toggle(id: string): boolean;
  /**
   * Opens or closes a drawer on `edge`, or flips it when `open` is absent: the edge's open drawer
   * if it has one, otherwise its first. Returns whether it's open afterwards, and false for an edge
   * with no drawer.
   */
  toggleDrawer(edge: DrawerEdge, open?: boolean): boolean;
  /**
   * Opens or closes the drawer with id `drawer`, or flips it when `open` is absent. Opening one
   * closes the others on its edge. Returns whether it's open afterwards, and false for an unknown id.
   */
  openDrawer(drawer: string, open?: boolean): boolean;
  /**
   * The drawers on `edge` in order, or on every edge when it's absent: the edges in the order
   * left, right, top, bottom, each in its own order. A drawer exists while it holds a panel.
   */
  drawers(edge?: DrawerEdge): DrawerInfo[];
  /**
   * Makes `el` accept a drawer tab dragged onto it, and moves the dragged panel into the drawer
   * with id `drawer`. An app calls it on the chip it shows for that drawer. Each drawer's own tab
   * strip already accepts one. While a tab is over `el` it carries the class `dock-drop-over`. A
   * drop does nothing when the drawer no longer exists. A tab dragged by a finger (a long press,
   * `LONG_PRESS_MS`) finds `el` by hit-testing, so `el` must be the topmost element under the
   * finger. Returns a function that undoes it.
   */
  dropTarget(el: HTMLElement, drawer: string): () => void;
  /**
   * Forgets the saved layout and applies the default one, drawers included. Panels keep their
   * `hostFor` elements.
   */
  reset(): void;
  /** Reads `theme` again and applies it. For a theme setting the dock doesn't watch. */
  applyTheme(): void;
  /**
   * Adds a Panels menu button to `host`. Its list has one item per registry panel and per open
   * resolved panel, each toggling its panel, with a ✓ on the open ones and where a panel is when
   * it's not in the grid, and then Reset layout. Each row (`dock-panels-row`, a flex row) also has a
   * ⧉ (`dock-panels-popout`) for a panel that can pop out, which reads Dock while it's out. Returns
   * a function that removes it. The elements carry `dock-panels-*` classes and no styles beyond
   * showing and hiding the list and the row's flex, except that the ⧉ gets a plain look (no border
   * or background) from rules with no specificity, which any rule of the app's overrides.
   */
  panelsMenu(host: HTMLElement): () => void;
  /**
   * Saves the layout, stops watching the theme, removes the menus and drawers, and disposes of
   * dockview. Panels in drawers are released. Changes are otherwise saved a microtask after
   * dockview reports them. A dock whose container never had a size saves nothing, here or before,
   * since its grid has no real size to save. A second call does nothing.
   */
  dispose(): void;
}

// The Panels menu's pop out button would otherwise be a browser-default button in a menu the app
// styled. :where() gives these rules no specificity, so any rule of the app's wins.
// The ⋯ menu gets its rows and icon buttons the same way. Its colours come from Canvas and
// CanvasText, which follow the page's color-scheme, so an app restyles only to match its palette.
const DEFAULT_CSS = [
  ":where(.dock-panels-popout) { border: 0; background: none; color: inherit; font: inherit; cursor: pointer; padding: 0 .6em; }",
  ":where(.dock-menu) { display: flex; flex-direction: column; gap: 2px; padding: 4px; box-sizing: border-box; background: Canvas; color: CanvasText; border: 1px solid color-mix(in srgb, currentColor 25%, transparent); border-radius: 6px; box-shadow: 0 4px 12px rgba(0, 0, 0, .18); font: 13px system-ui, sans-serif; }",
  ":where(.dock-menu-row) { display: flex; flex-wrap: wrap; gap: 2px; }",
  ":where(.dock-menu-row + .dock-menu-row) { border-top: 1px solid color-mix(in srgb, currentColor 18%, transparent); padding-top: 2px; }",
  ":where(.dock-menu-item) { display: inline-flex; align-items: center; justify-content: center; gap: 4px; min-width: 28px; height: 28px; padding: 0 6px; box-sizing: border-box; border: 0; border-radius: 4px; background: none; color: inherit; font: inherit; white-space: nowrap; cursor: pointer; }",
  ":where(.dock-menu-item:hover, .dock-menu-item:focus-visible) { background: color-mix(in srgb, currentColor 14%, transparent); outline: none; }",
  ":where(.dock-menu-item[aria-checked=\"true\"]) { background: color-mix(in srgb, currentColor 22%, transparent); box-shadow: inset 0 0 0 1px color-mix(in srgb, currentColor 45%, transparent); }",
  ":where(.dock-menu-item svg) { width: 16px; height: 16px; flex: none; }",
].join("\n");

/** What the ⋯ menu draws on a button: an action's icon, or the edge a drawer is on. */
type MenuIcon = "dock" | "float" | "popout" | "close" | DrawerEdge;

/**
 * One ⋯ menu button. label is its aria-label and tooltip, text shows beside the icon or alone, and
 * plus marks a new drawer.
 */
interface MenuItem {
  label: string;
  icon?: MenuIcon;
  text?: string;
  plus?: boolean;
  act: () => void;
}

// 16 by 16 line icons in currentColor. An edge icon is a window with that side filled, the drawer.
const EDGE_BAR: Record<DrawerEdge, string> = {
  left: '<rect x="2" y="3" width="4" height="10" fill="currentColor" stroke="none"/>',
  right: '<rect x="10" y="3" width="4" height="10" fill="currentColor" stroke="none"/>',
  top: '<rect x="2" y="3" width="12" height="3.5" fill="currentColor" stroke="none"/>',
  bottom: '<rect x="2" y="9.5" width="12" height="3.5" fill="currentColor" stroke="none"/>',
};
const ICON_PATHS: Record<MenuIcon, string> = {
  dock: '<rect x="2" y="3" width="12" height="10" rx="1"/><path d="M8 3v10M2 8h6"/>',
  float: '<rect x="2" y="5" width="9" height="8" rx="1"/><path d="M5 5V3h9v8h-3"/>',
  popout: '<path d="M7 3H3v10h10V9"/><path d="M9.5 2.5H13.5V6.5M13.5 2.5L7.5 8.5"/>',
  close: '<path d="M4 4l8 8M12 4l-8 8"/>',
  left: '<rect x="2" y="3" width="12" height="10" rx="1"/>' + EDGE_BAR.left,
  right: '<rect x="2" y="3" width="12" height="10" rx="1"/>' + EDGE_BAR.right,
  top: '<rect x="2" y="3" width="12" height="10" rx="1"/>' + EDGE_BAR.top,
  bottom: '<rect x="2" y="3" width="12" height="10" rx="1"/>' + EDGE_BAR.bottom,
};
// A new drawer's icon adds a plus, centred in the part of the window the drawer leaves open.
const PLUS_AT: Record<DrawerEdge, [number, number]> = { left: [10, 8], right: [6, 8], top: [8, 9.75], bottom: [8, 6.25] };
const plusAt = ([x, y]: [number, number]): string => `<path d="M${x} ${y - 1.75}v3.5M${x - 1.75} ${y}h3.5" stroke-width="1.4"/>`;

function menuIcon(icon: MenuIcon, plus?: boolean): string {
  const extra = plus && icon in PLUS_AT ? plusAt(PLUS_AT[icon as DrawerEdge]) : "";
  return `<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICON_PATHS[icon]}${extra}</svg>`;
}
const defaultSheets = new WeakMap<Document, CSSStyleSheet>();

// Adds DEFAULT_CSS to `d` once. A constructed stylesheet needs no inline <style>, so a strict CSP
// allows it. A browser without adoptedStyleSheets (Safari before 16.4, jsdom) gets a <style>.
function addDefaultStyles(d: Document): void {
  const view = d.defaultView as (Window & typeof globalThis) | null;
  if (Array.isArray(d.adoptedStyleSheets) && view?.CSSStyleSheet) {
    const have = defaultSheets.get(d);
    if (have && d.adoptedStyleSheets.includes(have)) return;
    const sheet = new view.CSSStyleSheet();
    sheet.replaceSync(DEFAULT_CSS);
    defaultSheets.set(d, sheet);
    d.adoptedStyleSheets = [...d.adoptedStyleSheets, sheet];
    return;
  }
  if (d.querySelector("style[data-tsappkit-dock]")) return;
  const style = d.createElement("style");
  style.dataset.tsappkitDock = "";
  style.textContent = DEFAULT_CSS;
  d.head.appendChild(style);
}

const TOWARD_EDGE: Record<DrawerEdge, PanelPosition["direction"]> = { left: "left", right: "right", top: "above", bottom: "below" };

// The parts of a group, or of the dock's edge, that dockview highlights under a drag.
type DropPosition = "top" | "bottom" | "left" | "right" | "center";
const DROP_DIRECTION: Record<DropPosition, PanelPosition["direction"]> = { top: "above", bottom: "below", left: "left", right: "right", center: "within" };

// dockview 4 to 6 name the hook for a drag it didn't start onUnhandledDragOverEvent, and 7 renames
// it onUnhandledDragOver.
type UnhandledDragOver = (fn: (e: { nativeEvent: Event; accept(): void }) => void) => { dispose(): void };

// The dragged panel's id when `e` carries a drawer tab, read from its DataTransfer. During a
// dragover the data itself is hidden, so `types` is all there is to check.
const carriesPanel = (e: Event): boolean => {
  const dt = (e as DragEvent).dataTransfer;
  return !!dt && [...dt.types].includes(PANEL_DRAG_TYPE);
};

/**
 * Builds a dockview dock from a panel registry. It restores the saved layout when there is one,
 * drawers included, opens the panels added to the registry since it was saved, and closes the
 * ones nothing knows any more. Drawers come back with their panels, tab and size, but closed,
 * unless their `DrawerConfig.restoreOpen` is set. A save that dockview rejects is removed and the
 * default layout applied. Every change after that is saved, once the container has a size.
 *
 * Content lives outside dockview. `hostFor` hands an element to a panel when it arrives somewhere,
 * and `release` hands it back when it leaves, so an app can keep a panel's content alive while the
 * panel is closed or moving between the grid and a drawer.
 */
export function createDock(opts: DockOptions): Dock {
  const { container, panels, hostFor, release } = opts;
  const storage = opts.storage ?? null;
  const key = opts.key ?? "";
  if (storage && !key) throw new Error("createDock: storage needs a key");
  const theme = opts.theme ?? (() => documentTheme(container.ownerDocument));
  let shownTheme: "light" | "dark";
  const doc = container.ownerDocument;
  const byId = new Map(panels.map((p) => [p.id, p]));
  const specs = Array.isArray(opts.defaultLayout) ? (opts.defaultLayout as readonly PanelSpec[]) : null;
  const cleanups: (() => void)[] = [];
  const drawerHost = opts.drawerHost ?? container;
  // Every drawer, in the order it was made. Each edge's drawers keep their order within this list.
  const drawers: DrawerView[] = [];
  // The size the last drawer removed from an edge had, for the next one made there.
  const edgeSize = new Map<DrawerEdge, number>();
  let disposed = false;
  // Set while the dock rebuilds itself, so the drawers' change hooks don't save a half-built state.
  let quiet = 0;

  const defOf = (id: string): PanelDef | undefined => {
    const known = byId.get(id);
    if (known) return known;
    const def = opts.resolve?.(id);
    return def && def.id === id ? def : undefined;
  };

  const renderer = (id: string): IContentRenderer => {
    if (!defOf(id)) return { element: doc.createElement("div"), init: () => {} };
    const element = hostFor(id);
    return { element, init: () => {}, dispose: () => release?.(id, element) };
  };

  const component = new DockviewComponent(container, {
    createComponent: (o) => renderer(o.id),
    // dockview only asks createTabComponent for a tab with a component name, so every tab gets one.
    defaultTabComponent: "tsappkit-dock",
    createTabComponent: (o) => opts.tab?.(o) ?? plainTab(doc),
    // "always" keeps a background tab's content attached, only hidden, in a layer dockview
    // positions over the group. The default detaches it, and an app that finds its content by id
    // at startup would miss the panels behind a tab. The layer also means dragging a tab between
    // groups doesn't re-parent the content, so an iframe in it doesn't reload.
    defaultRenderer: "always",
    theme: (shownTheme = theme()) === "dark" ? themeDark : themeLight,
    ...(opts.moveMenu === false ? {} : { createRightHeaderActionComponent: () => headerMenu() }),
  });
  const api = component.api;
  const unhandled = api as unknown as { onUnhandledDragOver?: UnhandledDragOver; onUnhandledDragOverEvent?: UnhandledDragOver };
  (unhandled.onUnhandledDragOver ?? unhandled.onUnhandledDragOverEvent)?.((e) => {
    if (carriesPanel(e.nativeEvent)) e.accept();
  });
  api.onDidDrop((e) => {
    const id = carriesPanel(e.nativeEvent) ? (e.nativeEvent as DragEvent).dataTransfer!.getData(PANEL_DRAG_TYPE) : "";
    if (!id || !drawerWith(id)) return;
    batch(() => dropInDock(id, e.position, e.group, e.index));
  });

  // ---- where panels are ----

  const drawerWith = (id: string): DrawerView | undefined => drawers.find((d) => d.has(id));
  const drawerById = (id: string): DrawerView | undefined => drawers.find((d) => d.id === id);
  const drawersOn = (edge: DrawerEdge): DrawerView[] => drawers.filter((d) => d.edge === edge);

  const where = (id: string): PanelLocation | null => {
    const d = drawerWith(id);
    if (d) return { kind: "drawer", edge: d.edge, drawer: d.id };
    const panel = api.getPanel(id);
    if (!panel) return null;
    const type = panel.group.api.location.type;
    return type === "floating" ? { kind: "float" } : type === "popout" ? { kind: "popout" } : { kind: "grid" };
  };

  const elementOf = (id: string): HTMLElement | undefined =>
    drawerWith(id)?.elementOf(id) ?? (api.getPanel(id)?.view.content.element as HTMLElement | undefined);

  // A Placement after its drawer is resolved: every drawer target carries the id it goes to.
  type Target = { kind: "grid" } | { kind: "float" } | { kind: "drawer"; edge: DrawerEdge; drawer: string };

  const same = (a: PanelLocation | null, b: Target): boolean =>
    !!a && a.kind === b.kind && (a.kind !== "drawer" || (b.kind === "drawer" && a.drawer === b.drawer));

  // ---- drawers ----

  // A fresh drawer id for `edge`: the edge's own name while no drawer has it, then edge-2, edge-3.
  const newDrawerId = (edge: DrawerEdge): string => {
    if (!drawerById(edge)) return edge;
    let n = 2;
    while (drawerById(`${edge}-${n}`)) n++;
    return `${edge}-${n}`;
  };

  // Resolves a placement's drawer: the named one, or the edge's first, or a new id for the edge.
  // Null when the named drawer is on another edge.
  const resolveTarget = (target: Placement): Target | null => {
    if (target.kind !== "drawer") return target;
    if (target.drawer) {
      const d = drawerById(target.drawer);
      return d && d.edge !== target.edge ? null : { kind: "drawer", edge: target.edge, drawer: target.drawer };
    }
    return { kind: "drawer", edge: target.edge, drawer: drawersOn(target.edge)[0]?.id ?? newDrawerId(target.edge) };
  };

  const drawer = (id: string, edge: DrawerEdge): DrawerView => {
    let d = drawerById(id);
    if (!d) {
      if (doc.defaultView?.getComputedStyle(drawerHost).position === "static") drawerHost.style.position = "relative";
      const config = opts.drawers?.[edge] ?? {};
      const made: DrawerView = new DrawerView(id, edge, drawerHost, config, edgeSize.get(edge) ?? config.size ?? DRAWER_DEFAULT, {
        changed: () => drawerChanged(made),
        opening: () => {
          for (const other of drawersOn(edge)) if (other !== made) other.setOpen(false, false);
        },
        menu: (anchor, panel, returnTo) => moveMenu(anchor, panel, returnTo),
        tabOver: (x, y) => fingerOver(x, y),
        tabDrop: (panel, x, y) => fingerDrop(panel, x, y),
      });
      acceptDrops(made.tabStrip, id);
      drawers.push(made);
      d = made;
    }
    return d;
  };

  // A drawer's change hook. A drawer that lost its last panel is removed before anything is saved
  // or reported, so neither sees an empty drawer.
  const drawerChanged = (d: DrawerView): void => {
    if (!d.ids.length && drawers.includes(d)) {
      drawers.splice(drawers.indexOf(d), 1);
      edgeSize.set(d.edge, d.size);
      dropTargets.delete(d.tabStrip);
      d.dispose();
    }
    changed();
  };

  const drawerStates = (): SavedDrawers => drawers.map((d) => ({ id: d.id, edge: d.edge, ...d.state() }));

  const info = (d: DrawerView): DrawerInfo => ({ id: d.id, edge: d.edge, title: d.title, panels: d.ids, active: d.active, open: d.open, size: d.size });

  // Each element that takes a dropped drawer tab, with the id of the drawer it moves the panel into.
  // A tab dragged by a finger finds its target here, since it makes no HTML5 drag events.
  const dropTargets = new Map<HTMLElement, string>();
  let fingerTarget: HTMLElement | undefined;

  const targetAt = (x: number, y: number): HTMLElement | undefined => {
    const hit = Number.isNaN(x) ? null : doc.elementFromPoint(x, y);
    if (!hit) return undefined;
    for (const [el, id] of dropTargets) if (el.contains(hit) && drawerById(id)) return el;
    return undefined;
  };

  const fingerOver = (x: number, y: number): void => {
    const el = targetAt(x, y);
    if (el === fingerTarget) return;
    fingerTarget?.classList.remove("dock-drop-over");
    el?.classList.add("dock-drop-over");
    fingerTarget = el;
  };

  const fingerDrop = (panel: string, x: number, y: number): void => {
    fingerOver(Number.NaN, Number.NaN);
    const el = targetAt(x, y);
    const d = el && drawerById(dropTargets.get(el)!);
    if (d) place(panel, { kind: "drawer", edge: d.edge, drawer: d.id });
  };

  // Drops of a drawer tab onto `el` move the tab's panel into the drawer with id `target`.
  function acceptDrops(el: HTMLElement, target: string): () => void {
    const carries = (e: DragEvent) => !!e.dataTransfer && [...e.dataTransfer.types].includes(PANEL_DRAG_TYPE);
    const over = (e: DragEvent): void => {
      if (!carries(e) || !drawerById(target)) return;
      e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
      el.classList.add("dock-drop-over");
    };
    const leaveEl = (): void => el.classList.remove("dock-drop-over");
    const drop = (e: DragEvent): void => {
      el.classList.remove("dock-drop-over");
      const d = drawerById(target);
      const panel = e.dataTransfer?.getData(PANEL_DRAG_TYPE);
      if (!carries(e) || !d || !panel) return;
      e.preventDefault();
      place(panel, { kind: "drawer", edge: d.edge, drawer: d.id });
    };
    el.addEventListener("dragover", over);
    el.addEventListener("dragleave", leaveEl);
    el.addEventListener("drop", drop);
    dropTargets.set(el, target);
    return () => {
      if (dropTargets.get(el) === target) dropTargets.delete(el);
      el.removeEventListener("dragover", over);
      el.removeEventListener("dragleave", leaveEl);
      el.removeEventListener("drop", drop);
      leaveEl();
    };
  }

  // ---- moving panels ----

  const usable = (p?: PanelPosition): p is PanelPosition => !!p && (!p.referencePanel || !!api.getPanel(p.referencePanel));
  const inGrid = (p?: PanelPosition): p is PanelPosition =>
    !!p && (!p.referencePanel || (api.getPanel(p.referencePanel)?.group.api.location.type === "grid" && api.getPanel(p.referencePanel)!.group.api.isVisible));

  // Puts a panel in the grid, never in a float, a popout, or a popout's hidden placeholder. A position
  // counts only if its reference panel is in the grid. Without one the panel tabs into the active group, or the first grid group
  // when the active one is a float or a popout, and goes to the grid's edge when the grid is empty.
  const addToGrid = (id: string, prefer?: PanelPosition): void => {
    const def = defOf(id)!;
    const spec = specs?.find((s) => s.id === id);
    const position = [prefer, def.position, spec?.position].find(inGrid);
    if (position) {
      api.addPanel({ id, component: id, title: def.title, position });
      return;
    }
    // While a group is popped out, dockview keeps a hidden placeholder for it in the grid, and a
    // panel tabbed into that would be invisible.
    const showing = (g?: DockviewGroupPanel) => !!g && g.api.location.type === "grid" && g.api.isVisible;
    const active = api.activeGroup;
    const group = showing(active) ? active : api.groups.find(showing);
    api.addPanel({
      id,
      component: id,
      title: def.title,
      position: group ? { referenceGroup: group, direction: "within" } : { direction: "right" },
    });
  };

  const enter = (id: string, target: Target): void => {
    if (target.kind === "drawer") {
      drawer(target.drawer, target.edge).add(id, defOf(id)!.title, hostFor(id));
      return;
    }
    if (!api.getPanel(id)) addToGrid(id);
    const panel = api.getPanel(id)!;
    if (target.kind === "float" && panel.group.api.location.type !== "floating") api.addFloatingGroup(panel);
  };

  const leave = (id: string): void => {
    const d = drawerWith(id);
    if (d) {
      const el = d.remove(id);
      if (el) release?.(id, el);
      return;
    }
    const panel = api.getPanel(id);
    if (panel) api.removePanel(panel);
  };

  const reveal = (id: string): void => {
    const d = drawerWith(id);
    if (d) {
      d.activate(id);
      d.setOpen(true);
      return;
    }
    api.getPanel(id)?.api.setActive();
  };

  // Runs a move with saving and moved held back, then does both once, so a move that passes through
  // a closed state on its way (leave, then enter) reports only where it ended up.
  const batch = (fn: () => void): void => {
    quiet++;
    try {
      fn();
    } finally {
      quiet--;
    }
    changed();
  };

  const place = (id: string, placement: Placement): boolean => {
    const target = resolveTarget(placement);
    if (!defOf(id) || !target) return false;
    batch(() => placeNow(id, target));
    return true;
  };

  const placeNow = (id: string, target: Target): void => {
    const now = where(id);
    if (!same(now, target)) {
      if (now?.kind === "drawer" && target.kind === "grid") {
        // Docking from a drawer puts the panel where the drawer was: on its edge, at its size.
        const size = drawerById(now.drawer)!.pixels;
        leave(id);
        addToGrid(id, { direction: TOWARD_EDGE[now.edge] });
        const horizontal = now.edge === "left" || now.edge === "right";
        api.getPanel(id)?.api.setSize(horizontal ? { width: size } : { height: size });
      } else {
        // Grid to float stays inside dockview, which moves the group and keeps the element. Every
        // other move goes out through release and back in through hostFor.
        if (!(now?.kind === "grid" && target.kind === "float")) leave(id);
        enter(id, target);
      }
    }
    reveal(id);
  };

  // A drawer tab dropped on dockview: `group` is the group under it, absent for the dock's own edge,
  // and `position` the part of it dockview highlighted. Only a grid group splits. A float or a
  // popout takes the panel as a tab.
  const dropInDock = (id: string, position: DropPosition, group?: DockviewGroupPanel, index?: number): void => {
    leave(id);
    if (!group && position === "center") {
      addToGrid(id);
    } else {
      const direction = group && group.api.location.type !== "grid" ? "within" : DROP_DIRECTION[position];
      api.addPanel({
        id,
        component: id,
        title: defOf(id)!.title,
        position: group ? { referenceGroup: group, direction, index } : { direction: direction as Exclude<PanelPosition["direction"], "within"> },
      });
    }
    reveal(id);
  };

  const show = (id: string): boolean => {
    const def = defOf(id);
    if (!def) return false;
    batch(() => {
      if (!where(id)) enterDefault(id);
      reveal(id);
    });
    return true;
  };

  const canPopOut = (id: string): boolean => opts.popouts !== false && !!defOf(id) && defOf(id)!.popout !== false;

  const popOut = async (id: string): Promise<boolean> => {
    if (!canPopOut(id)) return false;
    if (where(id)?.kind === "popout") {
      reveal(id);
      return true;
    }
    if (where(id)?.kind !== "grid" && where(id)?.kind !== "float") batch(() => placeNow(id, { kind: "grid" }));
    const panel = api.getPanel(id);
    if (!panel) return false;
    await api.addPopoutGroup(panel, { popoutUrl: opts.popoutUrl ?? "/popout.html" });
    changed();
    return where(id)?.kind === "popout";
  };

  const toggle = (id: string): boolean => {
    if (!defOf(id)) return false;
    if (!where(id)) return show(id);
    batch(() => leave(id));
    return true;
  };

  // ---- default layout, restore, reset ----

  // Opens a closed panel at its defaultPlacement, or in the grid when that names a drawer on
  // another edge.
  const enterDefault = (id: string): void => {
    enter(id, resolveTarget(defOf(id)!.defaultPlacement ?? { kind: "grid" }) ?? { kind: "grid" });
  };

  const applyDefault = (): void => {
    const elsewhere = (def?: PanelDef) => !!def?.defaultPlacement && def.defaultPlacement.kind === "drawer";
    if (specs) {
      for (const spec of specs) {
        const def = byId.get(spec.id);
        if (!def || elsewhere(def) || api.getPanel(spec.id)) continue;
        const position = usable(spec.position) ? spec.position : undefined;
        api.addPanel({ id: spec.id, component: spec.id, title: spec.title ?? def.title, ...(position ? { position } : {}) });
      }
    } else {
      (opts.defaultLayout as (api: DockviewApi) => void)(api);
    }
    for (const def of panels) {
      const p = def.defaultPlacement;
      if (!p || p.kind === "grid") continue;
      if (p.kind === "drawer" && !where(def.id)) enterDefault(def.id);
      if (p.kind === "float" && (where(def.id)?.kind ?? "grid") === "grid") enter(def.id, p);
    }
  };

  // Emptying each drawer removes it. Reset starts each edge's next drawer at its configured size.
  const clearDrawers = (): void => {
    for (const d of [...drawers]) for (const id of d.ids) leave(id);
    edgeSize.clear();
  };

  const restoreDrawers = (saved: SavedDrawers): void => {
    for (const s of saved) {
      const panels = s.panels.filter((id) => defOf(id) && !where(id));
      // A saved drawer whose panels are all gone has nothing to show, so it isn't made.
      if (!panels.length || (drawerById(s.id) && drawerById(s.id)!.edge !== s.edge)) continue;
      const d = drawer(s.id, s.edge);
      if (typeof s.size === "number" && s.size > 0) d.setSize(s.size, false);
      for (const id of panels) d.add(id, defOf(id)!.title, hostFor(id));
      if (s.active) d.activate(s.active, false);
      // A drawer is somewhere a reader visits and leaves, so a fresh page starts with it closed.
      if (s.open && opts.drawers?.[s.edge]?.restoreOpen) d.setOpen(true, false);
    }
  };

  const restore = (): void => {
    const saved = storage ? loadLayout(storage, key) : null;
    if (!saved) {
      applyDefault();
      return;
    }
    try {
      const { layout, orphans } = opts.restorePopouts === "reopen" ? { layout: saved.layout, orphans: [] } : dockPopouts(saved.layout);
      api.fromJSON(layout as Parameters<DockviewApi["fromJSON"]>[0]);
      for (const panel of [...api.panels]) if (!defOf(panel.id)) api.removePanel(panel);
      for (const id of orphans) if (defOf(id) && !where(id)) addToGrid(id);
      restoreDrawers(saved.drawers);
      for (const id of panelsToReconcile(saved.savedPanels, panels)) {
        if (!where(id)) enterDefault(id);
      }
    } catch (err) {
      console.warn("tsappkit-dock: saved layout rejected, using the default", err);
      storage?.removeItem(key);
      clearDrawers();
      api.clear();
      applyDefault();
    }
  };

  const save = (): void => {
    if (quiet || disposed || !storage || !laidOut) return;
    saveLayout(storage, key, panels, api.toJSON(), drawerStates());
  };

  // What `moved` compares against: each panel's last place, element and document.
  const seen = new Map<string, { at: PanelLocation | null; el?: HTMLElement; doc?: Document }>();
  const key0 = (p: PanelLocation | null) => JSON.stringify(p);
  // What `drawerChanged` compares against: each drawer's edge and last "open active".
  const drawerSeen = new Map<string, { edge: DrawerEdge; state: string }>();
  // What `drawersChanged` compares against: each edge's drawer ids.
  const edgeSeen = new Map<DrawerEdge, string>();

  // Compares every panel's place and document with the last ones seen, and calls `moved` for each
  // that differs. Running it after every change, whatever made it, catches moves made through
  // dock.api and by dockview itself as well as the dock's own.
  const sync = (notify = true): void => {
    if (disposed || quiet) return;
    syncDocuments();
    const ids = new Set([...panels.map((p) => p.id), ...api.panels.map((p) => p.id), ...drawers.flatMap((d) => d.ids), ...seen.keys()]);
    for (const id of ids) {
      if (!defOf(id)) continue;
      const at = where(id);
      const prev = seen.get(id);
      const el = at ? elementOf(id) : prev?.el;
      const doc = at && el ? el.ownerDocument : prev?.doc;
      seen.set(id, { at, el, doc });
      if (!notify || !opts.moved || !el) continue;
      if (key0(at) === key0(prev?.at ?? null) && doc === prev?.doc) continue;
      opts.moved(id, el, at, prev?.at ?? null, { documentChanged: !!prev?.doc && doc !== prev.doc });
    }
    for (const [id, was] of [...drawerSeen]) {
      if (drawerById(id)) continue;
      drawerSeen.delete(id);
      if (notify && was.state !== "false ") opts.drawerChanged?.(was.edge, false, undefined, id);
    }
    for (const d of drawers) {
      const now = `${d.open} ${d.active ?? ""}`;
      const before = drawerSeen.get(d.id)?.state ?? "false ";
      drawerSeen.set(d.id, { edge: d.edge, state: now });
      if (notify && now !== before) opts.drawerChanged?.(d.edge, d.open, d.active, d.id);
    }
    for (const edge of DRAWER_EDGES) {
      const ids = drawersOn(edge).map((d) => d.id);
      const now = ids.join("\n");
      const before = edgeSeen.get(edge) ?? "";
      edgeSeen.set(edge, now);
      if (notify && now !== before) opts.drawersChanged?.(edge, ids);
    }
  };

  const changed = (): void => {
    save();
    sync();
  };

  // ---- popout documents ----

  // The document of each open popout window. Each new one gets the dock's theme, its Escape and
  // click-outside listeners, and `onDocument`, and loses them when its window goes.
  const popoutDocs = new Set<Document>();
  const themeClass = (): string => (shownTheme === "dark" ? themeDark : themeLight).className;
  const themePopout = (d: Document): void => {
    const root = d.querySelector(".dv-popout-window");
    if (!root) return;
    for (const c of [...root.classList]) if (c.startsWith("dockview-theme-")) root.classList.remove(c);
    root.classList.add(themeClass());
  };
  const documentOpened = (d: Document): void => {
    popoutDocs.add(d);
    themePopout(d);
    d.addEventListener("keydown", escape);
    d.addEventListener("pointerdown", outside, true);
    opts.onDocument?.(d, true);
  };
  const documentClosed = (d: Document): void => {
    popoutDocs.delete(d);
    d.removeEventListener("keydown", escape);
    d.removeEventListener("pointerdown", outside, true);
    if (menu?.ownerDocument === d) closeMenu();
    opts.onDocument?.(d, false);
  };
  function syncDocuments(): void {
    const now = new Set<Document>();
    for (const g of api.groups) {
      const loc = g.api.location;
      if (loc.type !== "popout" || !g.panels.length) continue;
      const win = loc.getWindow();
      if (win && !win.closed && win.document.querySelector(".dv-popout-window")) now.add(win.document);
    }
    for (const d of now) if (!popoutDocs.has(d)) documentOpened(d);
    for (const d of [...popoutDocs]) if (!now.has(d)) documentClosed(d);
  }

  const reset = (): void => {
    quiet++;
    try {
      storage?.removeItem(key);
      clearDrawers();
      api.clear();
      applyDefault();
    } finally {
      quiet--;
    }
    changed();
  };

  // dockview sizes its grid from a ResizeObserver a frame after it's built, and reports 100 by 100
  // until then. A save in that window writes the groups squashed into 100 px, and the next visit
  // restores an even split (#148). So the dock lays dockview out from the container before
  // restoring, and while the container has no size (hidden, say) it holds every save until it has.
  const layOut = (): boolean => {
    const w = container.clientWidth;
    const h = container.clientHeight;
    if (w <= 0 || h <= 0) return false;
    api.layout(w, h);
    return true;
  };
  let laidOut = layOut();
  if (!laidOut) {
    const ro = new ResizeObserver(() => {
      if (disposed || !layOut()) return;
      laidOut = true;
      ro.disconnect();
      save();
    });
    ro.observe(container);
    cleanups.push(() => ro.disconnect());
  }

  quiet++;
  try {
    restore();
  } finally {
    quiet--;
  }
  // Save what restore built, so the save names today's registry and a rejected save is replaced,
  // and note where everything starts without calling moved for it.
  save();
  sync(false);
  const sub = api.onDidLayoutChange(() => changed());
  cleanups.push(() => sub.dispose());

  // ---- theme ----

  const applyTheme = (): void => {
    shownTheme = theme();
    component.updateOptions({ theme: shownTheme === "dark" ? themeDark : themeLight });
    for (const d of popoutDocs) themePopout(d);
  };
  // dockview re-applies class names and gap margins on every theme update, and other code on the
  // page may touch <html class> often, so the watchers apply only a change.
  const themeChanged = (): void => {
    if (theme() !== shownTheme) applyTheme();
  };
  const view = doc.defaultView;
  if (view?.MutationObserver) {
    const mo = new view.MutationObserver(themeChanged);
    mo.observe(doc.documentElement, { attributes: true, attributeFilter: ["data-theme", "class"] });
    cleanups.push(() => mo.disconnect());
  }
  const mq = view?.matchMedia?.("(prefers-color-scheme: dark)");
  if (mq?.addEventListener) {
    mq.addEventListener("change", themeChanged);
    cleanups.push(() => mq.removeEventListener("change", themeChanged));
  }

  const escape = (e: KeyboardEvent): void => {
    if (e.key !== "Escape") return;
    // A menu open over a drawer closes alone, so a reader who opened it by key keeps their place.
    if (menu) {
      const back = menuReturn;
      closeMenu();
      back?.focus();
      return;
    }
    for (const d of drawers) d.setOpen(false);
  };
  doc.addEventListener("keydown", escape);
  cleanups.push(() => doc.removeEventListener("keydown", escape));

  // ---- menus ----

  let menu: HTMLElement | null = null;
  let menuReturn: HTMLElement | undefined;
  const closeMenu = (): void => {
    menu?.remove();
    menu = null;
    menuReturn = undefined;
  };
  const outside = (e: Event): void => {
    if (menu && !menu.contains(e.target as Node)) closeMenu();
  };
  doc.addEventListener("pointerdown", outside, true);
  cleanups.push(() => doc.removeEventListener("pointerdown", outside, true), closeMenu);

  // The ⋯ menu's choices: where the panel can go now (Dock, Float, Pop out, Close), and per edge a
  // new drawer and each drawer already there. Each leaves out where the panel already is, and an
  // edge with nothing to offer is left out.
  const moveItems = (id: string): { places: MenuItem[]; edges: Map<DrawerEdge, MenuItem[]>; from?: DrawerEdge } => {
    const now = where(id);
    const from = now?.kind === "drawer" ? drawerById(now.drawer) : undefined;
    const to = (target: Placement) => () => void place(id, target);
    const places: MenuItem[] = [];
    if (now?.kind !== "grid") places.push({ label: "Dock", icon: "dock", act: to({ kind: "grid" }) });
    if (now?.kind !== "float") places.push({ label: "Float", icon: "float", act: to({ kind: "float" }) });
    if (now?.kind !== "popout" && canPopOut(id)) places.push({ label: "Pop out", icon: "popout", act: () => void popOut(id) });
    places.push({ label: "Close", icon: "close", act: () => void toggle(id) });
    const edges = new Map<DrawerEdge, MenuItem[]>();
    for (const edge of DRAWER_EDGES) {
      const items: MenuItem[] = [];
      // A panel alone in a drawer on this edge would only swap that drawer for an identical one.
      if (!(from?.edge === edge && from.ids.length === 1)) {
        items.push({ label: drawersOn(edge).length ? `New drawer on the ${edge}` : `Move to ${edge} drawer`, icon: edge, plus: true, text: "New", act: to({ kind: "drawer", edge, drawer: newDrawerId(edge) }) });
      }
      for (const d of drawersOn(edge)) if (d !== from) items.push({ label: `Move to ${d.title} (${edge})`, text: d.title, act: to({ kind: "drawer", edge, drawer: d.id }) });
      if (items.length) edges.set(edge, items);
    }
    return { places, edges, from: from?.edge };
  };

  // The edge the reader last picked in a ⋯ menu, which the next menu opens on.
  let menuEdge: DrawerEdge | undefined;

  // The ⋯ menu for one panel, in three rows. The first holds Dock, Float, Pop out and Close. The
  // second picks an edge, as radio buttons, and the third holds that edge's new drawer and its
  // drawers by name. It opens on the edge picked last, else the panel's own, else the first edge
  // with drawers. Each button's aria-label and title name its action. It opens in the ⋯'s own
  // document, which is a popout's for a panel popped out. A menu opened by a key passes returnTo:
  // focus moves to the first item, and Escape gives it back to returnTo.
  const moveMenu = (anchor: HTMLElement, id: string, returnTo?: HTMLElement): void => {
    closeMenu();
    const mdoc = anchor.ownerDocument;
    addDefaultStyles(mdoc);
    const { places, edges, from } = moveItems(id);
    const list = mdoc.createElement("div");
    list.className = "dock-menu";
    list.setAttribute("role", "menu");
    list.dataset.panel = id;
    const r = anchor.getBoundingClientRect();
    // max-content keeps the rows whole near the window's right edge, where a fixed box would shrink
    // to the space left and stack its buttons in one column.
    Object.assign(list.style, { width: "max-content", maxWidth: "calc(100vw - 8px)", position: "fixed", left: `${Math.round(r.left)}px`, top: `${Math.round(r.bottom + 2)}px`, zIndex: "calc(var(--dv-overlay-z-index, 999) + 300)" });
    // A ⋯ near the window's right edge would push the menu off-screen, so it shifts left to fit.
    // The third row changes width with the edge, so this runs again on each pick.
    const fit = (): void => {
      list.style.left = `${Math.round(r.left)}px`;
      const over = list.getBoundingClientRect().right - (mdoc.defaultView?.innerWidth ?? Infinity);
      if (over > 0) list.style.left = `${Math.max(0, Math.round(r.left - over - 4))}px`;
    };
    const row = (cls: string): HTMLElement => {
      const el = mdoc.createElement("div");
      el.className = `dock-menu-row ${cls}`;
      el.setAttribute("role", "group");
      list.appendChild(el);
      return el;
    };
    const button = (it: Pick<MenuItem, "label" | "icon" | "plus" | "text">, role = "menuitem"): HTMLButtonElement => {
      const b = mdoc.createElement("button");
      b.type = "button";
      b.className = "dock-menu-item";
      b.setAttribute("role", role);
      b.setAttribute("aria-label", it.label);
      b.title = it.label;
      if (it.icon) b.innerHTML = menuIcon(it.icon, it.plus);
      if (it.text) b.append(mdoc.createTextNode(it.text));
      return b;
    };
    const act = (b: HTMLButtonElement, it: MenuItem): void => {
      b.addEventListener("click", () => {
        closeMenu();
        it.act();
      });
    };

    const placeRow = row("dock-menu-places");
    for (const it of places) {
      const b = button(it);
      act(b, it);
      placeRow.appendChild(b);
    }
    if (edges.size) {
      const edgeRow = row("dock-menu-edges");
      edgeRow.setAttribute("aria-label", "Drawer edge");
      const targets = row("dock-menu-targets");
      const firstWithDrawers = [...edges].find(([e]) => drawersOn(e).length)?.[0];
      let picked = [menuEdge, from, firstWithDrawers].find((e): e is DrawerEdge => !!e && edges.has(e)) ?? [...edges.keys()][0];
      const show = (edge: DrawerEdge): void => {
        picked = edge;
        for (const b of edgeRow.querySelectorAll<HTMLElement>(".dock-menu-item")) b.setAttribute("aria-checked", String(b.dataset.edge === edge));
        targets.replaceChildren();
        targets.dataset.edge = edge;
        for (const it of edges.get(edge)!) {
          const b = button(it);
          b.addEventListener("click", () => {
            menuEdge = edge;
            closeMenu();
            it.act();
          });
          targets.appendChild(b);
        }
        fit();
      };
      for (const edge of edges.keys()) {
        const b = button({ label: `Drawers on the ${edge}`, icon: edge }, "menuitemradio");
        b.dataset.edge = edge;
        b.addEventListener("click", () => {
          menuEdge = edge;
          show(edge);
        });
        edgeRow.appendChild(b);
      }
      mdoc.body.appendChild(list);
      show(picked);
    } else {
      mdoc.body.appendChild(list);
      fit();
    }
    menu = list;
    menuReturn = returnTo;
    if (returnTo) list.querySelector<HTMLElement>(".dock-menu-item")?.focus();
  };

  function headerMenu(): IHeaderActionsRenderer {
    const btn = doc.createElement("button");
    btn.type = "button";
    btn.className = "dock-move-btn";
    btn.textContent = "⋯";
    btn.title = "Move this panel";
    let group: { activePanel?: { id: string } } | undefined;
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      const id = group?.activePanel?.id;
      if (id && defOf(id)) moveMenu(btn, id);
    });
    return {
      element: btn,
      init: (params) => {
        group = params.group as unknown as { activePanel?: { id: string } };
      },
      dispose: () => btn.remove(),
    };
  }

  const panelsMenu = (host: HTMLElement): (() => void) => {
    addDefaultStyles(host.ownerDocument);
    const btn = doc.createElement("button");
    btn.type = "button";
    btn.className = "dock-panels-btn";
    btn.textContent = "Panels ▾";
    btn.setAttribute("aria-haspopup", "true");
    btn.setAttribute("aria-expanded", "false");
    const list = doc.createElement("div");
    list.className = "dock-panels-list";
    list.style.display = "none";
    const setOpen = (show: boolean): void => {
      list.style.display = show ? "block" : "none";
      btn.setAttribute("aria-expanded", String(show));
    };
    const item = (label: string, cls: string, act: () => void): HTMLButtonElement => {
      const b = doc.createElement("button");
      b.type = "button";
      b.className = cls;
      b.textContent = label;
      b.addEventListener("click", () => {
        act();
        setOpen(false);
      });
      return b;
    };
    const rebuild = (): void => {
      const open = new Set([...api.panels.map((p) => p.id), ...drawers.flatMap((d) => d.ids)]);
      const listed = [...panels, ...[...open].filter((id) => !byId.has(id)).map((id) => defOf(id)).filter((d): d is PanelDef => !!d)];
      // A drawer is named by its title too when its edge holds more than one.
      const placementLabel = (p: PanelLocation | null): string => {
        if (!p || p.kind === "grid") return "";
        if (p.kind !== "drawer") return ` · ${p.kind}`;
        const title = drawersOn(p.edge).length > 1 ? ` (${drawerById(p.drawer)?.title})` : "";
        return ` · ${p.edge} drawer${title}`;
      };
      list.replaceChildren(
        ...listed.map((def) => {
          const at = where(def.id);
          const row = doc.createElement("div");
          row.className = "dock-panels-row";
          row.style.display = "flex";
          row.append(item(`${at ? "✓" : "  "} ${def.title}${placementLabel(at)}`, "dock-panels-item", () => toggle(def.id)));
          if (canPopOut(def.id)) {
            const out = at?.kind === "popout";
            const b = item(out ? "Dock" : "⧉", "dock-panels-popout", () => (out ? place(def.id, { kind: "grid" }) : void popOut(def.id)));
            b.title = out ? "Dock" : "Pop out";
            row.append(b);
          }
          return row;
        }),
        item("  Reset layout", "dock-panels-item dock-panels-reset", reset),
      );
    };
    btn.addEventListener("click", () => {
      const show = list.style.display === "none";
      if (show) rebuild();
      setOpen(show);
    });
    const close = (e: Event): void => {
      if (e instanceof KeyboardEvent ? e.key === "Escape" : !host.contains(e.target as Node)) setOpen(false);
    };
    doc.addEventListener("click", close);
    doc.addEventListener("keydown", close);
    host.append(btn, list);
    const remove = (): void => {
      doc.removeEventListener("click", close);
      doc.removeEventListener("keydown", close);
      btn.remove();
      list.remove();
    };
    cleanups.push(remove);
    return remove;
  };

  return {
    api,
    show,
    place,
    popOut,
    where,
    toggle,
    toggleDrawer(edge, open) {
      const on = drawersOn(edge);
      const d = on.find((x) => x.open) ?? on[0];
      if (!d) return false;
      d.setOpen(open ?? !d.open);
      return d.open;
    },
    openDrawer(id, open) {
      const d = drawerById(id);
      if (!d) return false;
      d.setOpen(open ?? !d.open);
      return d.open;
    },
    drawers(edge) {
      return (edge ? drawersOn(edge) : DRAWER_EDGES.flatMap(drawersOn)).map(info);
    },
    dropTarget(el, id) {
      const off = acceptDrops(el, id);
      cleanups.push(off);
      return off;
    },
    reset,
    applyTheme,
    panelsMenu,
    dispose() {
      if (disposed) return;
      // dockview reports layout changes a microtask late, so save now or lose the last change.
      save();
      disposed = true;
      for (const d of [...popoutDocs]) documentClosed(d);
      for (const c of cleanups.splice(0)) c();
      for (const d of [...drawers]) {
        for (const id of d.ids) {
          const el = d.remove(id);
          if (el) release?.(id, el);
        }
        d.dispose(true);
      }
      component.dispose();
    },
  };
}

const CLOSE_ICON =
  "M2.1 27.3L0 25.2L11.55 13.65L0 2.1L2.1 0L13.65 11.55L25.2 0L27.3 2.1L15.75 13.65L27.3 25.2L25.2 27.3L13.65 15.75L2.1 27.3Z";

/**
 * dockview's default tab, with a close icon that isn't a control. dockview's own gives the icon
 * `role="button"`, which nests a control in the tab (#254). The class names are dockview's, so its
 * stylesheet styles this tab the same way.
 */
function plainTab(doc: Document): ITabRenderer {
  const element = doc.createElement("div");
  element.className = "dv-default-tab";
  const content = doc.createElement("div");
  content.className = "dv-default-tab-content";
  const action = doc.createElement("div");
  action.className = "dv-default-tab-action";
  const svg = doc.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("width", "11");
  svg.setAttribute("height", "11");
  svg.setAttribute("viewBox", "0 0 28 28");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("focusable", "false");
  svg.classList.add("dv-svg");
  const path = doc.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", CLOSE_ICON);
  svg.appendChild(path);
  action.appendChild(svg);
  element.append(content, action);
  const offs: (() => void)[] = [];
  return {
    element,
    init(params: GroupPanelPartInitParameters) {
      content.textContent = params.title ?? "";
      const sub = params.api.onDidTitleChange((e) => (content.textContent = e.title ?? ""));
      offs.push(() => sub.dispose());
      // dockview starts a tab drag on pointerdown; this keeps a click on the icon a click.
      const down = (e: Event) => e.preventDefault();
      const click = (e: Event) => {
        if (e.defaultPrevented) return;
        e.preventDefault();
        params.api.close();
      };
      action.addEventListener("pointerdown", down);
      action.addEventListener("click", click);
      offs.push(() => action.removeEventListener("pointerdown", down), () => action.removeEventListener("click", click));
    },
    dispose() {
      for (const off of offs.splice(0)) off();
    },
  };
}
