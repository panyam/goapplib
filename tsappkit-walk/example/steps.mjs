// The example walkthrough's steps, one of each kind. A caption-only step talks. A driver-only step
// acts where Tour can't point, here a file dialog. A page step spotlights what it clicks. The last
// step clicks a button with no id, found by its role and name, outside what it spotlights.
import { fileURLToPath } from "node:url";

const netlist = fileURLToPath(new URL("./netlist.txt", import.meta.url));

export const steps = [
  {
    id: "intro",
    title: "Design checks",
    text: "This page checks a design's netlist and lists what it found.",
    notes: "We'll load a netlist, run the checks and look at one finding.",
  },
  {
    id: "load",
    text: "Load the design's netlist.",
    notes: "In the app this opens the system's file dialog. The walk draws a stand-in and picks the file.",
    run: (b) => b.pickFiles("#file", netlist, { show: true }),
    advanceOn: "fileLoaded",
  },
  {
    id: "run",
    text: "Run the checks.",
    click: "#run",
    notes: "The checks take a moment. The walk waits for the app's checksRun event, not a fixed delay.",
    advanceOn: "checksRun",
  },
  {
    id: "pick",
    text: "Click F2 to see why it was flagged.",
    target: "#findings li",
    notes: "F2 is the one most people miss: a net with only one pin.",
    run: (b) => b.click('#findings li[data-id="F2"]'),
    advanceOn: { event: "findingSelected", equals: { id: "F2" } },
  },
  {
    id: "details",
    text: "Its details say what to fix.",
    target: "#details",
    notes: "That's the whole loop: load, check, read.",
  },
  {
    id: "clear",
    text: "Clear the findings to start again.",
    target: "#findings",
    notes: "Clear has no id. The step finds it by role and name, and the click reaches it outside the spotlight.",
    run: (b) => b.click(b.page.getByRole("button", { name: "Clear" })),
    advanceOn: "findingsCleared",
  },
];
