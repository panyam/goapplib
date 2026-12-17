/**
 * How fast a walk moves. Check mode plays at `testPace`, all zeros. A recording or a live run moves
 * at `viewerPace`, so a viewer can read each caption and follow the pointer to each click.
 */
export interface Pace {
  /** The least time a caption shows before its step acts, in ms. */
  caption: number;
  /** The time a caption shows for each of its words, in ms, when that is longer than `caption`. */
  perWord: number;
  /** The pause after a step finishes, so a viewer sees its result, in ms. */
  settle: number;
  /** The delay between typed keys, in ms. */
  typeDelay: number;
  /** How many mouse moves a click takes to reach its target. 1 jumps straight there. */
  moveSteps: number;
}

/** No waiting at all, for check mode in CI. */
export const testPace: Pace = { caption: 0, perWord: 0, settle: 0, typeDelay: 0, moveSteps: 1 };

/** Slow enough for a viewer to read and follow, for recordings and live runs. */
export const viewerPace: Pace = { caption: 1800, perWord: 260, settle: 1600, typeDelay: 140, moveSteps: 40 };

/**
 * The time a caption shows before its step acts. A short caption gets the pace's caption time, and
 * a long one gets `perWord` for each word. Test pace gives 0.
 */
export function readingTime(pace: Pace, text: string): number {
  if (pace.caption <= 0) return 0;
  const words = text.trim().split(/\s+/).filter(Boolean).length;
  return Math.max(pace.caption, words * pace.perWord);
}
