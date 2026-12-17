import { describe, expect, it } from "vitest";
import { guideMarkdown } from "./guide";

describe("guideMarkdown", () => {
  it("puts each click shot after the caption and before the step's result", () => {
    const md = guideMarkdown("G", [{ step: { id: "run", text: "Run the checks." }, clicks: ["3-run-click1.png"], image: "3-run.png" }]);
    expect(md).toBe(["# G", "", "## 1. Run the checks.", "", "![Where to click](3-run-click1.png)", "", "![Run the checks.](3-run.png)", ""].join("\n"));
  });

  it("writes a section per step with its caption, picture and notes", () => {
    const md = guideMarkdown("Design checks", [
      { step: { id: "intro", title: "Checks", text: "This page checks a design.", notes: "Load, check, read." }, image: "1-intro.png" },
      { step: { id: "run", text: "Run the [checks]." }, image: "2 run.png" },
      { step: { id: "end", text: "Done." } },
    ]);
    expect(md).toBe(
      [
        "# Design checks",
        "",
        "## 1. Checks",
        "",
        "This page checks a design.",
        "",
        "![This page checks a design.](1-intro.png)",
        "",
        "Load, check, read.",
        "",
        "## 2. Run the [checks].",
        "",
        "![Run the checks.](2%20run.png)",
        "",
        "## 3. Done.",
        "",
      ].join("\n"),
    );
  });
});
