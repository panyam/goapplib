import type { Step } from "./step";

/** One step in the guide, with its screenshot's path relative to the guide, when it has one. */
export interface GuideEntry {
  step: Step;
  image?: string;
}

/**
 * A Markdown guide from a recorded walk: one section per step, with its caption, its screenshot and
 * the presenter's notes. A step with a title gets the title as its heading and the caption below it.
 * A step without one gets the caption as its heading.
 */
export function guideMarkdown(title: string, entries: readonly GuideEntry[]): string {
  const lines = [`# ${title}`, ""];
  entries.forEach(({ step, image }, i) => {
    if (step.title) lines.push(`## ${i + 1}. ${step.title}`, "", step.text, "");
    else lines.push(`## ${i + 1}. ${step.text}`, "");
    if (image) lines.push(`![${step.text.replace(/[[\]]/g, "")}](${encodeURI(image)})`, "");
    if (step.notes) lines.push(step.notes, "");
  });
  return lines.join("\n");
}
