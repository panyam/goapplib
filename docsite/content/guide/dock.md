---
title: "Docks and drawers"
description: "An IDE-like page from @panyam/tsappkit-dock: panels in a dockview grid, floating, or in drawers on any edge, with a saved layout that picks up new panels."
---

`@panyam/tsappkit-dock` builds an IDE-like page on [dockview-core](https://dockview.dev). You list your panels and a default arrangement. Each panel then lives in the grid, in a floating group over it, or in a drawer on one of the four edges, and the reader moves it with the ⋯ menu on its group or its drawer tab. The layout is saved, drawers included, so a reload brings back what the reader arranged. Drawers come back closed.

The demo below is a dock whose panels are this site's own pages. Open one from the Pages panel, and a link inside it opens its page as another panel. Move any panel with its ⋯ menu, type into Notes in the bottom drawer, and click the Solid counter, then move them around and see that both keep their state. Reload and the layout comes back, open pages included. Panels ▾ lists every panel and where it is, and Reset layout puts everything back.

The ⋯ menu has three rows. The first holds Dock, Float, Pop out and Close as icons. The second picks an edge, and the third holds a new drawer on that edge and each drawer already there, by name. It opens on the edge picked last, else the panel's own, else the first edge with drawers. Each button's `aria-label` and tooltip name its action. The menu's default styles for `.dock-menu`, `.dock-menu-row` and `.dock-menu-item` have no specificity, so an app's own rules win.

{{ demo "dock" 640 }}

## Panels, hostFor and release

A panel's content lives outside dockview. `hostFor(id)` returns the element a panel shows, and the dock calls it each time the panel arrives somewhere: in the grid, in a float, or in a drawer. `release(id, el)` hands the element back when the panel leaves. Return the same element from `hostFor` every time, and whatever it holds survives a close, a reopen and every move.

```ts
import { createDock } from "@panyam/tsappkit-dock";

const hosts = new Map<string, HTMLElement>();
const dock = createDock({
  container: document.getElementById("dock")!,
  panels: [
    { id: "files", title: "Files" },
    { id: "diff", title: "Diff" },
    { id: "log", title: "Log", defaultPlacement: { kind: "drawer", edge: "bottom" } },
  ],
  defaultLayout: [
    { id: "diff" },
    { id: "files", position: { direction: "left", referencePanel: "diff" } },
  ],
  hostFor: (id) => hosts.get(id) ?? buildPanel(id),
  storage: localStorage,
  key: "myapp-dock",
});
dock.panelsMenu(document.getElementById("toolbar")!);
```

`log` starts in the bottom drawer, and Reset layout puts it back there. A panel the registry gains in a later release opens on the reader's next load, and a panel the reader closed stays closed, since the saved layout records the registry it was saved with.

A move between the grid and a drawer calls `release` and then `hostFor`. A move between the grid and a float stays inside dockview, which keeps the element, so it calls neither.

## Moving panels from code

```ts
dock.place("log", { kind: "grid" });
dock.place("files", { kind: "drawer", edge: "left" });
dock.place("diff", { kind: "float" });
dock.where("files");          // { kind: "drawer", edge: "left", drawer: "left" }
dock.show("log");             // brings it to the front, opening its drawer if it's in one
dock.toggleDrawer("bottom");
```

Drawers lie over the dock with a scrim behind them. A drawer slides in from its edge as it opens and back out as it closes, and its scrim fades. `drawers: { right: { animate: false } }` turns that off for an edge, and a reader who asks for reduced motion never sees it. A closing drawer stays in the page until it has slid out, so check its root's `data-open` to see whether it's open. Give the drawer host `overflow: hidden` when something sits beside it, such as a rail of buttons, or a sliding drawer passes over it. A drawer that holds several panels shows them as tabs. A focused tab opens its ⋯ menu on Shift+F10 or the context-menu key, with focus on the first item, and Escape closes the menu and gives focus back to the tab. Escape with no menu open, or a click on the scrim, closes the drawer, and a drag on its inner edge resizes it, clamped to `min` and to `maxFrac` of the dock on that axis. Drag the edge below `min` and the drawer slides toward its edge under the pointer. Let go past half of `min` and it closes, keeping the size it had before the drag. A finger flicked toward the edge closes it from anywhere, and a mouse never flicks, so a quick resize on a desktop doesn't close anything. A bottom drawer also drags from its tab strip. `drawers: { bottom: { size: 220, min: 120 } }` sets one edge's numbers, and a `size` up to 1 is a share of the dock, so `0.65` is 65 percent of its height.

A reload brings each drawer back with its panels, its tab and its size, but closed. A reader opens a drawer to visit it, and a drawer left open would put its scrim over the page on every later visit. `drawers: { right: { restoreOpen: true } }` reopens a drawer that was open when the page was saved.

## Several drawers on one edge

Say a page shows a Checks chip and a Review chip on its right rail. The reader moves Rules next to Checks, and Lexicon into a drawer of its own. Each chip should open its own group of tabs. An edge holds any number of drawers for this, and only one drawer per edge is open at a time. Each drawer has an id, and a drawer `Placement` names it:

```ts
const panels: PanelDef[] = [
  { id: "checks", title: "Checks", defaultPlacement: { kind: "drawer", edge: "right", drawer: "checks" } },
  { id: "review", title: "Review", defaultPlacement: { kind: "drawer", edge: "right", drawer: "review" } },
  // ...
];
dock.place("rules", { kind: "drawer", edge: "right", drawer: "checks" }); // a tab beside Checks
dock.place("lexicon", { kind: "drawer", edge: "right", drawer: "words" }); // makes the drawer "words"
dock.place("rules", { kind: "drawer", edge: "right" });                  // the edge's first drawer
```

A `place` into an id that no drawer has makes that drawer, and a drawer that loses its last panel is removed. A placement with no id goes into the edge's first drawer. When the edge has no drawer, the new one takes the edge's name as its id, so code written for one drawer per edge keeps working. A placement that names a drawer on a different edge returns false.

The dock draws the drawers, and the app draws the chips. `dock.drawers("right")` lists the right edge's drawers in order, each with its id, title, tabs and whether it's open. `drawersChanged` runs when a drawer is added or removed, and `drawerChanged` gets the drawer's id as its fourth argument. `dock.openDrawer(id)` opens a drawer and closes the others on its edge. `dock.dropTarget(chip, id)` lets the reader drag a drawer tab onto the chip. Each drawer's tab strip already takes a dropped tab, and so does the grid, where dockview shows its usual drop overlay. Mobile browsers start no drag from a touch, so a finger holds a drawer tab still for `LONG_PRESS_MS` (400 ms) to drag it. A ghost of the tab follows the finger, and a strip or a chip under it lights up with `dock-drop-over`. A finger drag reaches strips and chips only, not the grid. The ⋯ menu lists every other drawer by its first panel's title, and adds a new drawer on each edge.

{{ demo "dock-rail" 640 }}

The saved layout lists the drawers with their ids, in order. A layout saved before 0.8.4 kept one drawer per edge, and each of those loads as a drawer whose id is its edge.

## Phone pages

On a phone the main view gets the whole screen, and every other panel slides up in a sheet from the bottom. A dock does this with one panel in the grid and the rest in the bottom drawer. A bar of buttons below the dock replaces the drawer's tabs, so the drawer hides its tab strip. Tap Checks below, then Notes, then Notes again. Drag the sheet's handle down to close it, or flick it.

{{ demo "dock-phone" 820 }}

```ts
const dock = createDock({
  container: document.getElementById("dock")!,
  panels: [
    { id: "map", title: "Map" },
    { id: "units", title: "Units", defaultPlacement: { kind: "drawer", edge: "bottom" } },
    { id: "log", title: "Log", defaultPlacement: { kind: "drawer", edge: "bottom" } },
  ],
  defaultLayout: (api) => {
    api.addPanel({ id: "map", component: "map", title: "Map" });
    api.groups[0].header.hidden = true;     // no tab header over the map
  },
  hostFor,
  moveMenu: false,
  drawers: { bottom: { size: 0.65, min: 160, tabs: false } },
  drawerChanged: (edge, open, active) => highlightButton(open ? active : undefined),
});

// A button opens its panel, and a second tap on it closes the sheet.
onBarButton((id) => {
  if (sheetShows(id)) dock.toggleDrawer("bottom", false);
  else dock.show(id);
});
```

`drawerChanged` runs whenever a drawer opens, closes or changes tab, whatever made it change, so the bar's highlight follows a swipe and a tap on the scrim as well as the buttons. tsappkit's `MobileBottomDrawer` is deprecated in favour of this setup. It made one drawer per panel and left the app to close the others.

## Panels opened at runtime

The demo's page panels aren't in the registry, since there's one per page the reader opens. `resolve(id)` describes them:

```ts
resolve: (id) => id.startsWith("page:") ? { id, title: titleOf(id), position: { direction: "right", referencePanel: "pages" } } : undefined,
```

`dock.show("page:/guide/islands/")` opens one, it can be placed anywhere, and a saved layout brings it back as long as `resolve` still knows it. The Panels menu lists the open ones under the registry's.

## Popout windows

A reader with two monitors pops a panel out into its own browser window: **Pop out** in the panel's ⋯ menu, or the ⧉ beside it in the Panels menu. **Dock** in the same menus brings it back, and so does `dock.place(id, {kind: "grid"})`. `dock.popOut(id)` does it from code, from the grid, a float or a drawer, and resolves false if the browser blocks the window.

The panel's element moves into the window's document, so its state comes along: a Solid signal, typed text, a scroll position. The code still runs in the page, and anything it attached to the page's `document` doesn't hear events in the window. Four options handle that:

- `popoutUrl` is the page the window opens at, `/popout.html` by default. dockview needs a same-origin page that loads, and an empty one is enough. A goapplib server mounts `goapplib.PopoutPage()` there: `mux.Handle(goapplib.PopoutPagePath, goapplib.PopoutPage())`.
- `onDocument(doc, opened)` runs when a window's document opens and when it goes. Add key listeners there (tsappkit's `KeyboardShortcutManager` takes the document with `listenTo`, as [its section](../components/#keyboard-shortcuts) shows), and any `<style>` the app added after dockview copied the page's. For Solid panels, pass `solidPopoutEvents()` from `@panyam/tsappkit-solid`, which makes Solid's `onClick` and the rest work in the window.
- `restorePopouts` says what a reload does with saved windows. `dock`, the default, brings each panel back into the grid group it left and opens no window. `reopen` lets dockview open them again, which a popup blocker may refuse, since no click asked for them.
- `popouts: false` turns popouts off for the dock, and `PanelDef.popout: false` for one panel.

The dock applies its theme to every open window, and its ⋯ menu opens in the window the ⋯ is in. The Panels menu's ⧉ comes with a plain look (no border or background) through `:where()` rules, so an app's own `.dock-panels-popout` rules win. A canvas needs rebuilding when it comes back, as the next section shows.

```ts
import { solidPopoutEvents } from "@panyam/tsappkit-solid";

const solidEvents = solidPopoutEvents();
const stops = new Map<Document, () => void>();
const dock = createDock({
  // ...
  popoutUrl: "/popout.html",
  onDocument: (doc, opened) => {
    solidEvents(doc, opened);
    if (opened) stops.set(doc, keys.listenTo(doc));
    else { stops.get(doc)?.(); stops.delete(doc); }
  },
});
```

## Canvases and `moved`

A canvas keeps drawing when its panel moves between the grid, a float and a drawer, since its element stays in the page's document. A dockview popout window is a different document. A canvas that has been through one may not draw again once the window closes, and which canvases survive differs between Chromium and WebKit ([Dock experiments](../dock-lab/) has the details). `moved` tells the app when to rebuild:

```ts
createDock({
  ...,
  moved: (id, el, to, from, { documentChanged }) => {
    if (documentChanged) rebuildCanvases(el);   // a new <canvas>, or a new WebGL context
  },
});
```

`moved` runs after a panel ends up somewhere new, with its element already there. `to` and `from` are each a placement, `{kind: "popout"}`, or null for closed. It covers `place`, `show`, `toggle` and Reset layout, a tab the reader drags into a float, and popouts, made by the dock or through `dock.api`, and closed. It isn't called for the layout the dock starts with, and a move that passes through closed on its way, such as a drawer to a float, reports only where it ended up.

## Solid panels

Mount the Solid tree once into the element `hostFor` returns, and return that element every time. Solid's `render` appends, so rendering inside `hostFor` adds a second tree on each move. A closed panel's tree keeps running, since it's only detached. To tear it down, call `render`'s dispose function in `release` and build a fresh host next time. Solid listens for events on the document, so a click on a closed panel's element, which isn't in the document, does nothing.

[Dock experiments](../dock-lab/) tries pinned drawers, which the dock doesn't do, and says why. It also keeps what the first popout experiment found, before the dock did popouts itself.

## Gotchas

- **An iframe reloads when it moves into or out of a drawer.** The browser reloads an iframe whose element gets a new parent, and a drawer is a new parent. dockview keeps panel content in a layer of its own, so moving between groups or into a float doesn't reload it. The demo fetches each page and moves its article into the panel rather than using an iframe for that reason. The live demos inside a page panel are iframes, so they restart when their page moves into a drawer.
- **dockview-core 8.x ships no stylesheet.** Take `dockview/dist/styles/dockview.css` from the `dockview` package. 4.13 to 7.x have it at `dockview-core/dist/styles/dockview.css`.
- **The dock follows `<html data-theme>` by default.** tsappkit's `ThemeManager` and `BasePage.html` set it beside the `dark` class. A page that toggles only `<html class="dark">` passes a `theme` callback that reads the class. The dock reads the callback again whenever `<html class>` changes, so the page needs no observer of its own.
- **A panel reopened from the Panels menu goes to its `position`, then to its spec in the default layout.** A position counts only if its reference panel is in the grid. Without one, the panel tabs into the active group, or into a grid group when the active group is a float or a popout, and goes to the grid's edge when the grid is empty. Give a panel a `position` if it should come back to the same place. Dock from a drawer is different: it puts the panel on that drawer's edge, at the drawer's size.
- **Rebuild canvases when `documentChanged` is true.** A canvas that has been in a closed popout window may not draw again. See [Canvases and `moved`](#canvases-and-moved).
- **A tab's close icon is for the mouse.** dockview's own tab gives the icon `role="button"` inside the `role="tab"` element, and axe reports that as `nested-interactive`. The dock's tab draws the same icon with no role, so keyboard users close the focused tab with Delete or Backspace, which dockview 8 handles. A `tab` option replaces the tab for some or all panels, as dockview's `createTabComponent` does, and returning undefined keeps the dock's. dockview puts whatever it returns inside the `role="tab"` element, so a button there gets the same axe report.
- **The page's own scripts don't run in a fetched page panel.** The demo moves the article's HTML, so code blocks have no copy buttons and Mermaid diagrams show as text.
