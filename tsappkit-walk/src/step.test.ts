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
    const target = { ...open, target: (() => "#open") as unknown as string };
    expect(() => pageHalf(target)).toThrow('step "open": target must be a CSS selector');
    const where = { ...open, advanceOn: { event: "reportOpened", where: () => true } as unknown as string };
    expect(() => pageHalf(where)).toThrow('step "open": advanceOn must be an event name');
  });

  it("leaves out the fields a step doesn't set", () => {
    expect(pageHalf({ id: "intro", text: "Hello." })).toEqual({ id: "intro", text: "Hello." });
  });
});

describe("pageHalves", () => {
  it("refuses two steps with one id", () => {
    expect(() => pageHalves([open, { id: "open", text: "Again." }])).toThrow('two steps have the id "open"');
  });
});
