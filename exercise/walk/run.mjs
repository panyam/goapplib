// Drives tsappkit-walk's example (issue 362) in headless Chromium. It runs the example's steps in
// check mode and in record mode, then breaks one step at a time and checks the failure names the
// step and the cause: a click outside the spotlight, an event that never comes, an event with the
// wrong payload, a page with no event source.
//
// Checks still waiting on a ticket are listed in `pending`: their failure is reported but doesn't
// fail the run, and their passing does (XPASS), as in the other exercises. `make exercise-walk`
// builds tsappkit and tsappkit-walk first.
import { existsSync, readFileSync, rmSync } from "node:fs";
import { fileURLToPath, pathToFileURL } from "node:url";
import { testPace, walk, WalkError } from "../../tsappkit-walk/dist/index.js";
import { steps } from "../../tsappkit-walk/example/steps.mjs";

const pending = {};

const netlistPath = fileURLToPath(new URL("../../tsappkit-walk/example/netlist.txt", import.meta.url));

const here = (p) => fileURLToPath(new URL(p, import.meta.url));
const url = pathToFileURL(here("../../tsappkit-walk/example/index.html")).href;
const out = here("./dist/");
rmSync(out, { recursive: true, force: true });

// CI sets CHROME_PATH to the runner's Chrome (panyam/ci-actions setup-browser). Locally it's unset,
// so Playwright's own Chromium runs.
const base = { url, launch: { headless: true, executablePath: process.env.CHROME_PATH || undefined }, log: () => {} };
const results = [];
const check = (name, ok, detail) => results.push({ name, ok, detail });
const ids = (r) => r.steps.map((s) => s.id).join(",");
const replace = (id, patch) => steps.map((s) => (s.id === id ? { ...s, ...patch } : s));
// The step a walk fails on and why, or "passed".
const failure = (p) =>
  p.then(
    () => ({ step: null, message: "passed" }),
    (e) => ({ step: e instanceof WalkError ? e.step : null, message: e.message, screenshot: e.screenshot }),
  );

// A navigation drops the overlay, so the walk shows the step again on the new page.
const reload = {
  id: "reload",
  text: "After a reload, the caption comes back.",
  run: async (b) => {
    await b.page.reload();
    await b.until(() => b.page.evaluate(() => document.querySelector(".tsappkit-tour")?.dataset.tourStep === "reload"), "the caption after the reload", 5000);
  },
};

const checked = await walk([...steps, reload], { ...base, mode: "check", out: out + "check" });
check("check-mode-passes", ids(checked) === "intro,load,run,pick,details,clear,reload", `steps: ${ids(checked)}`);

// Clear needs the findings an earlier step makes, so the runs that start at step 5 stop before it.
const upToDetails = steps.filter((s) => s.id !== "clear");
const from = await walk(upToDetails, { ...base, mode: "check", from: 5, out: out + "from" });
check("from-starts-there", ids(from) === "details", `steps: ${ids(from)}`);

// until stops before the step it names, so a person can take that step by hand (#371).
const untilPick = await walk(steps, { ...base, mode: "check", until: "pick", out: out + "until" });
const fromUntil = await walk(steps, { ...base, mode: "check", from: 2, until: 4, out: out + "fromuntil" });
check("until-stops-before", ids(untilPick) === "intro,load,run" && ids(fromUntil) === "load,run", `until pick: ${ids(untilPick)}; from 2 until 4: ${ids(fromUntil)}`);

// handOver leaves the browser open when a live walk stops, with a caption that blocks nothing, and
// returns once the person closes the page (#371). Here the exercise reads the caption and closes it.
let handPage;
let handCaption = "";
let closedAt = 0;
const handSteps = replace("intro", { before: (b) => void (handPage = b.page) });
const handLog = (line) => {
  if (!line.includes("The page is yours")) return;
  setTimeout(async () => {
    handCaption = await handPage.evaluate(() => {
      const t = document.querySelector(".tsappkit-tour");
      return `${document.querySelector(".tsappkit-tour-text")?.textContent} [block ${t?.dataset.tourBlock}]`;
    });
    closedAt = Date.now();
    await handPage.close();
  }, 300);
};
const handed = await walk(handSteps, { ...base, mode: "live", pace: testPace, ask: async () => "", until: "pick", handOver: true, log: handLog, out: out + "handover" });
const returnedAt = Date.now();
check("hand-over", ids(handed) === "intro,load,run" && handCaption.startsWith("The walk stopped before step 4: Click F2") && handCaption.endsWith("[block false]") && closedAt > 0 && returnedAt >= closedAt,
  `steps: ${ids(handed)}; caption: ${handCaption}; returned ${closedAt ? returnedAt - closedAt : "?"} ms after the close`);

