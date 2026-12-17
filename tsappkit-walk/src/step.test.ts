import { describe, expect, it } from "vitest";
import { pageHalf, pageHalves, type Step } from "./step";

const open: Step = {
  id: "open",
  title: "The report",
  text: "Open the report.",
  target: ["#open", "#menu li"],
  advanceOn: "reportOpened",
  notes: "It lists what the checks found.",
  run: async () => {},
  timeout: 5000,
};

describe("pageHalf", () => {
  it("keeps what Tour shows and leaves the Node half out", () => {
    const half = pageHalf(open);
    expect(half).toEqual({ id: "open", title: "The report", text: "Open the report.", target: ["#open", "#menu li"], advanceOn: "reportOpened" });
    expect(JSON.parse(JSON.stringify(half))).toEqual(half);
  });

  it("names the step and the field when a function would have to cross into the page", () => {
    const target = { ...open, target: 42 as unknown as string };
    expect(() => pageHalf(target)).toThrow('step "open": target must be a CSS selector, a list of them, or a function of the page');
    const where = { ...open, advanceOn: { event: "reportOpened", where: () => true } as unknown as string };
    expect(() => pageHalf(where)).toThrow('step "open": advanceOn must be an event name');
  });

  it("keeps an event with the payload fields it must equal", () => {
    const pick = { id: "pick", text: "Click F2.", advanceOn: { event: "findingSelected", equals: { id: "F2", row: 1 } } };
    expect(pageHalf(pick).advanceOn).toEqual({ event: "findingSelected", equals: { id: "F2", row: 1 } });
  });

  it("refuses an equals that can't cross into the page", () => {
    const fn = { id: "pick", text: "", advanceOn: { event: "x", equals: { id: () => "F2" } } };
    expect(() => pageHalf(fn as never)).toThrow('step "pick": advanceOn.equals must be plain data');
  });

  it("leaves out the fields a step doesn't set", () => {
    expect(pageHalf({ id: "intro", text: "Hello." })).toEqual({ id: "intro", text: "Hello." });
  });
});

describe("located targets and block", () => {
  it("leaves a target that is a function of the page in Node, and marks the half", () => {
    const half = pageHalf({ id: "menu", text: "", target: (page) => page.getByRole("menu") });
    expect(half).toEqual({ id: "menu", text: "", located: true });
  });

  it("keeps block, and refuses one that isn't a boolean", () => {
    expect(pageHalf({ id: "a", text: "", block: false }).block).toBe(false);
    expect(() => pageHalf({ id: "a", text: "", block: "no" as unknown as boolean })).toThrow('step "a": block must be true or false');
  });
});

describe("captions from before", () => {
  it("accepts text and title as functions of what before returned, and leaves them for the walk", () => {
    const step: Step<number> = { id: "intro", before: () => 3, text: (n) => `${n} designs.`, title: (n) => (n ? "Designs" : "Empty") };
    expect(pageHalf(step)).toEqual({ id: "intro", text: "" });
  });

  it("refuses a caption that is neither", () => {
    expect(() => pageHalf({ id: "a", text: 7 as unknown as string })).toThrow('step "a": text must be a string or a function of what before returned');
    expect(() => pageHalf({ id: "a", text: "", title: 7 as unknown as string })).toThrow('step "a": title must be a string or a function of what before returned');
  });

  it("takes remoteText on a localOnly step only", () => {
    expect(pageHalf({ id: "a", text: "Open it.", localOnly: true, remoteText: "Ask someone to open it." })).toEqual({ id: "a", text: "Open it." });
    expect(() => pageHalf({ id: "a", text: "", remoteText: "x" })).toThrow('step "a": remoteText needs localOnly');
  });
});

describe("click", () => {
  it("spotlights what it clicks when the step names no target", () => {
    expect(pageHalf({ id: "run", text: "Run the checks.", click: "#run" }).target).toBe("#run");
    expect(pageHalf({ id: "run", text: "", click: "#run", target: "#bar" }).target).toBe("#bar");
  });

  it("refuses a step with both click and run", () => {
    expect(() => pageHalf({ id: "run", text: "", click: "#run", run: () => {} } as Step)).toThrow('step "run": give click or run, not both');
  });
});

describe("pageHalves", () => {
  it("refuses two steps with one id", () => {
    expect(() => pageHalves([open, { id: "open", text: "Again." }])).toThrow('two steps have the id "open"');
  });
});
