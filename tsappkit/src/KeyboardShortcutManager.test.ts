import { afterEach, describe, expect, it, vi } from "vitest";
import { KeyboardShortcutManager, type ShortcutConfig } from "./KeyboardShortcutManager";

let managers: KeyboardShortcutManager[] = [];

function manager(shortcuts: ShortcutConfig[] = [], extra: Partial<ConstructorParameters<typeof KeyboardShortcutManager>[0]> = {}) {
  const m = new KeyboardShortcutManager({ shortcuts, ...extra });
  managers.push(m);
  return m;
}

function press(key: string, init: KeyboardEventInit = {}, target: EventTarget = document.body): KeyboardEvent {
  const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
  target.dispatchEvent(e);
  return e;
}

afterEach(() => {
  for (const m of managers) m.destroy();
  managers = [];
  document.body.innerHTML = "";
});

describe("KeyboardShortcutManager matches modifiers", () => {
  it("a plain letter leaves ⌘, Ctrl, Alt and Shift presses alone", () => {
    const handler = vi.fn();
    manager([{ key: "c", handler, description: "copy mode" }]);
    for (const init of [{ metaKey: true }, { ctrlKey: true }, { altKey: true }, { shiftKey: true }]) {
      const e = press(init.shiftKey ? "C" : "c", init);
      expect(e.defaultPrevented).toBe(false);
    }
    expect(handler).not.toHaveBeenCalled();
    press("c");
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("mod+g fires on ⌘G and on Ctrl+G, and not on G", () => {
    const handler = vi.fn();
    manager([{ key: "mod+g", handler, description: "drawer" }]);
    press("g");
    expect(handler).not.toHaveBeenCalled();
    expect(press("g", { metaKey: true }).defaultPrevented).toBe(true);
    press("g", { ctrlKey: true });
    expect(handler).toHaveBeenCalledTimes(2);
  });

  it("shift+f fires on Shift+F alone", () => {
    const handler = vi.fn();
    manager([{ key: "shift+f", handler, description: "focus" }]);
    press("f");
    press("F", { shiftKey: true, metaKey: true });
    expect(handler).not.toHaveBeenCalled();
    press("F", { shiftKey: true });
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("a punctuation key fires whether or not Shift made it", () => {
    const handler = vi.fn();
    manager([{ key: "[", handler, description: "back" }], { helpKey: null });
    press("[", { shiftKey: true });
    press("[");
    expect(handler).toHaveBeenCalledTimes(2);
  });
});

describe("KeyboardShortcutManager leaves keys it does not take", () => {
  it("a shortcut its filter refuses does not prevent the key", () => {
    const handler = vi.fn();
    manager([{ key: "l", handler, description: "layers", contextFilter: () => false }]);
    expect(press("l").defaultPrevented).toBe(false);
    expect(handler).not.toHaveBeenCalled();
  });

  it("Escape with nothing pending is left to the page", () => {
    manager([{ key: "l", handler: () => {}, description: "layers" }]);
    expect(press("Escape").defaultPrevented).toBe(false);
  });

  it("a shortcut on Escape runs when nothing is pending", () => {
    const handler = vi.fn();
    manager([{ key: "Escape", handler, description: "clear" }]);
    expect(press("Escape").defaultPrevented).toBe(true);
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("a key in a text field is the field's, unless the shortcut takes inputs", () => {
    const plain = vi.fn();
    const find = vi.fn();
    manager([
      { key: "l", handler: plain, description: "layers" },
      { key: "mod+f", handler: find, description: "find", inInputs: true },
    ]);
    const input = document.createElement("input");
    document.body.append(input);
    expect(press("l", {}, input).defaultPrevented).toBe(false);
    press("f", { metaKey: true }, input);
    expect(plain).not.toHaveBeenCalled();
    expect(find).toHaveBeenCalledTimes(1);
  });

  it("a focused checkbox or slider leaves letters to the shortcuts and keeps Space and the arrows", () => {
    const letter = vi.fn();
    const arrow = vi.fn();
    manager([
      { key: "l", handler: letter, description: "layers" },
      { key: "ArrowDown", handler: arrow, description: "next" },
      { key: " ", handler: arrow, description: "toggle" },
    ]);
    for (const type of ["checkbox", "range"]) {
      const input = document.createElement("input");
      input.type = type;
      document.body.append(input);
      press("l", {}, input);
      expect(press("ArrowDown", {}, input).defaultPrevented).toBe(false);
      expect(press(" ", {}, input).defaultPrevented).toBe(false);
    }
    expect(letter).toHaveBeenCalledTimes(2);
    expect(arrow).not.toHaveBeenCalled();
  });

  it("a listOnly entry never handles its key", () => {
    const handler = vi.fn();
    manager([{ key: "Tab", handler, description: "next hit", listOnly: true }]);
    expect(press("Tab").defaultPrevented).toBe(false);
    expect(handler).not.toHaveBeenCalled();
  });

  it("destroy removes the listener", () => {
    const handler = vi.fn();
    const m = manager([{ key: "l", handler, description: "layers" }]);
    m.destroy();
    press("l");
    expect(handler).not.toHaveBeenCalled();
  });
});

describe("KeyboardShortcutManager.register", () => {
  it("adds shortcuts later and returns their removal", () => {
    const m = manager();
    const handler = vi.fn();
    const off = m.register({ key: "n", handler, description: "nets" });
    press("n");
    off();
    press("n");
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("the shortcut registered last whose filter accepts the event runs", () => {
    const m = manager();
    const first = vi.fn();
    const second = vi.fn();
    let open = true;
    m.register({ key: "ArrowDown", handler: first, description: "next row" });
    m.register({ key: "ArrowDown", handler: second, description: "next row in the popup", contextFilter: () => open });
    press("ArrowDown");
    open = false;
    press("ArrowDown");
    expect(second).toHaveBeenCalledTimes(1);
    expect(first).toHaveBeenCalledTimes(1);
  });
});

describe("KeyboardShortcutManager help", () => {
  const help = () => document.getElementById("keyboard-help-overlay");

  it("? opens a dialog listing each shortcut by category, and Escape closes it", () => {
    manager([
      { key: "l", handler: () => {}, description: "Show the layer list", category: "Board" },
      { key: "mod+g", handler: () => {}, description: "Show the Sheets drawer", category: "Page" },
      { key: "Tab", handler: () => {}, description: "Next feature under the cursor", category: "Board", listOnly: true },
    ]);
    expect(press("?", { shiftKey: true }).defaultPrevented).toBe(true);
    const d = help();
    expect(d?.getAttribute("role")).toBe("dialog");
    const text = d?.textContent ?? "";
    expect(text).toContain("Board");
    expect(text).toContain("Show the layer list");
    expect(text).toContain("Next feature under the cursor");
    expect(text).toMatch(/(⌘|Ctrl)\s*G/);
    expect(press("Escape").defaultPrevented).toBe(true);
    expect(help()).toBeNull();
  });

  it("writes descriptions as text", () => {
    manager([{ key: "l", handler: () => {}, description: "<img src=x onerror=alert(1)>" }]);
    press("?", { shiftKey: true });
    expect(help()?.querySelector("img")).toBeNull();
    expect(help()?.textContent).toContain("<img src=x onerror=alert(1)>");
  });

  it("styles itself without Tailwind", () => {
    manager([{ key: "l", handler: () => {}, description: "layers" }]);
    press("?", { shiftKey: true });
    expect(document.head.querySelector("style[data-tsappkit-keys-style]")).not.toBeNull();
    expect(help()?.className).toContain("tsappkit-keys");
  });

  it("a row runs its shortcut when clicked, and a listOnly row is text", () => {
    const handler = vi.fn();
    manager([
      { key: "l", handler, description: "Show the layer list" },
      { key: "Tab", handler: () => {}, description: "Next feature", listOnly: true },
    ]);
    press("?", { shiftKey: true });
    const rows = [...(help()?.querySelectorAll(".tsappkit-keys-row") ?? [])];
    expect(rows.map((r) => r.tagName)).toEqual(["BUTTON", "DIV"]);
    (rows[0] as HTMLButtonElement).click();
    expect(handler).toHaveBeenCalledTimes(1);
    expect(help()).toBeNull();
  });

  it("helpKey null leaves ? to the page", () => {
    manager([], { helpKey: null });
    expect(press("?", { shiftKey: true }).defaultPrevented).toBe(false);
    expect(help()).toBeNull();
  });
});
