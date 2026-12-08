import { clearDelegatedEvents, delegateEvents, DelegatedEvents } from "solid-js/web";

/**
 * Returns a callback for tsappkit-dock's `onDocument` that keeps Solid's event handlers working in
 * popout windows. Solid listens once, on the document a root rendered in, for the events it
 * delegates (`onClick`, `onInput` and the rest), so a click on a panel popped out into another
 * window reaches no handler. The callback delegates every one of those events on a popout's
 * document when it opens, and removes Solid's listeners when it goes.
 *
 *     createDock({ ..., onDocument: solidPopoutEvents() })
 *
 * An app with its own `onDocument` work calls this one from it.
 */
export function solidPopoutEvents(): (doc: Document, opened: boolean) => void {
  return (doc, opened) => {
    if (opened) delegateEvents([...DelegatedEvents], doc);
    else clearDelegatedEvents(doc);
  };
}