// setup runs before the first page opens, so an app's own init script reaches that page too (#371).
let fromSetup = null;
const setupStep = { id: "setup", text: "", before: async (b) => (fromSetup = await b.page.evaluate(() => window.__fromSetup ?? null)) };
await walk([setupStep], { ...base, mode: "check", setup: (context) => context.addInitScript(() => (window.__fromSetup = "first page")), out: out + "setup" });
check("setup-before-first-page", fromSetup === "first page", `the first page saw ${JSON.stringify(fromSetup)}`);

// A step for the presenter's own machine runs on a file: URL and is skipped when the run says it's remote.
const localStep = { id: "local", text: "Open the netlist in your editor.", localOnly: true };
const here5 = (local) => walk([...upToDetails, localStep], { ...base, mode: "check", from: 5, local, out: out + "local" });
const [onLocal, onRemote] = [await here5(undefined), await here5(false)];
const shown = (r) => r.steps.map((s) => (s.skipped ? `${s.id} skipped` : s.id)).join(",");
check("local-only-steps", shown(onLocal) === "details,local" && shown(onRemote) === "details,local skipped", `local: ${shown(onLocal)}; remote: ${shown(onRemote)}`);

// Record mode at test pace and without video, which CI's Chrome can't make. The last step's before
// hook looks at the page while the walk is still on it.
let seen = {};
const looked = replace("details", {
  before: async (b) => {
    seen = await b.page.evaluate(() => ({
      pointer: !!document.querySelector(".tsappkit-walk-pointer"),
      buttons: ["next", "showme", "close"].filter((c) => document.querySelector(`.tsappkit-tour-${c}`)),
    }));
  },
});
const recorded = await walk(looked, { ...base, mode: "record", pace: testPace, video: false, title: "Design checks", out: out + "record" });
const guide = recorded.guide && existsSync(recorded.guide) ? readFileSync(recorded.guide, "utf8") : "";
const pictures = [...guide.matchAll(/!\[[^\]]*\]\(([^)]+)\)/g)].map((m) => m[1]);
const onDisk = pictures.filter((p) => existsSync(out + "record/" + decodeURI(p))).length;
const clickShots = [...guide.matchAll(/!\[Where to click\]/g)].length;
check("record-writes-guide", guide.startsWith("# Design checks") && pictures.length === 9 && clickShots === 3 && onDisk === 9,
  `${pictures.length} picture(s) in guide.md, ${clickShots} of them click shots, ${onDisk} on disk`);
check("record-draws-pointer", seen.pointer === true, `pointer on the page: ${seen.pointer}`);
check("scripted-panel", seen.buttons?.join() === "close", `panel buttons: ${seen.buttons?.join(", ")}`);

// The run step spotlights the details pane and clicks Run checks outside it. b.click opens a hole
// where it clicks, so the click reaches the page. A raw page.click doesn't, and still fails.
const outside = await walk(replace("run", { target: "#details" }), { ...base, mode: "check", out: out + "outside" });
check("driver-click-outside-spotlight", ids(outside) === "intro,load,run,pick,details,clear", `steps: ${ids(outside)}`);
const blocked = await failure(walk(replace("run", { target: "#details", click: undefined, run: (b) => b.page.click("#run", { timeout: 1500 }) }), { ...base, mode: "check", out: out + "blocked" }));
check("raw-click-outside-spotlight-fails", blocked.step === "run" && blocked.message.includes("Timeout 1500ms"), blocked.message.split("\n")[0]);

