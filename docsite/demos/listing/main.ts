// The listing demo: docsite/examples/listing running as wasm in a Web Worker, with a service worker
// passing it the frame's requests (_goalapp). On load it checks a page of results, a search that
// swaps only the results, and a delete, then leaves the app to the reader.
import { startApp } from "../_goalapp/goalapp";
import { failed, ready } from "../_lib/frame";

const $ = (id: string) => document.getElementById(id)!;

function step(text: string, ok = true) {
  const li = document.createElement("li");
  li.textContent = (ok ? "" : "Failed: ") + text;
  $("steps").append(li);
  if (!ok) throw new Error(text);
}

const count = (doc: Document) => doc.getElementById("project-count")?.textContent?.trim() ?? "";
const items = (doc: Document) => doc.querySelectorAll("#entity-grid [data-delete-url]").length;

async function run() {
  const t0 = performance.now();
  const app = await startApp("listing", $("app") as HTMLIFrameElement);
  let doc = await app.open("projects/");
  step(
    `Started the app's Go handlers in a worker and loaded the listing in ${Math.round(performance.now() - t0)} ms: ${count(doc)}, ${items(doc)} on this page.`,
    count(doc) === "30 projects" && items(doc) === 20,
  );

  if (!automated()) return ready();

  // A search answers with only the results (WithFragmentTemplate), which htmx swaps into the grid.
  const win = app.frame.contentWindow as Window & { htmx?: unknown; marker?: boolean };
  await until(() => !!win.htmx, "htmx loaded in the app");
  win.marker = true;
  const swapped = new Promise((ok) => doc.body.addEventListener("htmx:afterSwap", ok, { once: true }));
  const input = doc.getElementById("search-entities") as HTMLInputElement;
  input.value = "at";
  input.dispatchEvent(new Event("search", { bubbles: true }));
  await swapped;
  step(`Searched for "at": htmx swapped in ${count(doc)}, and the page didn't reload.`, count(doc) === "5 projects" && items(doc) === 5 && win.marker === true);

  // A card's ⋯ menu has Delete, which asks first, then sends DELETE and reloads.
  (win as unknown as { confirm: () => boolean }).confirm = () => true;
  const reloaded = app.nextLoad();
  (doc.querySelector("#entity-grid .entity-actions-btn") as HTMLButtonElement).click();
  (doc.getElementById("entity-menu-delete") as HTMLButtonElement).click();
  doc = await reloaded;
  step(`Deleted a project: the reloaded listing says ${count(doc)}.`, count(doc) === "29 projects");
  ready();
}

const automated = () => navigator.webdriver;

async function until(cond: () => boolean, what: string, ms = 10_000) {
  const end = performance.now() + ms;
  while (!cond()) {
    if (performance.now() > end) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 50));
  }
}

run().catch(failed);
