
/** One step in the guide. Paths are relative to the guide. */
export interface GuideEntry {
  /** The caption and title as the walk showed them, and the presenter's notes. */
  step: { id?: string; text: string; title?: string; notes?: string };
  /** Shots taken just before each click, with the click's target outlined. */
  clicks?: readonly string[];
  /** The page after the step. */
  image?: string;
}

/**
 * A Markdown guide from a recorded walk: one section per step, with its caption, a shot of each
 * click, its screenshot and the presenter's notes. A step with a title gets the title as its heading and the caption below it.
 * A step without one gets the caption as its heading.
 */
export function guideMarkdown(title: string, entries: readonly GuideEntry[]): string {
  const lines = [`# ${title}`, ""];
  entries.forEach(({ step, clicks, image }, i) => {
    if (step.title) lines.push(`## ${i + 1}. ${step.title}`, "", step.text, "");
    else lines.push(`## ${i + 1}. ${step.text}`, "");
    for (const c of clicks ?? []) lines.push(`![Where to click](${encodeURI(c)})`, "");
    if (image) lines.push(`![${step.text.replace(/[[\]]/g, "")}](${encodeURI(image)})`, "");
    if (step.notes) lines.push(step.notes, "");
  });
  return lines.join("\n");
}
