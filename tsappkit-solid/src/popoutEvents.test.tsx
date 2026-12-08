import { afterEach, describe, expect, it } from "vitest";
import { render } from "solid-js/web";
import { solidPopoutEvents } from "./popoutEvents";

// A popout window's document stands in as an iframe's. Solid delegates clicks to the document it
// rendered in, so a button moved into another document hears nothing until that one delegates too.
describe("solidPopoutEvents (#294)", () => {
  const frames: HTMLIFrameElement[] = [];
  afterEach(() => {
    for (const f of frames.splice(0)) f.remove();
  });

  it("makes a Solid onClick fire in another document while it's open, and stops when it closes", () => {
    const frame = document.createElement("iframe");
    document.body.appendChild(frame);
    frames.push(frame);
    const other = frame.contentDocument!;
    const host = document.createElement("div");
    document.body.appendChild(host);
    let clicks = 0;
    const dispose = render(() => <button onClick={() => clicks++}>+</button>, host);
    other.body.appendChild(host);
    const click = () => host.querySelector("button")!.dispatchEvent(new MouseEvent("click", { bubbles: true }));

    click();
    expect(clicks).toBe(0);
    const onDocument = solidPopoutEvents();
    onDocument(other, true);
    click();
    expect(clicks).toBe(1);
    onDocument(other, false);
    click();
    expect(clicks).toBe(1);
    dispose();
  });
});
