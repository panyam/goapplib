import { describe, expect, it } from "vitest";
import { afterFailure, endIndex, isLocalUrl, startIndex, walkArgs } from "./walk";

describe("walkArgs", () => {
  it("checks by default, and reads the mode and the start", () => {
    expect(walkArgs([])).toEqual({ mode: "check" });
    expect(walkArgs(["--live", "--from", "3"])).toEqual({ mode: "live", from: 3 });
    expect(walkArgs(["--from", "pick", "--record"])).toEqual({ mode: "record", from: "pick" });
  });

  it("reads --auto as live mode's auto-advance", () => {
    expect(walkArgs(["--live", "--auto"])).toEqual({ mode: "live", advance: "auto" });
    expect(walkArgs(["--auto", "--live", "--from", "2"])).toEqual({ mode: "live", from: 2, advance: "auto" });
  });

  it("refuses --from without a value", () => {
    expect(() => walkArgs(["--from"])).toThrow("--from needs");
  });

  it("reads --until as the step to stop before", () => {
    expect(walkArgs(["--live", "--until", "4"])).toEqual({ mode: "live", until: 4 });
    expect(walkArgs(["--until", "pick", "--from", "2"])).toEqual({ mode: "check", from: 2, until: "pick" });
    expect(() => walkArgs(["--until"])).toThrow("--until needs");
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

describe("endIndex", () => {
  const steps = [{ id: "intro" }, { id: "load" }, { id: "run" }];
  it("stops before the step until names, and runs to the end without one", () => {
    expect(endIndex(steps, undefined, 0)).toBe(3);
    expect(endIndex(steps, 3, 0)).toBe(2);
    expect(endIndex(steps, "load", 0)).toBe(1);
  });

  it("refuses an until at or before the step the walk starts at", () => {
    expect(() => endIndex(steps, 2, 1)).toThrow("--until 2 names step 2, and the walk starts at step 2, so it would play nothing");
    expect(() => endIndex(steps, "intro", 1)).toThrow('--until "intro" names step 1, and the walk starts at step 2, so it would play nothing');
    expect(() => endIndex(steps, 4, 0)).toThrow("no step 4");
  });
});

describe("isLocalUrl", () => {
  it("counts files, localhost and loopback addresses as local", () => {
    for (const u of ["file:///tmp/a.html", "http://localhost:8080/", "http://app.localhost/", "http://127.0.0.1:5173/x", "http://[::1]:3000/"]) {
      expect(isLocalUrl(u), u).toBe(true);
    }
  });

  it("counts anything else as remote", () => {
    for (const u of ["https://example.com/", "http://10.0.0.5/", "http://localhost.example.com/"]) {
      expect(isLocalUrl(u), u).toBe(false);
    }
  });
});

describe("afterFailure", () => {
  const asking = (answers: string[]) => {
    const asked: string[] = [];
    return { asked, ask: async (q: string) => (asked.push(q), answers.shift() ?? "") };
  };

  it("reads r, s and q, in either case, and with words", async () => {
    expect(await afterFailure(asking(["r"]).ask)).toBe("retry");
    expect(await afterFailure(asking(["Skip"]).ask)).toBe("skip");
    expect(await afterFailure(asking([" q "]).ask)).toBe("quit");
  });

  it("asks again until it gets an answer it knows", async () => {
    const a = asking(["", "x", "s"]);
    expect(await afterFailure(a.ask)).toBe("skip");
    expect(a.asked).toHaveLength(3);
    expect(a.asked[0]).toContain("r to retry");
  });
});
