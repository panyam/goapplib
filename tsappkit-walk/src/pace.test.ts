import { describe, expect, it } from "vitest";
import { readingTime, testPace, viewerPace } from "./pace";

describe("readingTime", () => {
  it("is 0 at test pace, however long the caption", () => {
    expect(readingTime(testPace, "a caption of seven words to read")).toBe(0);
  });

  it("is the caption time for a short caption, and longer per word for a long one", () => {
    expect(readingTime(viewerPace, "Open the report.")).toBe(1800);
    expect(readingTime(viewerPace, "one two three four five six seven eight nine ten")).toBe(2600);
  });
});
