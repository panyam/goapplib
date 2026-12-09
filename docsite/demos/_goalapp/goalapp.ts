// The demo page's half of a live example app (#147). It starts the app's Go handlers as wasm in a Web
// Worker, registers sw.ts, and answers the requests the service worker passes on for its app, with
// workerFetch. Then it opens the app in a frame under app/<id>/, where the app's links, forms and
// htmx requests reach the worker as if it were a server.
import { startWorker, workerFetch } from "../../../tsappkit/src/wasmhost";
import { assets } from "../_lib/frame";
import type { AppReply, AppRequest } from "./protocol";

export interface GoalApp {
  frame: HTMLIFrameElement;
  /** Opens path, relative to the app's root, in the frame, and resolves once it has loaded. */
  open(path: string): Promise<Document>;
  /** Resolves on the frame's next load, such as after a link or a reload. */
  nextLoad(): Promise<Document>;
}

export async function startApp(ns: string, frame: HTMLIFrameElement): Promise<GoalApp> {
  // The id keeps this page's app apart from the same demo in another tab. The worker reads it from its
  // own URL to set the app's PathPrefix.
  const id = crypto.randomUUID().slice(0, 8);
  const worker = await startWorker({ ...assets, worker: `${assets.worker}&app=${id}`, ns });
  const fetchApp = workerFetch(worker);

  navigator.serviceWorker.addEventListener("message", async (e: MessageEvent<AppRequest>) => {
    if (e.data?.kind !== "goalapp-fetch" || e.data.app !== id) return;
    const port = e.ports[0];
    const { url, method, headers, body } = e.data;
    try {
      const res = await fetchApp(url, { method, headers, body });
      const buf = res.status === 204 || res.status === 304 ? null : await res.arrayBuffer();
      const reply: AppReply = { status: res.status, statusText: res.statusText, headers: [...res.headers], body: buf };
      port.postMessage(reply, buf ? [buf] : []);
    } catch (err) {
      const reply: AppReply = { status: 502, statusText: "Bad Gateway", headers: [], body: new TextEncoder().encode(String(err)).buffer as ArrayBuffer };
      port.postMessage(reply);
    }
  });
  navigator.serviceWorker.startMessages();
  await navigator.serviceWorker.register("sw.js", { scope: "./" });
  await navigator.serviceWorker.ready;

  const nextLoad = () =>
    new Promise<Document>((ok) => frame.addEventListener("load", () => ok(frame.contentDocument!), { once: true }));
  return {
    frame,
    nextLoad,
    open(path) {
      const loaded = nextLoad();
      frame.src = `app/${id}/${path.replace(/^\//, "")}`;
      return loaded;
    },
  };
}