// block: false lets the same raw click through, on one step or as the walk's default.
const unblocked = await walk(replace("run", { target: "#details", click: undefined, block: false, run: (b) => b.page.click("#run", { timeout: 1500 }) }), { ...base, mode: "check", out: out + "unblocked" });
check("block-false-lets-raw-click-through", ids(unblocked) === "intro,load,run,pick,details,clear", `steps: ${ids(unblocked)}`);

// A click at a point reaches the page as b.click does, for a canvas with no element to name (#371).
// The run step spotlights the details pane and clicks the middle of Run checks by its coordinates.
const atPoint = (b) => b.page.locator("#run").boundingBox().then((r) => b.clickAt(r.x + r.width / 2, r.y + r.height / 2));
const pointed = await failure(walk(replace("run", { target: "#details", click: undefined, run: atPoint }), { ...base, mode: "check", out: out + "point" }));
check("click-at-a-point", pointed.message === "passed", pointed.message.split("\n")[0]);
const pointShot = await walk(replace("run", { target: "#details", click: undefined, run: atPoint }), { ...base, mode: "record", pace: testPace, video: false, out: out + "pointshot" }).catch((e) => ({ steps: [], error: e.message }));
const runShots = pointShot.steps.find((s) => s.id === "run")?.clicks?.length ?? 0;
check("click-at-a-point-shot", runShots === 1, pointShot.error ?? `click shots on the run step: ${runShots}`);

// A target written as a locator: Node finds Clear by its role and name, and the tour cuts one hole for it.
const holes = (b) => b.page.evaluate(() => document.querySelector(".tsappkit-tour")?.dataset.tourHoles);
const located = await walk(replace("clear", {
  target: (page) => page.getByRole("button", { name: "Clear" }),
  run: async (b) => {
    await b.until(async () => (await holes(b)) === "1", "one hole round Clear", 3000);
    await b.click(b.page.getByRole("button", { name: "Clear" }));
  },
}), { ...base, mode: "check", out: out + "located" });
check("located-target", ids(located) === "intro,load,run,pick,details,clear", `steps: ${ids(located)}`);

// A profile kept between walks: the first walk signs in, and the second still is.
const profile = out + "profile";
const signIn = { id: "sign-in", text: "Sign in.", run: (b) => b.page.evaluate(() => localStorage.setItem("signedIn", "ada")) };
let signedIn = null;
const look = { id: "look", text: "Still signed in.", before: async (b) => (signedIn = await b.page.evaluate(() => localStorage.getItem("signedIn"))) };
await walk([signIn], { ...base, mode: "check", userDataDir: profile, out: out + "profile1" });
await walk([look], { ...base, mode: "check", userDataDir: profile, out: out + "profile2" });
check("saved-sign-in", signedIn === "ada", `signed in on the second walk: ${signedIn}`);

// context reaches the browser context, and viewport null lets the page follow the window.
let seenCtx = {};
const ctxStep = { id: "ctx", text: "", before: async (b) => (seenCtx = { lang: await b.page.evaluate(() => navigator.language), viewport: b.page.viewportSize() }) };
await walk([ctxStep], { ...base, mode: "check", viewport: null, context: { locale: "fr-FR" }, out: out + "ctx" });
check("context-options", seenCtx.lang === "fr-FR" && seenCtx.viewport === null, `language ${seenCtx.lang}, viewport ${JSON.stringify(seenCtx.viewport)}`);

