# @panyam/tsappkit

The browser half of [goapplib](https://github.com/panyam/goapplib), a Go framework for server-rendered pages. It has a component lifecycle and event bus, island pages that mount client code into a page Go rendered, presenter ports, and wasmhost, which runs an app's Go handlers as wasm in a Web Worker. It doesn't depend on a UI framework; [@panyam/tsappkit-solid](https://www.npmjs.com/package/@panyam/tsappkit-solid) adds Solid islands.

The guides are at https://panyam.github.io/goapplib/. This page lists what's in the package and links to the guide for each part.

```bash
npm install @panyam/tsappkit
```

goapplib and the packages share one version, so goapplib `v0.8.43` goes with `@panyam/tsappkit@0.8.43`.

## `@panyam/tsappkit`

### Island pages

A Go page writes a spec saying which islands go where and when each loads (`eager`, `idle`, `visible` or `media:<query>`). An `IslandPage` reads it and mounts each island from a registry:

```ts
import { IslandPage, lazy } from "@panyam/tsappkit";

class HomePage extends IslandPage<Ctx> {
  protected registry() {
    return {
      player: lazy(() => import("./islands/player")), // default export is the factory
      chat: (el, island, ctx, bus) => new ChatIsland(el, ctx, bus),
    };
  }
  protected makeContext(): Ctx {
    return { api: new ApiClient() };
  }
}

IslandPage.loadAfterPageLoaded("homePage", HomePage, "HomePage");
```

Also here: `readSpec`, `mountIslands`, `scheduleMount` and `IslandOverlay` (add `?islands` to a page's URL to see each slot labelled). See [Islands](https://panyam.github.io/goapplib/guide/islands/).

### Presenter ports

A `Port<V>` lets one presenter drive several views, such as two islands showing the same state. `each` sends a command to every attached view, and the function given to the constructor replays the current state to each view as it attaches, so an island that mounts late catches up:

```ts
import { Port } from "@panyam/tsappkit";

class EditorPresenter {
  private color = "red";
  readonly tools = new Port<ToolsView>((v) => v.setColor(this.color));

  pick(c: string) {
    this.color = c;
    this.tools.each((v) => v.setColor(c));
  }
}
```

See [One presenter, several islands](https://panyam.github.io/goapplib/guide/islands/#one-presenter-several-islands).

### Components and events

- **`LifecycleController`** starts a tree of components in phases: `performLocalInit` (which returns child components) breadth-first, then `setupDependencies`, then `activate` level by level. Each phase finishes for every component before the next one starts, so the order of the constructor calls doesn't matter.
- **`BaseComponent`** is a base class for components that use the `EventBus`.
- **`EventBus`** delivers events to subscribers, and an error in one subscriber doesn't stop the rest.
- **`BasePage`** is a page built from components. `IslandPage` extends it.

```ts
import { BasePage, type LCMComponent } from "@panyam/tsappkit";

class MyPage extends BasePage {
  protected initializeSpecificComponents(): LCMComponent[] {
    return [];
  }
  protected bindSpecificEvents(): void {}
}

BasePage.loadAfterPageLoaded("myPage", MyPage, "MyPage");
```

See [Components and the page lifecycle](https://panyam.github.io/goapplib/guide/components/).

### Guided tours

A `Tour` walks a reader through an app while they do each step. It dims the page, leaves a hole over each step's targets so input still reaches them, and moves to the next step when the app reports the step's event, not when a click lands on a selector:

```ts
import { Tour } from "@panyam/tsappkit";

interface AppEvents { checksRun: void; findingSelected: { id: string } }
const tour = new Tour<AppEvents>([
  { id: "run", text: "Run the checks.", target: () => runButton, advanceOn: { event: "checksRun" } },
  { id: "pick", text: "Click F2.", target: () => document.querySelectorAll("#findings li"),
    advanceOn: { event: "findingSelected", where: (d) => d.id === "F2" }, offPath: { event: "findingSelected" } },
]);
tour.attach(bus);
tour.start();
```

For a browser driver, `scripted: true` hides Next and "Show me" and holds each step until `start(at)` moves it. `@panyam/tsappkit/tour.iife.js` loads Tour into a page with one script and sets `window.tsappkit.Tour`.

See [Guided tours](https://panyam.github.io/goapplib/guide/tour/).

### Blobs

`fetchBlob(ref, {base, token})` fetches a blob that goapplib's `storage/blobs` serves by hash, at `${base}/${ref.hash}`, with the token as `?t=`. It checks the bytes' size and SHA-256 against the ref and returns an `ArrayBuffer`, and throws `BlobFetchError` (`kind` "hash", "size" or "status") when they don't match. `ref` is any object with `hash` and an optional `size`, so a `BlobRef` generated from goapplib's `blobs.proto` fits as is. `opts.fetch` replaces `fetch`, for a worker.

```ts
import { fetchBlob } from "@panyam/tsappkit";

// part is a BlobRef, and token came from the same RPC (storage/blobs MintToken).
const bytes = await fetchBlob(part, { base: "/parts", token });
```

### UI pieces

`Modal`, `ToastManager`, `ThemeManager` (light, dark or the system's), `SplashScreen`, `MobileBottomDrawer`, `TemplateLoader`, and `KeyboardShortcutManager` for a page's keys and a `?` list of them (`listenTo(doc)` adds a popout window's document), with `shouldIgnoreShortcut` and the other `DOMUtils` helpers.

`MobileBottomDrawer` is deprecated. A bottom drawer from `@panyam/tsappkit-dock` covers it, with swipe to close, tabs, and a size as a share of the screen. The [dock guide's phone section](https://panyam.github.io/goapplib/guide/dock/#phone-pages) shows the setup. It stays here until lilbattle moves off it.

## `@panyam/tsappkit/wasmhost`

The page side of wasmhost. The Go side builds an app's own HTTP or Connect handler to wasm with `goapplib/wasmhost`, and the page talks to it through a fetch that never reaches the network:

```ts
import { mountFiles, startWorker, workerFetch } from "@panyam/tsappkit/wasmhost";

const worker = await startWorker({ worker: "worker.js", wasm: "app.wasm", exec: "wasm_exec.js", ns: "files" });
await mountFiles(worker, "docs", { "hello.txt": new TextEncoder().encode("hello") });
// Any client that takes a fetch works, Connect's included. Only the path and query reach the handler.
const res = await workerFetch(worker)(location.origin + "/read?path=docs/hello.txt");
```

The worker script ships prebuilt as `@panyam/tsappkit/wasmhost/worker.js`. Serve it beside your bundle, from the same version as the rest of the package. A page that starts more than one worker can compile the wasm once with `compileWasm("app.wasm")` and pass that promise as `wasm` to each. `addFiles`, `filesFromDrop` and `filesFromFileList` fill the mounts, and `workerMemory` and `workerStats` report the worker's memory and its Go heap. See [Go handlers in a Web Worker](https://panyam.github.io/goapplib/guide/wasmhost/).

For state that survives a reload, a job with a big memory peak (`oneShotFetch`), or long jobs on a worker of their own that can be aborted, or replaced when it grows (`startLane`), see [State, heavy jobs and long requests](https://panyam.github.io/goapplib/guide/wasmhost-state/).

## `@panyam/tsappkit/docs`

Pieces for documentation sites built with s3gen: `initCodeBlocks` and `CodeBlock` add a copy button to code blocks, `initPageSetup` and `highlightActiveSidebarLink` handle the sidebar, and `ActionCompiler` compiles and runs code typed into an Ace editor (`ace-builds` is an optional peer dependency, needed only for this). The SCSS is in `@panyam/tsappkit/styles/docs/`, and the package ships it compiled as `dist/docs/DocsPage.css`. Load the CSS with a `<link>` rather than a script import. See [tsappkit/docs](https://panyam.github.io/goapplib/reference/docs-kit/).

## License

Apache-2.0
