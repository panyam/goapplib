import { describe, expect, it } from "vitest";
import { guideMarkdown } from "./guide";

describe("guideMarkdown", () => {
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