// Live mode, headless, with the presenter's answers scripted. The run step fails on its first try,
// and r retries it. The pick step never gets its event, the page says it needs a hand, and s skips it.
let tries = 0;
let caption = "";
let page;
const answers = [];
const flaky = steps.map((s) => {
  if (s.id === "run") return { ...s, click: undefined, run: async (b) => { page = b.page; if (++tries === 1) throw new Error("not yet"); await b.click("#run"); } };
  if (s.id === "pick") return { ...s, advanceOn: "neverHappens", timeout: 500 };
  return s;
});
const ask = async (q) => {
  if (!q.includes("r to retry")) return "";
  caption = await page.evaluate(() => document.querySelector(".tsappkit-tour-text")?.textContent);
  const blocked = await page.evaluate(() => document.querySelector(".tsappkit-tour")?.dataset.tourBlock);
  answers.push(`${caption} [block ${blocked}]`);
  // The first failure gets an answer it doesn't know, then r. The second failure gets s.
  return ["x", "r", "s"][answers.length - 1] ?? "q";
};
const live = await walk(flaky, { ...base, mode: "live", pace: testPace, ask, out: out + "live" });
const pick = live.steps.find((s) => s.id === "pick");
check("live-failure-retry-and-skip",
  tries === 2 && ids(live) === "intro,load,run,pick,details,clear" && pick.skipped && pick.failed === "no neverHappens within 0.5s"
    && answers.length === 3 && answers.at(-1) === "Step 4 needs a hand: no neverHappens within 0.5s [block false]",
  `tries ${tries}, steps ${ids(live)}, pick ${JSON.stringify(pick)}, asked on: ${answers.join(" | ")}`);

// Live mode with advance "auto" runs with nobody at the keyboard: no prompt, and a failed step
// shows that it needs a hand, then the walk skips it. The race stops a walk that waits on stdin.
let autoCaption = "";
const autoSteps = steps.map((s) => {
  if (s.id === "pick") return { ...s, advanceOn: "neverHappens", timeout: 500, before: (b) => (page = b.page) };
  if (s.id === "details") return { ...s, before: async () => (autoCaption = await page.evaluate(() => document.querySelector(".tsappkit-tour-text")?.textContent)) };
  return s;
});
const stalled = new Promise((ok) => setTimeout(() => ok("stalled"), 20_000));
const auto = await Promise.race([walk(autoSteps, { ...base, mode: "live", advance: "auto", pace: testPace, out: out + "auto" }).catch((e) => e.message), stalled]);
const autoPick = typeof auto === "object" && auto.steps.find((s) => s.id === "pick");
check("live-auto-skips-failure",
  typeof auto === "object" && ids(auto) === "intro,load,run,pick,details,clear" && autoPick.skipped && autoPick.failed === "no neverHappens within 0.5s"
    && autoCaption === "Step 4 needs a hand: no neverHappens within 0.5s",
  typeof auto === "object" ? `steps ${ids(auto)}, pick ${JSON.stringify(autoPick)}, caption before step 5: ${autoCaption}` : String(auto));

// pickFiles with show draws a stand-in dialog, in check mode too, clear of the caption, and removes
// it before the files go in. A MutationObserver keeps what the dialog showed, since test pace holds it for 0 ms.
let drawn = {};
const drawnSteps = steps.map((s) => s.id !== "load" ? s : {
  ...s,
  run: async (b) => {
    await b.page.evaluate(() => {
      window.__dialogs = [];
      new MutationObserver((ms) => ms.forEach((m) => m.addedNodes.forEach((n) => {
        if (!n.classList?.contains("tsappkit-walk-files")) return;
        const d = n.getBoundingClientRect(), p = document.querySelector(".tsappkit-tour-panel").getBoundingClientRect();
        window.__dialogs.push(n.textContent + (d.top >= p.bottom || d.bottom <= p.top ? "" : " [covers the caption]"));
      }))).observe(document.documentElement, { childList: true });
    });
    await b.pickFiles("#file", netlistPath, { show: true });
    drawn = await b.page.evaluate(() => ({ seen: window.__dialogs, left: document.querySelectorAll(".tsappkit-walk-files").length }));
  },
});
const drawnRun = await failure(walk(drawnSteps, { ...base, mode: "check", out: out + "drawn" }));
check("pickfiles-drawn",
  drawnRun.message === "passed" && drawn.seen?.length === 1 && /example.*netlist\.txt.*Open$/.test(drawn.seen[0]) && drawn.left === 0,
  `walk: ${drawnRun.message}; dialog showed ${JSON.stringify(drawn.seen)}, ${drawn.left} left after`);

