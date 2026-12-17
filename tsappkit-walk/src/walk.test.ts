import { describe, expect, it } from "vitest";
import { startIndex, walkArgs } from "./walk";

describe("walkArgs", () => {
  it("checks by default, and reads the mode and the start", () => {
    expect(walkArgs([])).toEqual({ mode: "check" });
    expect(walkArgs(["--live", "--from", "3"])).toEqual({ mode: "live", from: 3 });
    expect(walkArgs(["--from", "pick", "--record"])).toEqual({ mode: "record", from: "pick" });
  });

  it("refuses --from without a value", () => {
    expect(() => walkArgs(["--from"])).toThrow("--from needs");
  });
});

describe("startIndex", () => {
  const steps = [{ id: "intro" }, { id: "load" }, { id: "run" }];
  it("counts step numbers from 1, as the terminal prints them, and finds ids", () => {
    expect(startIndex(steps, undefined)).toBe(0);
    expect(startIndex(steps, 3)).toBe(2);
    expect(startIndex(steps, "load")).toBe(1);
  });

  it("names the steps when it can't find the one asked for", () => {
    expect(() => startIndex(steps, 4)).toThrow("no step 4: the walk has 3, intro, load, run");
    expect(() => startIndex(steps, "pick")).toThrow('no step "pick"');
    expect(() => startIndex(steps, 0)).toThrow("no step 0");
  });
});
