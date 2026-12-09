// The games demo: docsite/examples/games running as wasm in a Web Worker, with a service worker
// passing it the frame's requests (_goalapp). On load it checks a page of games, the pager's plain
// link to the next page, a delete from a game's page, and logging in to create a game, then leaves
// the app to the reader.
import { startApp } from "../_goalapp/goalapp";
import { failed, ready } from "../_lib/frame";

const $ = (id: string) => document.getElementById(id)!;

function step(text: string, ok = true) {
  const li = document.createElement("li");
  li.textContent = (ok ? "" : "Failed: ") + text;
  $("steps").append(li);
  if (!ok) throw new Error(text);
}

const summary = (doc: Document) => doc.querySelector("main p")?.textContent?.trim() ?? "";
// The page's path inside the app, after app/<id>/.
const where = (doc: Document) => new URL(doc.URL).pathname.replace(/^.*\/app\/[^/]+\//, "");
const listed = (doc: Document) => doc.querySelectorAll("main li a").length;

async function run() {
  const t0 = performance.now();
  const app = await startApp("games", $("app") as HTMLIFrameElement);
  let doc = await app.open("games/");
  step(
    `Started the app's Go handlers in a worker and loaded the list in ${Math.round(performance.now() - t0)} ms: ${listed(doc)} games, "${summary(doc)}"`,
    listed(doc) === 20 && summary(doc).startsWith("Page 0, 25 games."),
  );

  if (!navigator.webdriver) return ready();

  // The pager is a plain link, so the frame navigates, and the service worker answers it.
  let loaded = app.nextLoad();
  (doc.querySelector("main p a") as HTMLAnchorElement).click();
  doc = await loaded;
  step(`Followed the Next link to ${new URL(doc.URL).search}: ${listed(doc)} games.`, listed(doc) === 5);

  // A game's page has a Delete button: htmx sends DELETE, follows the 303 back to the list, and swaps
  // the list into the page.
  loaded = app.nextLoad();
  (doc.querySelector("main li a") as HTMLAnchorElement).click();
  doc = await loaded;
  const name = doc.querySelector("main h1")?.textContent;
  const win = app.frame.contentWindow as Window & { htmx?: unknown };
  await until(() => !!win.htmx, "htmx loaded in the app");
  const swapped = new Promise((ok) => doc.body.addEventListener("htmx:afterSettle", ok, { once: true }));
  (doc.querySelector("main button[hx-delete]") as HTMLButtonElement).click();
  await swapped;
  step(`Deleted ${name} from its page: the list came back saying "${summary(doc)}"`, summary(doc).startsWith("Page 0, 24 games."));

  // New game needs a login. The worker keeps the cookie the login sets (wasm/jar.go), since the
  // service worker can't, so the redirect back to the form finds the app logged in.
  doc = await app.open("games/new");
  step(`Opened New game logged out: it sent the frame to ${where(doc)}`, where(doc) === "login");
  doc = await submit(doc, { username: "ada" });
  step(`Logged in as ada: back on ${where(doc)}, saying "${summary(doc)}"`, where(doc) === "games/new" && summary(doc) === "Signed in as ada.");
  doc = await submit(doc, { name: "Tafl" });
  const created = doc.querySelector("main h1")?.textContent;
  step(`Created a game called Tafl: the frame is on ${where(doc)}, titled ${created}`, created === "Tafl");
  ready();

  async function submit(form: Document, fields: Record<string, string>) {
    for (const [k, v] of Object.entries(fields)) (form.querySelector(`main [name="${k}"]`) as HTMLInputElement).value = v;
    const loaded = app.nextLoad();
    (form.querySelector("main form") as HTMLFormElement).requestSubmit();
    return loaded;
  }
}

async function until(cond: () => boolean, what: string, ms = 10_000) {
  const end = performance.now() + ms;
  while (!cond()) {
    if (performance.now() > end) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 50));
  }
}

run().catch(failed);
