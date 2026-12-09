// The service worker behind a live example app (#147). The app's page, its links, its forms and its
// htmx requests all ask for URLs under the demo's app/<id>/ directory. This worker hands each one to
// the demo page with that id, which runs the app's Go handlers as wasm in a Web Worker
// (goalapp.ts). A service worker can't start a Web Worker itself, and an idle one is stopped, which
// would lose the app's state. Each demo page picks its own id, so two tabs showing the same demo
// each keep their own app.
//
// Two other requests are answered from the demo's directory, so the app works offline: goapplib's
// BasePage loads htmx from unpkg, and its Tailwind stylesheet from /static/css/tailwind.css.
import type { AppReply, AppRequest } from "./protocol";

declare const self: ServiceWorkerGlobalScope;

const scope = new URL(self.registration.scope).pathname;
const apps = `${scope}app/`;

self.addEventListener("install", () => void self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("fetch", (e) => {
  const u = new URL(e.request.url);
  if (u.origin === "https://unpkg.com" && u.pathname.startsWith("/htmx.org@")) return e.respondWith(fetch(`${scope}htmx.min.js`));
  if (u.origin !== location.origin || !u.pathname.startsWith(apps)) return;
  const [app, ...rest] = u.pathname.slice(apps.length).split("/");
  if (rest.join("/") === "static/css/tailwind.css") return e.respondWith(fetch(`${scope}tailwind.css`));
  e.respondWith(relay(app, e.request));
});

async function relay(app: string, req: Request): Promise<Response> {
  // Every demo page in scope gets asked; only the one running this app answers.
  const pages = (await self.clients.matchAll({ type: "window", includeUncontrolled: true })).filter((c) => {
    const p = new URL(c.url).pathname;
    return p.startsWith(scope) && !p.startsWith(apps);
  });
  const body = req.method === "GET" || req.method === "HEAD" ? null : await req.arrayBuffer();
  const answers = pages.map((page) => {
    const { port1, port2 } = new MessageChannel();
    const ask: AppRequest = { kind: "goalapp-fetch", app, url: req.url, method: req.method, headers: [...req.headers], body };
    page.postMessage(ask, [port2]);
    return new Promise<AppReply>((ok) => (port1.onmessage = (m) => ok(m.data)));
  });
  const timeout = new Promise<null>((ok) => setTimeout(() => ok(null), 15_000));
  const r = await Promise.race([...answers, timeout]);
  if (!r) return new Response("The demo page that runs this app isn't open any more. Reload it.", { status: 503 });
  return new Response(r.body, { status: r.status, statusText: r.statusText, headers: r.headers });
}