// A caption chosen in before: the intro counts the findings, and the page and the result show the
// caption for none. The recorded guide uses it too.
const onPage = (b) => b.page.evaluate(() => document.querySelector(".tsappkit-tour-text")?.textContent);
let introShown = "";
const counted = replace("intro", {
  before: (b) => b.page.locator("#findings li").count(),
  text: (n) => (n ? `This report already lists ${n} findings.` : "An empty report: no netlist yet."),
  run: async (b) => (introShown = await onPage(b)),
});
const chosen = await walk(counted, { ...base, mode: "record", pace: testPace, video: false, out: out + "chosen" });
const chosenGuide = chosen.guide ? readFileSync(chosen.guide, "utf8") : "";
check("caption-from-before",
  introShown === "An empty report: no netlist yet." && chosen.steps[0].text === introShown && chosenGuide.includes("## 1. Design checks\n\nAn empty report: no netlist yet.\n"),
  `on the page: ${introShown}; in the result: ${chosen.steps[0].text}`);

// A remote run shows a localOnly step's remoteText in its place.
let livePage;
const captions = [];
const remoteStep = { id: "local", text: "Open the netlist in your editor.", localOnly: true, remoteText: "Ask someone with the repo to open the netlist." };
const remote = await walk([{ id: "first", text: "First.", before: (b) => (livePage = b.page) }, remoteStep, { id: "after", text: "After." }], {
  ...base, mode: "live", pace: testPace, local: false, out: out + "remote",
  ask: async () => (captions.push(await livePage.evaluate(() => document.querySelector(".tsappkit-tour-text")?.textContent)), ""),
});
check("remote-text", captions.join(" | ") === "First. | Ask someone with the repo to open the netlist. | After." && shown(remote) === "first,local skipped,after",
  `captions: ${captions.join(" | ")}; steps: ${shown(remote)}`);

// A step that opens a second tab: the tour shows the step there too, and b.on drives it.
let docsSeen = {};
const docsStep = {
  id: "docs",
  text: "The docs open in a new tab.",
  target: "#nets",
  run: async (b) => {
    const [docs] = await Promise.all([b.page.context().waitForEvent("page"), b.click("a.docs")]);
    await docs.waitForLoadState();
    const step = () => docs.evaluate(() => document.querySelector(".tsappkit-tour")?.dataset.tourStep);
    await b.until(async () => (await step()) === "docs", "the caption on the docs tab", 5000);
    await b.on(docs).click(docs.getByRole("button", { name: "Mark as read" }));
    docsSeen = { step: await step(), button: await docs.locator("body > button").textContent() };
  },
};
await walk([steps[0], docsStep], { ...base, mode: "check", out: out + "tabs" });
check("second-tab", docsSeen.step === "docs" && docsSeen.button === "Read", `on the docs tab: ${JSON.stringify(docsSeen)}`);

const silent = await failure(walk(replace("run", { advanceOn: "neverHappens", timeout: 1500 }), { ...base, mode: "check", out: out + "silent" }));
check("missing-event-fails", silent.step === "run" && silent.message.includes("no neverHappens within 1.5s") && existsSync(silent.screenshot ?? ""), silent.message);

// The pick step wants findingSelected with id F2, and this run clicks F1.
const wrong = await failure(walk(replace("pick", { run: (b) => b.click('#findings li[data-id="F1"]'), timeout: 1500 }), { ...base, mode: "check", out: out + "wrong" }));
check("payload-mismatch-fails", wrong.step === "pick" && wrong.message.includes('no findingSelected {"id":"F2"} within 1.5s'), wrong.message);

const nobus = await failure(walk(steps, { ...base, mode: "check", url: url + "?nobus", out: out + "nobus" }));
check("no-event-source-fails", nobus.step === "load" && nobus.message.includes("no window.appBus"), nobus.message);

let failed = 0;
for (const r of results) {
  const ticket = pending[r.name];
  let mark = r.ok ? "ok  " : "FAIL";
  if (ticket && r.ok) mark = "XPASS";
  else if (ticket) mark = `pending ${ticket}`;
  if (mark === "FAIL" || mark === "XPASS") failed++;
  console.log(`${mark}  ${r.name}: ${r.detail}`);
}
console.log(`screenshots and the guide in ${out}`);
if (failed) {
  console.log(`${failed} check(s) failed or passed while still pending (XPASS: take it off \`pending\` in run.mjs)`);
  process.exit(1);
}
