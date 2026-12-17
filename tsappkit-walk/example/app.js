// A small app written for walkthroughs: it reports what the reader did as events on window.appBus,
// which a tsappkit Tour attaches to. It bundles no tsappkit. The walk injects the tour.
const handlers = new Map();
const bus = {
  on(type, h) { (handlers.get(type) ?? handlers.set(type, new Set()).get(type)).add(h); },
  off(type, h) { handlers.get(type)?.delete(h); },
  emit(type, data) { for (const h of handlers.get(type) ?? []) h(data); },
};
if (!location.search.includes("nobus")) window.appBus = bus;

const $ = (sel) => document.querySelector(sel);
const FINDINGS = [
  { id: "F1", text: "R12 has no footprint", detail: "R12 is in the netlist but no footprint is assigned, so the board can't place it." },
  { id: "F2", text: "Net VBUS has one pin", detail: "VBUS connects to J1 pin 1 and nothing else. A net with one pin is usually a missed wire." },
  { id: "F3", text: "C4 and C5 share a name", detail: "Two capacitors are both named C4 in the schematic. The netlist renamed one to C5." },
];
window.app = { loaded: null, selected: null };

$("#file").addEventListener("change", async (e) => {
  const file = e.target.files[0];
  if (!file) return;
  const lines = (await file.text()).split("\n").filter(Boolean).length;
  app.loaded = file.name;
  $("#loaded").textContent = `${file.name}: ${lines} nets`;
  $("#run").disabled = false;
  bus.emit("fileLoaded", { name: file.name, lines });
});

$("#run").addEventListener("click", () => {
  $("#run").disabled = true;
  $("#run").textContent = "Checking…";
  // The checks take a moment, so the walk waits on the event and not on the click.
  setTimeout(() => {
    $("#findings").innerHTML = FINDINGS.map((f) => `<li data-id="${f.id}"><b>${f.id}</b> ${f.text}</li>`).join("");
    $("#findings").hidden = false;
    $("#run").textContent = "Run checks";
    $(".clear").disabled = false;
    bus.emit("checksRun", { count: FINDINGS.length });
  }, 600);
});

$("#findings").addEventListener("click", (e) => {
  const li = e.target.closest("li");
  if (!li) return;
  const f = FINDINGS.find((x) => x.id === li.dataset.id);
  document.querySelectorAll("#findings li").forEach((x) => x.classList.toggle("selected", x === li));
  app.selected = f.id;
  $("#details").textContent = f.detail;
  bus.emit("findingSelected", { id: f.id });
});

// Clear has no id or data attribute, as many buttons in a real app don't, so a walk finds it by its role and name.
$(".clear").addEventListener("click", () => {
  $("#findings").replaceChildren();
  $("#findings").hidden = true;
  $("#details").textContent = "Pick a finding to see its details.";
  $(".clear").disabled = true;
  app.selected = null;
  bus.emit("findingsCleared");
});
